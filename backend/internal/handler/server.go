package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/model"
)

const (
	contextUserKey   = "auth.user"
	contextRequestID = "request.id"
)

type roleCacheEntry struct {
	teacher bool
	failed  bool
	expires time.Time
}

type Server struct {
	cfg      config.Config
	db       *gorm.DB
	readDB   *gorm.DB
	jwt      *auth.Manager
	chain    chain.Reader
	router   *gin.Engine
	handover *handoverAPI

	roleCacheMu sync.Mutex
	roleCache   map[string]roleCacheEntry
	roleGen     atomic.Uint64
	roleGroup   singleflight.Group

	chainCache *chainReadCache

	auditMu      sync.RWMutex
	auditClosed  bool
	auditCh      chan model.AuditLog
	auditFlushCh chan chan struct{}
	auditDone    chan struct{}
	closeOnce    sync.Once

	manifestEntriesBackfilled atomic.Bool
}

func New(cfg config.Config, db *gorm.DB, jwtManager *auth.Manager, chainReader chain.Reader) *Server {
	return NewWithReadDB(cfg, db, db, jwtManager, chainReader)
}

func NewWithReadDB(cfg config.Config, writeDB, readDB *gorm.DB, jwtManager *auth.Manager, chainReader chain.Reader) *Server {
	if readDB == nil {
		readDB = writeDB
	}
	if strings.TrimSpace(cfg.UploadDir) != "" {
		if err := os.MkdirAll(cfg.UploadDir, 0o755); err != nil {
			log.Printf("create upload dir %s failed: %v", cfg.UploadDir, err)
		}
	}
	server := &Server{
		cfg:        cfg,
		db:         writeDB,
		readDB:     readDB,
		jwt:        jwtManager,
		chain:      chainReader,
		handover:   newHandoverAPI(cfg),
		roleCache:  make(map[string]roleCacheEntry),
		chainCache: newChainReadCache(),
	}
	server.backfillManifestEntries()
	server.startAuditWorker()
	server.router = server.routes()
	return server
}

// ResetChainCaches 在链发生重置或分叉重建时清空所有链上只读缓存，避免返回陈旧链状态。
func (s *Server) ResetChainCaches() {
	if s == nil {
		return
	}
	if s.chainCache != nil {
		s.chainCache.Reset()
	}
	s.roleCacheMu.Lock()
	s.roleGen.Add(1)
	clear(s.roleCache)
	s.roleCacheMu.Unlock()
}

// UpdateChainCheckpoint 同步 Indexer 已持久化的最新检查点区块高度，供安全缓存判断区块确认状态。
func (s *Server) UpdateChainCheckpoint(block uint64) {
	if s == nil || s.chainCache == nil {
		return
	}
	s.chainCache.SetCheckpointBlock(block)
}

// UpdateChainCheckpointState 同步 Indexer 最新检查点高度与规范区块哈希，供读路径做轻量链身份自检。
func (s *Server) UpdateChainCheckpointState(block uint64, hash string) {
	if s == nil || s.chainCache == nil {
		return
	}
	s.chainCache.SetCheckpointState(block, hash)
}

// isChainBlockConfirmed 仅在 Indexer 启用、区块已被检查点覆盖且链上确认深度达到 confirmedFinalityBlocks 时返回 true。
func (s *Server) isChainBlockConfirmed(ctx context.Context, recordBlock uint64) bool {
	if s == nil || s.chain == nil || s.chainCache == nil || !s.cfg.IndexerEnabled || recordBlock == 0 {
		return false
	}
	cpBlock := s.chainCache.CheckpointBlock()
	if cpBlock == 0 || recordBlock > cpBlock {
		return false
	}
	latest, err := s.chainCache.LatestBlock(ctx, s.chain)
	if err != nil {
		return false
	}
	return latest >= recordBlock+confirmedFinalityBlocks
}

// Close 幂等关闭后台异步审计协程并释放内部连接资源。
func (s *Server) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closeAuditWorker()
		if s.handover != nil {
			s.handover.close()
		}
	})
}

func (s *Server) Router() *gin.Engine {
	return s.router
}

func (s *Server) routes() *gin.Engine {
	router := gin.New()
	// 不信任 X-Forwarded-For，避免限流与审计 IP 被伪造；反向代理部署时再显式配置可信代理。
	_ = router.SetTrustedProxies(nil)
	router.Use(gin.Recovery())
	router.Use(requestIDMiddleware())
	router.Use(corsMiddleware(s.cfg.CORSOrigins))
	router.Use(gzipMiddleware())

	router.GET("/health", s.health)
	router.GET("/api/v1/health", s.health)
	router.GET("/api/v1/openapi.yaml", s.openAPIDocument)

	api := router.Group("/api/v1")
	api.POST("/auth/nonce", rateLimit(30, time.Minute), s.authNonce)
	api.POST("/auth/login", rateLimit(30, time.Minute), s.authLogin)
	api.POST("/verify/file", rateLimit(20, time.Minute), s.verifyFile)
	api.GET("/verify/hash/:hash", rateLimit(60, time.Minute), s.verifyHash)
	api.POST("/batches/:id/verify", rateLimit(30, time.Minute), s.verifyBatch)

	protected := api.Group("")
	protected.Use(s.authRequired())
	s.handoverRoutes(protected.Group("/handover"))
	{
		protected.GET("/auth/me", s.authMe)
		protected.POST("/auth/refresh", s.authRefresh)
		protected.GET("/users/me", s.authMe)
		protected.PATCH("/users/me", s.updateMe)
		protected.GET("/users", s.requireRole("teacher", "admin"), s.listUsers)
		protected.GET("/users/:id", s.requireRole("teacher", "admin"), s.getUser)
		protected.POST("/students/profile", s.requireRole("teacher", "admin"), s.upsertStudentProfile)
		protected.POST("/users/:id/role", s.requireRole("teacher", "admin"), s.updateUserRole)
		protected.POST("/users/:id/wallet", s.requireRole("teacher", "admin"), s.updateUserWallet)

		protected.GET("/courses", s.listCourses)
		protected.GET("/courses/:id", s.getCourse)
		protected.POST("/courses", s.requireRole("teacher", "admin"), s.createCourse)
		protected.PATCH("/courses/:id", s.requireRole("teacher", "admin"), s.updateCourse)
		protected.DELETE("/courses/:id", s.requireRole("teacher", "admin"), s.deleteCourse)

		protected.GET("/assignments", s.listAssignments)
		protected.POST("/assignments", s.requireRole("teacher", "admin"), s.createAssignment)
		protected.GET("/assignments/:id", s.getAssignment)
		protected.PATCH("/assignments/:id", s.requireRole("teacher", "admin"), s.updateAssignment)
		protected.GET("/assignments/:id/submissions", s.listAssignmentSubmissions)

		protected.POST("/files", rateLimit(20, time.Minute), s.uploadFile)
		protected.GET("/files", s.listFiles)
		protected.GET("/files/:id", s.downloadFile)
		protected.DELETE("/files/:id", s.deleteFile)

		protected.POST("/submissions/confirm", s.confirmSubmission)
		protected.GET("/submissions", s.listSubmissions)
		protected.GET("/submissions/:id", s.getSubmission)
		protected.GET("/submissions/:id/proof", s.submissionProof)
		protected.GET("/submissions/:id/receipt", s.submissionReceipt)
		protected.GET("/chain-submissions/:chainId/receipt", s.submissionReceiptByChainID)

		protected.POST("/batches/prepare", s.requireRole("teacher", "admin"), s.prepareBatch)
		protected.POST("/batches/confirm", s.requireRole("teacher", "admin"), rateLimit(30, time.Minute), s.confirmBatch)
		protected.GET("/batches", s.listBatches)
		protected.GET("/batches/:id/manifest", s.getBatchManifest)

		protected.POST("/similarity/compare", s.compareSimilarity)
		protected.GET("/similarity/reports/:id", s.getSimilarityReport)

		protected.POST("/appeals", s.createAppeal)
		protected.GET("/appeals", s.listAppeals)
		protected.POST("/appeals/:id/resolve", s.requireRole("teacher", "admin"), s.resolveAppeal)
		protected.GET("/notifications", s.listNotifications)
		protected.POST("/notification/:id/read", s.markNotificationRead)
		protected.POST("/notifications/read-all", s.markAllNotificationsRead)

		protected.GET("/stats/overview", s.statsOverview)
		protected.GET("/stats/assignments/:id", s.requireRole("teacher", "admin"), s.assignmentStats)
		protected.GET("/stats/students/:id", s.studentStats)
		protected.GET("/reports/export", s.requireRole("teacher", "admin"), s.exportReport)
		protected.GET("/admin/audit-logs", s.requireRole("teacher", "admin"), s.listAuditLogs)
		protected.GET("/admin/config", s.requireRole("admin"), s.adminConfig)
		protected.PATCH("/admin/config", s.requireRole("admin"), s.adminUnsupported)
	}

	s.serveWeb(router)
	return router
}

// serveWeb 托管 Vite 构建产物，便于只启动 Go 后端即可访问页面。
func (s *Server) serveWeb(router *gin.Engine) {
	if !s.cfg.WebEnabled {
		return
	}

	indexPath := filepath.Join(s.cfg.WebDir, "index.html")
	initialInfo, err := os.Stat(indexPath)
	if err != nil {
		log.Printf("web ui disabled: %s not found (run npm run build)", indexPath)
		return
	}
	initialBytes, err := os.ReadFile(indexPath)
	if err != nil {
		log.Printf("web ui disabled: failed to read %s: %v", indexPath, err)
		return
	}
	initialSum := sha256.Sum256(initialBytes)

	var (
		indexMu      sync.RWMutex
		indexModTime = initialInfo.ModTime()
		indexSize    = initialInfo.Size()
		indexBytes   = initialBytes
		indexETag    = formatETag(hex.EncodeToString(initialSum[:]))
	)

	// 按文件 ModTime/Size 轻量校验：文件未变时零磁盘读取，运行期重新执行 vite build 时自动刷新内容与 ETag。
	loadIndex := func() ([]byte, string, error) {
		info, statErr := os.Stat(indexPath)
		if statErr != nil {
			return nil, "", statErr
		}
		indexMu.RLock()
		if info.ModTime().Equal(indexModTime) && info.Size() == indexSize && len(indexBytes) > 0 {
			data, etag := indexBytes, indexETag
			indexMu.RUnlock()
			return data, etag, nil
		}
		indexMu.RUnlock()

		fresh, readErr := os.ReadFile(indexPath)
		if readErr != nil {
			return nil, "", readErr
		}
		sum := sha256.Sum256(fresh)
		etag := formatETag(hex.EncodeToString(sum[:]))

		indexMu.Lock()
		indexModTime = info.ModTime()
		indexSize = info.Size()
		indexBytes = fresh
		indexETag = etag
		indexMu.Unlock()
		return fresh, etag, nil
	}

	serveIndex := func(c *gin.Context) {
		data, etag, loadErr := loadIndex()
		if loadErr != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("ETag", etag)
		c.Header("Cache-Control", "no-cache")
		if matchIfNoneMatch(c.GetHeader("If-None-Match"), etag) {
			c.Status(http.StatusNotModified)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	}

	assetsFS := http.Dir(filepath.Join(s.cfg.WebDir, "assets"))
	serveAsset := func(c *gin.Context) {
		relPath := strings.TrimPrefix(c.Param("filepath"), "/")
		if relPath == "" {
			c.Header("Cache-Control", "no-store")
			c.Status(http.StatusNotFound)
			return
		}
		file, err := assetsFS.Open(relPath)
		if err != nil {
			c.Header("Cache-Control", "no-store")
			c.Status(http.StatusNotFound)
			return
		}
		defer file.Close()

		info, err := file.Stat()
		if err != nil || info.IsDir() {
			c.Header("Cache-Control", "no-store")
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), file)
	}
	router.GET("/assets/*filepath", serveAsset)
	router.HEAD("/assets/*filepath", serveAsset)

	router.GET("/", serveIndex)
	router.HEAD("/", serveIndex)
	router.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || path == "/health" {
			fail(c, http.StatusNotFound, 40401, "接口不存在")
			return
		}
		if strings.HasPrefix(path, "/assets/") {
			c.Status(http.StatusNotFound)
			return
		}
		serveIndex(c)
	})
	log.Printf("web ui served from %s", s.cfg.WebDir)
}

func requestIDMiddleware() gin.HandlerFunc {
	prefixBuf := make([]byte, 4)
	_, _ = rand.Read(prefixBuf)
	prefix := hex.EncodeToString(prefixBuf) + "-"
	var seq atomic.Uint64

	return func(c *gin.Context) {
		requestID := prefix + strconv.FormatUint(seq.Add(1), 36)
		c.Set(contextRequestID, requestID)
		c.Header("X-Request-ID", requestID)
		c.Next()
	}
}

func corsMiddleware(origins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowed[strings.TrimSpace(origin)] = struct{}{}
	}

	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok || len(allowed) == 0 {
				c.Header("Access-Control-Allow-Origin", origin)
				appendVary(c.Writer.Header(), "Origin")
			}
		}
		c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID")
		c.Header("Access-Control-Expose-Headers", "Content-Disposition")
		c.Header("Access-Control-Max-Age", "600")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (s *Server) authRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c)
		if token == "" {
			fail(c, http.StatusUnauthorized, 40101, "未登录或缺少访问令牌")
			return
		}

		claims, err := s.jwt.Parse(token)
		if err != nil {
			fail(c, http.StatusUnauthorized, 40101, "登录已过期，请重新登录")
			return
		}

			var user model.User
			if err := s.readDB.First(&user, claims.UserID).Error; err != nil {
				fail(c, http.StatusUnauthorized, 40101, "用户不存在")
				return
			}
		if user.Status != "" && user.Status != "active" {
			fail(c, http.StatusForbidden, 40301, "账户已被禁用")
			return
		}
		// 复用带 60s TTL 缓存的链上角色对账，确保前端跳过冗余 /auth/me 后仍及时感知链上升权/撤权。
		s.reconcileChainTeacherRoleWithContext(c.Request.Context(), &user)

		c.Set(contextUserKey, user)
		c.Next()
	}
}

func (s *Server) requireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}

	return func(c *gin.Context) {
		user, ok := currentUser(c)
		if !ok {
			fail(c, http.StatusUnauthorized, 40101, "未登录")
			return
		}
		if _, exists := allowed[user.Role]; !exists {
			fail(c, http.StatusForbidden, 40301, "当前角色无权执行此操作")
			return
		}
		c.Next()
	}
}

func bearerToken(c *gin.Context) string {
	header := strings.TrimSpace(c.GetHeader("Authorization"))
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func currentUser(c *gin.Context) (model.User, bool) {
	value, exists := c.Get(contextUserKey)
	if !exists {
		return model.User{}, false
	}
	user, ok := value.(model.User)
	return user, ok
}

func requestID(c *gin.Context) string {
	value, _ := c.Get(contextRequestID)
	id, _ := value.(string)
	return id
}
