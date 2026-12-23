package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"chainproof/backend/internal/config"
	"chainproof/backend/internal/handover"
	"chainproof/backend/internal/model"
)

type handoverAPI struct {
	domain           handover.Domain
	sender, receiver common.Address
	deployment       handover.Deployment
	confirmer        *handover.AnchorConfirmer
	confirm          func(context.Context, uint64, common.Hash, uint32, common.Hash) (handover.AnchorEvidence, error)
}

func newHandoverAPI(cfg config.Config) *handoverAPI {
	if cfg.HandoverDeploymentFile == "" {
		return nil
	}
	deployment, err := handover.LoadDeployment(cfg.HandoverDeploymentFile)
	if err != nil {
		log.Printf("handover disabled: %v", err)
		return nil
	}
	sender := common.HexToAddress(cfg.HandoverSenderAddress)
	receiver := common.HexToAddress(cfg.HandoverReceiverAddress)
	if !common.IsHexAddress(cfg.HandoverSenderAddress) || !common.IsHexAddress(cfg.HandoverReceiverAddress) ||
		sender == (common.Address{}) || receiver == (common.Address{}) || sender == receiver {
		log.Print("handover disabled: configure distinct sender and receiver wallets")
		return nil
	}
	confirmer := handover.NewAnchorConfirmer(cfg.HandoverRPCURL, deployment)
	return &handoverAPI{
		domain:     handover.Domain{Name: "ChainProof Handover", Version: "1", ChainID: deployment.ChainID, VerifyingContract: deployment.Address},
		sender:     sender,
		receiver:   receiver,
		deployment: deployment,
		confirmer:  confirmer,
		confirm:    confirmer.Confirm,
	}
}

func (h *handoverAPI) scope() string {
	return strings.Join([]string{h.domain.ChainID, h.deployment.GenesisHash.Hex(), h.domain.VerifyingContract.Hex(), h.sender.Hex(), h.receiver.Hex()}, "/")
}

func (h *handoverAPI) close() {
	if h != nil && h.confirmer != nil {
		h.confirmer.Close()
	}
}

func handoverWallet(c *gin.Context) common.Address {
	user, _ := currentUser(c)
	return common.HexToAddress(user.WalletAddress)
}

func (s *Server) handoverRoutes(group *gin.RouterGroup) {
	group.Use(func(c *gin.Context) {
		h := s.handover
		if h == nil {
			fail(c, http.StatusServiceUnavailable, 50301, "科研交接尚未配置")
			return
		}
		wallet := handoverWallet(c)
		if wallet != h.sender && wallet != h.receiver && wallet != h.deployment.Anchor {
			fail(c, http.StatusForbidden, 40301, "当前钱包无权访问此交接")
			return
		}
		c.Next()
	})
	group.GET("", s.handoverList)
	group.POST("/versions", rateLimit(20, time.Minute), s.handoverUpload)
	group.POST("/versions/:id/replace", rateLimit(20, time.Minute), s.handoverReplace)
	group.GET("/versions/:id/file", s.handoverFile)
	group.POST("/versions/:id/delivery", s.handoverSign(false))
	group.POST("/versions/:id/receipt", s.handoverSign(true))
	group.GET("/versions/:id/credential", s.handoverCredential)
	group.POST("/batches", s.handoverPrepare)
	group.POST("/batches/:id/confirm", rateLimit(30, time.Minute), s.handoverConfirm)
}

type handoverVersionView struct {
	ID         uint64            `json:"id"`
	Title      string            `json:"title"`
	ChangeNote string            `json:"changeNote"`
	Delivery   handover.Delivery `json:"delivery"`
	State      string            `json:"state"`
	Commitment string            `json:"commitment,omitempty"`
	BatchID    string            `json:"batchId,omitempty"`
	Anchored   bool              `json:"anchored"`
}

func (h *handoverAPI) versionView(version model.HandoverVersion, batch model.HandoverBatch) handoverVersionView {
	view := handoverVersionView{
		ID: version.ID, Title: version.Title, ChangeNote: version.ChangeNote, State: "draft", Commitment: version.Commitment,
		Delivery: handover.Delivery{
			WorkID: common.HexToHash(version.WorkID), VersionNo: strconv.FormatUint(version.Number, 10),
			ParentCommitment: common.HexToHash(version.ParentCommitment), PDFSHA256: common.HexToHash(version.PDFSHA256),
			MetadataHash: common.HexToHash(version.MetadataHash), Sender: h.sender, Receiver: h.receiver,
		},
	}
	if len(version.ReceiptSignature) != 0 {
		view.State = "received"
	} else if len(version.SenderSignature) != 0 {
		view.State = "delivered"
	}
	if batch.ID != 0 && (batch.VersionOne == version.ID || batch.VersionTwo == version.ID) {
		view.BatchID = strconv.FormatUint(batch.ID, 10)
		view.Anchored = batch.TxHash != ""
	}
	return view
}

func handoverBatchView(batch model.HandoverBatch) gin.H {
	return gin.H{"batchId": strconv.FormatUint(batch.ID, 10), "root": batch.Root, "count": 2,
		"versionIds": []uint64{batch.VersionOne, batch.VersionTwo}, "txHash": batch.TxHash, "anchored": batch.TxHash != ""}
}

func (s *Server) handoverList(c *gin.Context) {
	h := s.handover
	query := s.db.WithContext(c.Request.Context()).Omit("pdf").Where("scope = ?", h.scope())
	if handoverWallet(c) != h.sender {
		query = query.Where("length(sender_signature) > 0")
	}
	var versions []model.HandoverVersion
	if err := query.Order("number").Find(&versions).Error; err != nil {
		fail(c, 500, 50001, "读取交接版本失败")
		return
	}
	var batch model.HandoverBatch
	err := s.db.Where("scope = ?", h.scope()).First(&batch).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 500, 50001, "读取交接批次失败")
		return
	}
	views := make([]handoverVersionView, 0, len(versions))
	for _, version := range versions {
		views = append(views, h.versionView(version, batch))
	}
	response := gin.H{"domain": h.domain, "sender": h.sender, "receiver": h.receiver,
		"anchor": h.deployment.Anchor, "genesisHash": h.deployment.GenesisHash,
		"deploymentBlock": h.deployment.DeploymentBlock, "abi": h.deployment.ABI, "versions": views}
	if batch.ID != 0 {
		response["batch"] = handoverBatchView(batch)
	}
	respondOK(c, response)
}

func (s *Server) handoverUpload(c *gin.Context) {
	h := s.handover
	if handoverWallet(c) != h.sender {
		fail(c, 403, 40301, "仅交付方可上传版本")
		return
	}
	version, ok := s.readHandoverPDF(c)
	if !ok {
		return
	}
	version.Scope, version.Number = h.scope(), 1
	workID := c.PostForm("workId")
	err := s.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if workID == "" {
			var id common.Hash
			if _, err := rand.Read(id[:]); err != nil {
				return err
			}
			version.WorkID = id.Hex()
		} else {
			var parent model.HandoverVersion
			query := tx.Omit("pdf").Where("scope = ? AND work_id = ? AND number = 1", h.scope(), strings.ToLower(workID))
			if err := query.First(&parent).Error; err != nil {
				return err
			}
			if parent.Commitment == "" {
				return errHandoverConflict
			}
			version.Number, version.WorkID, version.ParentCommitment = 2, parent.WorkID, parent.Commitment
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&version)
		if result.Error == nil && result.RowsAffected != 1 {
			return errHandoverConflict
		}
		return result.Error
	})
	if err != nil {
		handoverWriteError(c, err)
		return
	}
	respondCreated(c, h.versionView(version, model.HandoverBatch{}))
}

func (s *Server) readHandoverPDF(c *gin.Context) (model.HandoverVersion, bool) {
	var version model.HandoverVersion
	limit := s.cfg.MaxUploadBytes
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(1<<16))
	form, err := c.MultipartForm()
	if err != nil {
		fail(c, 400, 40001, "无法读取上传文件")
		return version, false
	}
	defer form.RemoveAll()
	file, err := c.FormFile("file")
	if err != nil || file.Size > limit {
		fail(c, 400, 40001, "请选择大小合规的 PDF 文件")
		return version, false
	}
	input, err := file.Open()
	if err != nil {
		fail(c, 400, 40001, "无法打开上传文件")
		return version, false
	}
	defer input.Close()
	pdf, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil || int64(len(pdf)) > limit || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		fail(c, 400, 40001, "PDF 格式或大小不符合要求")
		return version, false
	}
	title, note, err := handover.NormalizeMetadata(c.PostForm("title"), c.PostForm("changeNote"))
	if err != nil || strings.TrimSpace(title) == "" || len(title) > 512 || len(note) > 4096 {
		fail(c, 400, 40001, "请填写标题并检查元数据长度")
		return version, false
	}
	metadataHash, err := handover.MetadataHash(title, note)
	if err != nil {
		fail(c, 400, 40001, "版本元数据无效")
		return version, false
	}
	version.Title, version.ChangeNote = title, note
	version.PDF, version.PDFSHA256, version.MetadataHash = pdf, handover.PDFHash(pdf).Hex(), metadataHash.Hex()
	return version, true
}

const handoverDraftCondition = "coalesce(length(sender_signature), 0) = 0 AND coalesce(length(receipt_signature), 0) = 0"

func (s *Server) handoverReplace(c *gin.Context) {
	h := s.handover
	if handoverWallet(c) != h.sender {
		fail(c, 403, 40301, "仅交付方可替换草稿")
		return
	}
	id, ok := handoverID(c)
	if !ok {
		return
	}
	replacement, ok := s.readHandoverPDF(c)
	if !ok {
		return
	}
	var version model.HandoverVersion
	err := s.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.HandoverVersion{}).Where("scope = ? AND id = ?", h.scope(), id).
			Where(handoverDraftCondition).Select("Title", "ChangeNote", "PDF", "PDFSHA256", "MetadataHash").Updates(replacement)
		if result.Error != nil {
			return result.Error
		}
		if err := tx.Omit("pdf").Where("scope = ? AND id = ?", h.scope(), id).First(&version).Error; err != nil {
			return err
		}
		if result.RowsAffected != 1 {
			return errHandoverConflict
		}
		return nil
	})
	if err != nil {
		handoverWriteError(c, err)
		return
	}
	respondOK(c, h.versionView(version, model.HandoverBatch{}))
}

var errHandoverConflict = errors.New("handover state conflict")

func handoverWriteError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(c, 404, 40401, "交接记录不存在")
	case errors.Is(err, errHandoverConflict):
		fail(c, 409, 40901, "当前交接状态不允许此操作")
	default:
		fail(c, 500, 50001, "交接操作失败")
	}
}

func handoverID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		fail(c, 400, 40001, "交接记录编号无效")
		return 0, false
	}
	return id, true
}

func (s *Server) handoverFile(c *gin.Context) {
	id, ok := handoverID(c)
	if !ok {
		return
	}
	h := s.handover
	wallet := handoverWallet(c)
	if wallet != h.sender && wallet != h.receiver {
		fail(c, 403, 40301, "只有交付双方可以下载 PDF")
		return
	}
	var version model.HandoverVersion
	if err := s.db.Where("scope = ? AND id = ?", h.scope(), id).First(&version).Error; err != nil {
		handoverWriteError(c, err)
		return
	}
	if wallet != h.sender && len(version.SenderSignature) == 0 {
		fail(c, 403, 40301, "版本尚未交付")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", `attachment; filename="paper-v`+strconv.FormatUint(version.Number, 10)+`.pdf"`)
	c.Data(200, "application/pdf", version.PDF)
}

func (s *Server) handoverSign(receipt bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := s.handover
		wallet := handoverWallet(c)
		if (!receipt && wallet != h.sender) || (receipt && wallet != h.receiver) {
			fail(c, 403, 40301, "当前钱包不能签署此声明")
			return
		}
		id, ok := handoverID(c)
		if !ok {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var input struct{ Signature hexutil.Bytes }
		if !bindJSON(c, &input) {
			return
		}
		if len(input.Signature) != 65 {
			fail(c, 400, 40001, "交接签名必须是 65 字节")
			return
		}
		var version model.HandoverVersion
		invalid := errors.New("invalid handover signature")
		err := s.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			if err := tx.Omit("pdf").Where("scope = ? AND id = ?", h.scope(), id).First(&version).Error; err != nil {
				return err
			}
			previous := version.SenderSignature
			if receipt {
				if version.Number != 2 || len(version.SenderSignature) == 0 {
					return errHandoverConflict
				}
				previous = version.ReceiptSignature
			}
			if len(previous) > 0 {
				if bytes.Equal(previous, input.Signature) {
					return nil
				}
				return errHandoverConflict
			}
			if receipt {
				version.ReceiptSignature = input.Signature
			} else {
				version.SenderSignature = input.Signature
			}
			proof, err := handover.VerifyVersion(h.domain, h.versionView(version, model.HandoverBatch{}).Delivery,
				version.SenderSignature, version.ReceiptSignature)
			if err != nil {
				return invalid
			}
			changes := map[string]any{"sender_signature": version.SenderSignature, "receipt_signature": version.ReceiptSignature}
			if version.Number == 1 || receipt {
				version.Commitment, version.Leaf = proof.Commitment.Hex(), proof.Leaf.Hex()
				changes["commitment"], changes["leaf"] = version.Commitment, version.Leaf
			}
			// Only save a signature for the version content that was just verified.
			write := tx.Model(&version).Where(&model.HandoverVersion{
				Scope: h.scope(), PDFSHA256: version.PDFSHA256, MetadataHash: version.MetadataHash,
			}, "Scope", "PDFSHA256", "MetadataHash")
			if receipt {
				write = write.Where("sender_signature = ? AND coalesce(length(receipt_signature), 0) = 0", version.SenderSignature)
			} else {
				write = write.Where(handoverDraftCondition)
			}
			result := write.Updates(changes)
			if result.Error == nil && result.RowsAffected != 1 {
				return errHandoverConflict
			}
			return result.Error
		})
		if errors.Is(err, invalid) {
			fail(c, 400, 40001, "签名与版本或钱包不匹配")
			return
		}
		if err != nil {
			handoverWriteError(c, err)
			return
		}
		respondOK(c, h.versionView(version, model.HandoverBatch{}))
	}
}

func (s *Server) handoverPrepare(c *gin.Context) {
	h := s.handover
	if handoverWallet(c) != h.deployment.Anchor {
		fail(c, 403, 40301, "当前钱包无权锚定")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var input struct{ VersionIDs []uint64 }
	if !bindJSON(c, &input) {
		return
	}
	if len(input.VersionIDs) != 2 || input.VersionIDs[0] == input.VersionIDs[1] {
		fail(c, 400, 40001, "请选择同一作品的两个版本")
		return
	}
	var batch model.HandoverBatch
	err := s.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var versions []model.HandoverVersion
		if err := tx.Omit("pdf").Where("scope = ? AND id IN ?", h.scope(), input.VersionIDs).Order("number").Find(&versions).Error; err != nil {
			return err
		}
		if len(versions) != 2 || versions[0].Commitment == "" || versions[1].Commitment == "" ||
			versions[0].WorkID != versions[1].WorkID || versions[1].ParentCommitment != versions[0].Commitment {
			return errHandoverConflict
		}
		root := handover.ProofRoot(common.HexToHash(versions[0].Leaf), []common.Hash{common.HexToHash(versions[1].Leaf)})
		batch = model.HandoverBatch{Scope: h.scope(), VersionOne: versions[0].ID, VersionTwo: versions[1].ID, Root: root.Hex()}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&batch)
		if result.Error != nil || result.RowsAffected == 1 {
			return result.Error
		}
		return tx.Where("scope = ? AND root = ?", h.scope(), root.Hex()).First(&batch).Error
	})
	if err != nil {
		handoverWriteError(c, err)
		return
	}
	respondOK(c, handoverBatchView(batch))
}

func (s *Server) handoverConfirm(c *gin.Context) {
	h := s.handover
	if handoverWallet(c) != h.deployment.Anchor {
		fail(c, 403, 40301, "当前钱包无权确认批次")
		return
	}
	id, ok := handoverID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var input struct{ TxHash common.Hash }
	if !bindJSON(c, &input) {
		return
	}
	if input.TxHash == (common.Hash{}) {
		fail(c, 400, 40001, "请输入有效的锚定交易哈希")
		return
	}
	var batch model.HandoverBatch
	if err := s.db.Where("scope = ? AND id = ?", h.scope(), id).First(&batch).Error; err != nil {
		handoverWriteError(c, err)
		return
	}
	if batch.TxHash == "" {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		evidence, err := h.confirm(ctx, id, common.HexToHash(batch.Root), 2, input.TxHash)
		if err != nil || evidence.Anchor != h.deployment.Anchor {
			fail(c, 503, 50301, "尚无法确认该锚定交易，请核对交易哈希和链网络后重试")
			return
		}
		encoded, err := json.Marshal(evidence)
		if err != nil {
			handoverWriteError(c, err)
			return
		}
		if err := s.db.Model(&batch).Where("tx_hash = ''").Updates(map[string]any{
			"tx_hash": input.TxHash.Hex(), "evidence": string(encoded),
		}).Error; err != nil {
			handoverWriteError(c, err)
			return
		}
		if err := s.db.First(&batch, id).Error; err != nil {
			handoverWriteError(c, err)
			return
		}
	}
	if batch.TxHash != input.TxHash.Hex() {
		handoverWriteError(c, errHandoverConflict)
		return
	}
	respondOK(c, handoverBatchView(batch))
}

func (s *Server) handoverCredential(c *gin.Context) {
	id, ok := handoverID(c)
	if !ok {
		return
	}
	h := s.handover
	var version model.HandoverVersion
	if err := s.db.Omit("pdf").Where("scope = ? AND id = ?", h.scope(), id).First(&version).Error; err != nil {
		handoverWriteError(c, err)
		return
	}
	var batch model.HandoverBatch
	err := s.db.Where("scope = ? AND (version_one = ? OR version_two = ?) AND tx_hash <> ''", h.scope(), id, id).First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handoverWriteError(c, errHandoverConflict)
		return
	}
	if err != nil {
		handoverWriteError(c, err)
		return
	}
	siblingID := batch.VersionOne
	if siblingID == id {
		siblingID = batch.VersionTwo
	}
	var sibling model.HandoverVersion
	if err := s.db.Select("leaf").First(&sibling, siblingID).Error; err != nil {
		handoverWriteError(c, err)
		return
	}
	var evidence handover.AnchorEvidence
	if err := json.Unmarshal([]byte(batch.Evidence), &evidence); err != nil {
		handoverWriteError(c, err)
		return
	}
	view := h.versionView(version, batch)
	var receipt any
	if len(version.ReceiptSignature) > 0 {
		receipt = hexutil.Encode(version.ReceiptSignature)
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", `attachment; filename="chainproof-v`+view.Delivery.VersionNo+`.json"`)
	c.JSON(200, struct {
		handover.AnchorEvidence
		SchemaVersion int               `json:"schemaVersion"`
		Domain        handover.Domain   `json:"domain"`
		GenesisHash   common.Hash       `json:"genesisHash"`
		Delivery      handover.Delivery `json:"delivery"`
		Title         string            `json:"title"`
		ChangeNote    string            `json:"changeNote"`
		SenderSig     string            `json:"senderSignature"`
		ReceiptSig    any               `json:"receiverSignature"`
		Commitment    string            `json:"versionCommitment"`
		Leaf          string            `json:"leaf"`
		BatchID       string            `json:"batchId"`
		Root          string            `json:"root"`
		Count         uint32            `json:"count"`
		Proof         []string          `json:"proof"`
	}{evidence, 1, h.domain, h.deployment.GenesisHash, view.Delivery, view.Title, view.ChangeNote,
		hexutil.Encode(version.SenderSignature), receipt, version.Commitment, version.Leaf, view.BatchID, batch.Root, 2, []string{sibling.Leaf}})
}
