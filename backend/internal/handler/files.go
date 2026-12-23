package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/model"
)

const maxMultipartFieldBytes = 64 * 1024

func (s *Server) uploadFile(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxUploadBytes+1024*1024)
	mr, err := c.Request.MultipartReader()
	if err != nil {
		fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
		return
	}

	var (
		hasFile      bool
		originalName string
		mimeType     string
		storagePath  string
		written      int64
		digest       string
		providedHash string
	)

	cleanupFile := func() {
		if storagePath != "" {
			_ = os.Remove(storagePath)
			storagePath = ""
		}
	}

	for {
		part, nextErr := mr.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			cleanupFile()
			fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
			return
		}

		name := part.FormName()
		switch name {
		case "sha256":
			raw, readErr := io.ReadAll(io.LimitReader(part, maxMultipartFieldBytes+1))
			_ = part.Close()
			if readErr != nil {
				cleanupFile()
				fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
				return
			}
			if len(raw) > maxMultipartFieldBytes {
				cleanupFile()
				fail(c, http.StatusBadRequest, 40001, "表单字段超出长度限制")
				return
			}
			providedHash = strings.TrimSpace(string(raw))
		case "file":
			// 仅当 part 带有 filename 时才视为文件上传；无 filename 的普通表单字段按非文件字段忽略（与基线 FormFile 行为一致）。
			if part.FileName() == "" {
				_, readErr := io.Copy(io.Discard, io.LimitReader(part, maxMultipartFieldBytes+1))
				_ = part.Close()
				if readErr != nil {
					cleanupFile()
					fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
					return
				}
				continue
			}
			if hasFile {
				_ = part.Close()
				cleanupFile()
				fail(c, http.StatusBadRequest, 40001, "每次只能上传一个文件")
				return
			}
			hasFile = true
			originalName = sanitizeFileName(part.FileName())
			extension := strings.ToLower(filepath.Ext(originalName))
			if _, allowed := allowedUploadExtensions[extension]; !allowed {
				_ = part.Close()
				cleanupFile()
				fail(c, http.StatusUnsupportedMediaType, 41501, "不支持的文件类型，请上传文档、图片、压缩包或常见代码文件")
				return
			}
			mimeType = part.Header.Get("Content-Type")

			storageName := fmt.Sprintf("%d_%s%s", time.Now().UnixNano(), randomHex(8), extension)
			storagePath = filepath.Join(s.cfg.UploadDir, storageName)

			target, createErr := os.Create(storagePath)
			if createErr != nil {
				if mkErr := os.MkdirAll(s.cfg.UploadDir, 0o755); mkErr == nil {
					target, createErr = os.Create(storagePath)
				}
			}
			if createErr != nil {
				_ = part.Close()
				storagePath = ""
				fail(c, http.StatusInternalServerError, 50001, "保存文件失败")
				return
			}

			hasher := sha256.New()
			tracker := &writeErrTracker{w: target}
			n, copyErr := io.Copy(io.MultiWriter(tracker, hasher), io.LimitReader(part, s.cfg.MaxUploadBytes+1))
			closeErr := target.Close()
			_ = part.Close()
			if copyErr != nil {
				cleanupFile()
				if tracker.err != nil {
					fail(c, http.StatusInternalServerError, 50001, "保存文件失败")
					return
				}
				var maxBytesErr *http.MaxBytesError
				if errors.As(copyErr, &maxBytesErr) {
					fail(c, http.StatusRequestEntityTooLarge, 41301, "文件超过大小限制")
					return
				}
				// 读 part 出错（如截断的 multipart / io.ErrUnexpectedEOF）归类为客户端上传格式/体错误（与基线 ParseMultipartForm 一致返回 413）。
				fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
				return
			}
			if closeErr != nil {
				cleanupFile()
				fail(c, http.StatusInternalServerError, 50001, "保存文件失败")
				return
			}
			if n > s.cfg.MaxUploadBytes {
				cleanupFile()
				fail(c, http.StatusRequestEntityTooLarge, 41301, "文件超过大小限制")
				return
			}
			written = n
			digest = "0x" + hex.EncodeToString(hasher.Sum(nil))
		default:
			_, readErr := io.Copy(io.Discard, io.LimitReader(part, maxMultipartFieldBytes+1))
			_ = part.Close()
			if readErr != nil {
				cleanupFile()
				fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
				return
			}
		}
	}

	if !hasFile {
		cleanupFile()
		fail(c, http.StatusBadRequest, 40001, "缺少文件字段 file")
		return
	}

	if providedHash != "" && normalizeHash(providedHash) != normalizeHash(digest) {
		cleanupFile()
		fail(c, http.StatusBadRequest, 40001, "前端哈希与后端计算结果不一致")
		return
	}

	asset := model.FileAsset{
		OwnerID:     user.ID,
		FileName:    originalName,
		MimeType:    mimeType,
		SizeBytes:   written,
		StoragePath: storagePath,
		SHA256:      digest,
	}
	if err := s.db.Create(&asset).Error; err != nil {
		cleanupFile()
		fail(c, http.StatusInternalServerError, 50001, "保存文件元数据失败")
		return
	}

	s.audit(c, "file.upload", "file", uintToString(asset.ID), gin.H{
		"fileName": asset.FileName,
		"sha256":   asset.SHA256,
		"size":     asset.SizeBytes,
	})

	respondCreated(c, gin.H{
		"fileId":    asset.ID,
		"fileName":  asset.FileName,
		"mimeType":  asset.MimeType,
		"sizeBytes": asset.SizeBytes,
		"sha256":    asset.SHA256,
		"url":       fmt.Sprintf("/api/v1/files/%d", asset.ID),
	})
}

func (s *Server) downloadFile(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "文件 ID 不正确")
		return
	}

	user, _ := currentUser(c)
	var asset model.FileAsset
	if err := s.readDB.First(&asset, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "文件不存在")
		return
	}
	if asset.OwnerID != user.ID && user.Role != "teacher" && user.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权访问该文件")
		return
	}

	if _, err := os.Stat(asset.StoragePath); err != nil {
		fail(c, http.StatusNotFound, 40401, "文件已丢失")
		return
	}

	// 私有文件必须始终经鉴权重验，禁止跨账号浏览器缓存复用；借助强 ETag + no-cache 实现条件 304。
	etag := formatETag(normalizeHash(asset.SHA256))
	c.Header("ETag", etag)
	c.Header("Cache-Control", "private, no-cache")
	appendVary(c.Writer.Header(), "Authorization")

	s.audit(c, "file.download", "file", uintToString(asset.ID), gin.H{"fileName": asset.FileName})
	if matchIfNoneMatch(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.FileAttachment(asset.StoragePath, asset.FileName)
}

var allowedUploadExtensions = map[string]struct{}{
	".pdf": {}, ".doc": {}, ".docx": {}, ".ppt": {}, ".pptx": {}, ".xls": {}, ".xlsx": {},
	".txt": {}, ".md": {}, ".markdown": {}, ".csv": {}, ".json": {}, ".xml": {}, ".yaml": {}, ".yml": {}, ".log": {},
	".tex": {}, ".rtf": {}, ".odt": {}, ".ods": {}, ".odp": {},
	".zip": {}, ".rar": {}, ".7z": {}, ".tar": {}, ".gz": {},
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {}, ".bmp": {}, ".svg": {},
	".py": {}, ".js": {}, ".mjs": {}, ".cjs": {}, ".ts": {}, ".tsx": {}, ".jsx": {},
	".java": {}, ".kt": {}, ".kts": {}, ".c": {}, ".h": {}, ".cpp": {}, ".hpp": {}, ".cc": {},
	".cs": {}, ".go": {}, ".rs": {}, ".rb": {}, ".php": {}, ".swift": {}, ".m": {}, ".mm": {},
	".sol": {}, ".sql": {}, ".r": {}, ".ipynb": {}, ".html": {}, ".htm": {}, ".css": {},
	".scss": {}, ".less": {}, ".vue": {}, ".svelte": {},
}

// listFiles 列出当前用户可访问的已上传文件。
func (s *Server) listFiles(c *gin.Context) {
	user, _ := currentUser(c)
	page, pageSize := pagination(c)
	query := s.readDB.Model(&model.FileAsset{})

	if user.Role == "student" {
		query = query.Where("owner_id = ?", user.ID)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("file_name LIKE ? OR sha256 LIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询文件失败")
		return
	}

	var assets []model.FileAsset
	if err := query.
		Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&assets).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询文件失败")
		return
	}

	respondOK(c, gin.H{
		"items":    assets,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
	})
}

func (s *Server) deleteFile(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "文件 ID 不正确")
		return
	}

	user, _ := currentUser(c)
	var asset model.FileAsset
	if err := s.db.First(&asset, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "文件不存在")
		return
	}
	if asset.OwnerID != user.ID && user.Role != "teacher" && user.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权删除该文件")
		return
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// 解除留证索引对文件的引用，避免留下悬空 file_id。
		if err := tx.Model(&model.Submission{}).
			Where("file_id = ?", asset.ID).
			Update("file_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&model.FileAsset{}, asset.ID).Error
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "删除文件失败")
		return
	}

	_ = os.Remove(asset.StoragePath)
	s.audit(c, "file.delete", "file", uintToString(asset.ID), gin.H{
		"fileName": asset.FileName,
		"sha256":   asset.SHA256,
	})
	respondOK(c, gin.H{"id": asset.ID, "deleted": true})
}

type writeErrTracker struct {
	w   io.Writer
	err error
}

func (t *writeErrTracker) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err != nil {
		t.err = err
	}
	return n, err
}

func sanitizeFileName(name string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if index := strings.LastIndex(clean, "/"); index >= 0 {
		clean = clean[index+1:]
	}
	if clean == "" || clean == "." || clean == ".." {
		return "file"
	}

	runes := []rune(clean)
	if len(runes) <= 180 {
		return clean
	}

	extension := filepath.Ext(clean)
	extensionRunes := []rune(extension)
	keep := 180 - len(extensionRunes)
	if keep < 1 {
		keep = 1
	}
	return string(runes[:keep]) + extension
}

func randomHex(size int) string {
	buffer := make([]byte, size)
	_, _ = rand.Read(buffer)
	return hex.EncodeToString(buffer)
}

func normalizeHash(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.TrimPrefix(value, "0x")
}

func formatETag(hexDigest string) string {
	return `"` + hexDigest + `"`
}

func matchIfNoneMatch(headerValue, etag string) bool {
	headerValue = strings.TrimSpace(headerValue)
	if headerValue == "" || etag == "" {
		return false
	}
	if headerValue == "*" {
		return true
	}
	for _, token := range strings.Split(headerValue, ",") {
		candidate := strings.TrimSpace(token)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}
