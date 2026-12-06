package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

func (s *Server) uploadFile(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxUploadBytes+1024*1024)
	if err := c.Request.ParseMultipartForm(s.cfg.MaxUploadBytes); err != nil {
		fail(c, http.StatusRequestEntityTooLarge, 41301, "文件过大或上传格式不正确")
		return
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, 40001, "缺少文件字段 file")
		return
	}
	if fileHeader.Size > s.cfg.MaxUploadBytes {
		fail(c, http.StatusRequestEntityTooLarge, 41301, "文件超过大小限制")
		return
	}

	originalName := sanitizeFileName(fileHeader.Filename)
	extension := strings.ToLower(filepath.Ext(originalName))
	if _, allowed := allowedUploadExtensions[extension]; !allowed {
		fail(c, http.StatusUnsupportedMediaType, 41501, "不支持的文件类型，请上传文档、图片、压缩包或常见代码文件")
		return
	}

	source, err := fileHeader.Open()
	if err != nil {
		fail(c, http.StatusBadRequest, 40001, "无法读取上传文件")
		return
	}
	defer source.Close()

	if err := os.MkdirAll(s.cfg.UploadDir, 0o755); err != nil {
		fail(c, http.StatusInternalServerError, 50001, "创建上传目录失败")
		return
	}

	storageName := fmt.Sprintf("%d_%s%s", time.Now().UnixNano(), randomHex(8), extension)
	storagePath := filepath.Join(s.cfg.UploadDir, storageName)

	target, err := os.Create(storagePath)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "保存文件失败")
		return
	}

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(target, hasher), io.LimitReader(source, s.cfg.MaxUploadBytes+1))
	closeErr := target.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(storagePath)
		fail(c, http.StatusInternalServerError, 50001, "保存文件失败")
		return
	}
	if written > s.cfg.MaxUploadBytes {
		_ = os.Remove(storagePath)
		fail(c, http.StatusRequestEntityTooLarge, 41301, "文件超过大小限制")
		return
	}

	digest := "0x" + hex.EncodeToString(hasher.Sum(nil))
	if provided := strings.TrimSpace(c.PostForm("sha256")); provided != "" {
		if normalizeHash(provided) != normalizeHash(digest) {
			_ = os.Remove(storagePath)
			fail(c, http.StatusBadRequest, 40001, "前端哈希与后端计算结果不一致")
			return
		}
	}

	asset := model.FileAsset{
		OwnerID:     user.ID,
		FileName:    originalName,
		MimeType:    fileHeader.Header.Get("Content-Type"),
		SizeBytes:   written,
		StoragePath: storagePath,
		SHA256:      digest,
	}
	if err := s.db.Create(&asset).Error; err != nil {
		_ = os.Remove(storagePath)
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
	if err := s.db.First(&asset, id).Error; err != nil {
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
	s.audit(c, "file.download", "file", uintToString(asset.ID), gin.H{"fileName": asset.FileName})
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

// sanitizeFileName 去掉客户端上传路径，并限制展示名称长度。
func (s *Server) listFiles(c *gin.Context) {
	user, _ := currentUser(c)
	page, pageSize := pagination(c)
	query := s.db.Model(&model.FileAsset{})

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
		// 解除提交索引对文件的引用，避免留下悬空 file_id。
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
