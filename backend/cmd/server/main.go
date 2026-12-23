package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/database"
	"chainproof/backend/internal/handler"
	"chainproof/backend/internal/model"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	config.LoadDotEnv(".env")

	cfg := config.Load()
	if err := cfg.ValidateHandover(); err != nil {
		log.Fatal(err)
	}
	if cfg.JWTSecret == config.DefaultJWTSecret {
		log.Printf("warning: JWT_SECRET is using the insecure default; set JWT_SECRET in backend/.env before deployment")
	}
	if err := handler.ConfigureRedisRateLimit(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB); err != nil {
		log.Printf("redis rate limit disabled, using in-memory limiter: %v", err)
	} else if cfg.RedisAddr != "" {
		log.Printf("redis rate limit enabled: addr=%s db=%d", cfg.RedisAddr, cfg.RedisDB)
		defer handler.CloseRedisRateLimit()
	}
	if os.Getenv("GIN_MODE") == "" && !strings.EqualFold(os.Getenv("APP_ENV"), "dev") {
		gin.SetMode(gin.ReleaseMode)
	}

	dbHandles, err := database.OpenPair(cfg.DatabaseDSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	db := dbHandles.Write

	jwtManager := auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry)

	var chainReader chain.Reader
	var chainClient *chain.Client
	deployment, deploymentErr := chain.LoadDeployment(cfg.ContractABIPath)
	if deploymentErr != nil {
		log.Printf("chain disabled: %v", deploymentErr)
	} else {
		if strings.TrimSpace(cfg.ContractAddress) == "" {
			cfg.ContractAddress = deployment.Address
		} else if !strings.EqualFold(cfg.ContractAddress, deployment.Address) {
			log.Printf(
				"warning: CONTRACT_ADDRESS=%s 与 %s 中的地址 %s 不一致；前端始终使用 deployment.json，后端请确认没有连错合约",
				cfg.ContractAddress, cfg.ContractABIPath, deployment.Address,
			)
		}
		client, clientErr := chain.NewClient(cfg.ChainRPCURL, cfg.ContractAddress, deployment.ABI)
		if clientErr != nil {
			log.Printf("chain disabled: %v", clientErr)
		} else {
			chainClient = client
			chainReader = client
			log.Printf("chain connected: rpc=%s contract=%s", cfg.ChainRPCURL, cfg.ContractAddress)
		}
	}

	bootstrapUsers(db, cfg, chainReader)

	server := handler.NewWithReadDB(cfg, dbHandles.Write, dbHandles.Read, jwtManager, chainReader)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var indexerWG sync.WaitGroup
	if chainReader != nil && cfg.IndexerEnabled {
		indexer := chain.NewIndexer(chainReader, db, cfg.IndexerInterval)
		startCtx, startCancel := context.WithTimeout(ctx, 5*time.Second)
		if shouldUseDeploymentStartBlock(startCtx, cfg.ContractAddress, deployment, chainReader) {
			indexer.SetStartBlock(deployment.DeploymentBlock)
		}
		startCancel()
		indexer.SetOnReset(server.ResetChainCaches)
		indexer.SetOnCheckpointState(server.UpdateChainCheckpointState)
		indexerWG.Add(1)
		go func() {
			defer indexerWG.Done()
			indexer.Run(ctx)
		}()
		log.Printf("chain indexer started: interval=%s", cfg.IndexerInterval)
	}

	// 按可配置上传上限给出宽松的读写超时，既防 Slowloris（ReadHeaderTimeout=15s），又不误伤大文件慢速上传与大导出。
	ioTimeout := 180 * time.Second
	if extraMB := cfg.MaxUploadBytes / (1 << 20); extraMB > 50 {
		extra := time.Duration(extraMB-50) * 2 * time.Second
		if ioTimeout+extra > 10*time.Minute {
			ioTimeout = 10 * time.Minute
		} else {
			ioTimeout += extra
		}
	}
	httpServer := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           server.Router(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       ioTimeout,
		WriteTimeout:      ioTimeout,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("ChainProof API listening on http://127.0.0.1:%s", cfg.HTTPPort)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cancel()
			indexerWG.Wait()
			server.Close()
			_ = dbHandles.Close()
			if chainClient != nil {
				chainClient.Close()
			}
			log.Fatalf("http server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	log.Println("shutting down...")

	// 严格停机顺序：停 HTTP -> 停并等待 Indexer -> 刷审计并关闭 Server -> 关数据库 -> 关链客户端
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = httpServer.Shutdown(shutdownCtx)

	cancel()
	indexerWG.Wait()
	server.Close()
	if err := dbHandles.Close(); err != nil {
		log.Printf("close database failed: %v", err)
	}
	if chainClient != nil {
		chainClient.Close()
	}
}

// shouldUseDeploymentStartBlock 仅在合约地址、链 ID、创世块哈希与部署块哈希全部存在且与链上严格一致时才启用 DeploymentBlock 起点，
// 任何身份字段缺失或无法验证时一律回退从 0 扫描，防止覆盖合约、切换测试链或部署块过期时漏扫早期历史事件。
func shouldUseDeploymentStartBlock(ctx context.Context, contractAddress string, deployment *chain.Deployment, reader chain.Reader) bool {
	if deployment == nil || deployment.DeploymentBlock == 0 || reader == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(contractAddress), strings.TrimSpace(deployment.Address)) {
		return false
	}
	if deployment.ChainID <= 0 {
		return false
	}
	genesis := strings.TrimSpace(deployment.GenesisHash)
	if genesis == "" {
		return false
	}
	deployBlockHash := strings.TrimSpace(deployment.DeploymentBlockHash)
	if deployBlockHash == "" {
		return false
	}
	idReader, ok := reader.(chain.ChainIDReader)
	if !ok {
		return false
	}
	chainID, err := idReader.ChainID(ctx)
	if err != nil || chainID == nil || !chainID.IsInt64() || chainID.Int64() != deployment.ChainID {
		return false
	}
	actualGenesis, err := reader.BlockHash(ctx, 0)
	if err != nil || !strings.EqualFold(strings.TrimSpace(actualGenesis), genesis) {
		return false
	}
	actualDeployBlockHash, err := reader.BlockHash(ctx, deployment.DeploymentBlock)
	if err != nil || !strings.EqualFold(strings.TrimSpace(actualDeployBlockHash), deployBlockHash) {
		return false
	}
	return true
}

func bootstrapUsers(db *gorm.DB, cfg config.Config, chainReader chain.Reader) {
	if strings.TrimSpace(cfg.BootstrapTeacher) != "" {
		if !auth.IsAddress(cfg.BootstrapTeacher) {
			log.Printf("invalid BOOTSTRAP_TEACHER_ADDRESS: %s", cfg.BootstrapTeacher)
		} else {
			upsertBootstrapUser(db, auth.NormalizeAddress(cfg.BootstrapTeacher), "teacher")
		}
	}

	for _, address := range cfg.BootstrapStudents {
		if !auth.IsAddress(address) {
			log.Printf("invalid BOOTSTRAP_STUDENT_ADDRESSES entry: %s", address)
			continue
		}
		normalized := auth.NormalizeAddress(address)
		upsertBootstrapUser(db, normalized, "student")
		reconcileStudentAuthorization(db, chainReader, normalized)
	}
}

// reconcileStudentAuthorization 兼容早期部署脚本直接 grantRole、没有 StudentAuthorized 事件的链。
func reconcileStudentAuthorization(db *gorm.DB, chainReader chain.Reader, address string) {
	if chainReader == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	allowed, err := chainReader.HasRole(ctx, chain.StudentRoleHash(), address)
	if err != nil {
		log.Printf("query student role failed for %s: %v", address, err)
		return
	}
	if err := db.Model(&model.User{}).
		Where("wallet_address = ?", address).
		Update("chain_authorized", allowed).Error; err != nil {
		log.Printf("update chain authorization failed for %s: %v", address, err)
	}
}

func upsertBootstrapUser(db *gorm.DB, address, role string) {
	var user model.User
	err := db.Where("wallet_address = ?", address).First(&user).Error
	if err == nil {
		// 已有用户被配置为教师时，纠正历史数据中的角色，避免启动后仍无法调用教师接口。
		if role == "teacher" && user.Role != "teacher" {
			user.Role = "teacher"
			if err := db.Save(&user).Error; err != nil {
				log.Printf("bootstrap teacher role update failed: %v", err)
			}
		}
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("bootstrap user query failed: %v", err)
		return
	}

	user = model.User{
		WalletAddress: address,
		Role:          role,
		Status:        "active",
	}
	if err := db.Create(&user).Error; err != nil {
		log.Printf("bootstrap user create failed: %v", err)
		return
	}
	log.Printf("bootstrap user created: %s (%s)", address, role)
}
