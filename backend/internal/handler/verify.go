package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/model"
)

var hashPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{64}$`)

func (s *Server) verifyFile(c *gin.Context) {
	digest, fileName, err := s.hashUploadedFile(c)
	if err != nil {
		fail(c, http.StatusBadRequest, 40001, err.Error())
		return
	}
	s.verifyByHash(c, digest, fileName)
}

func (s *Server) verifyHash(c *gin.Context) {
	hash := strings.ToLower(strings.TrimSpace(c.Param("hash")))
	if !hashPattern.MatchString(hash) {
		fail(c, http.StatusBadRequest, 40001, "哈希格式不正确")
		return
	}
	s.verifyByHash(c, hash, "")
}

func (s *Server) verifyByHash(c *gin.Context, hash, fileName string) {
	hash = strings.ToLower(hash)

	var chainRecord *chain.Submission
	chainError := ""
	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()

		record, err := s.chain.FirstSubmissionByHash(ctx, hash)
		if err != nil {
			chainError = err.Error()
		} else if record != nil {
			if record.BlockTime.IsZero() && record.Timestamp > 0 {
				record.BlockTime = time.Unix(int64(record.Timestamp), 0)
			}
			chainRecord = record
		}
	}

	var sameHashRecords []model.Submission
	_ = s.db.
		Where("file_hash = ?", hash).
		Order("chain_submission_id ASC").
		Find(&sameHashRecords).Error

	source := "none"
	var firstRecord interface{}
	if chainRecord != nil {
		source = "chain"
		view := chainSubmissionView(*chainRecord)
		// view 调用拿不到块号；若该记录已被索引，用数据库中的块号补齐
		for _, row := range sameHashRecords {
			if row.ChainSubmissionID == chainRecord.ID {
				view["blockNumber"] = row.BlockNumber
				break
			}
		}
		firstRecord = view
	} else if len(sameHashRecords) > 0 {
		source = "database"
		firstRecord = sameHashRecords[0]
	}

	respondOK(c, gin.H{
		"sha256":          hash,
		"fileName":        fileName,
		"found":           firstRecord != nil,
		"source":          source,
		"firstRecord":     firstRecord,
		"sameHashRecords": sameHashRecords,
		"chainError":      chainError,
	})
}

func chainSubmissionView(submission chain.Submission) gin.H {
	blockTime := submission.BlockTime
	if blockTime.IsZero() && submission.Timestamp > 0 {
		blockTime = time.Unix(int64(submission.Timestamp), 0)
	}
	return gin.H{
		"id":           submission.ID,
		"assignmentId": submission.AssignmentID,
		"submitter":    submission.Submitter,
		"fileHash":     submission.FileHash,
		"fileName":     submission.FileName,
		"uri":          submission.URI,
		"blockNumber":  submission.BlockNumber,
		"blockTime":    blockTime,
		"late":         submission.Late,
		"duplicate":    submission.Duplicate,
	}
}

func (s *Server) hashUploadedFile(c *gin.Context) (string, string, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxUploadBytes+1024*1024)
	if err := c.Request.ParseMultipartForm(s.cfg.MaxUploadBytes); err != nil {
		return "", "", errors.New("文件过大或上传格式不正确")
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}

	header, err := c.FormFile("file")
	if err != nil {
		return "", "", errors.New("缺少文件字段 file")
	}
	if header.Size > s.cfg.MaxUploadBytes {
		return "", "", errors.New("文件超过大小限制")
	}

	file, err := header.Open()
	if err != nil {
		return "", "", errors.New("无法读取上传文件")
	}
	defer file.Close()

	hasher := sha256.New()
	written, err := io.Copy(hasher, io.LimitReader(file, s.cfg.MaxUploadBytes+1))
	if err != nil {
		return "", "", errors.New("计算文件哈希失败")
	}
	if written > s.cfg.MaxUploadBytes {
		return "", "", errors.New("文件超过大小限制")
	}

	return "0x" + hex.EncodeToString(hasher.Sum(nil)), header.Filename, nil
}
