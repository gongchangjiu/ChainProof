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
	"sync"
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

	var (
		chainRecord     *chain.Submission
		chainError      string
		sameHashRecords []model.Submission
		wg              sync.WaitGroup
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = s.readDB.
			Where("file_hash = ?", hash).
			Order("chain_submission_id ASC").
			Find(&sameHashRecords).Error
	}()

		var cacheGen uint64
		var fetchedFromChain bool
		if s.chain != nil {
			if cached, ok := s.chainCache.GetFirstSubmissionByHash(hash); ok &&
				s.chainCache.EnsureChainAnchorFresh(c.Request.Context(), s.chain) {
				chainRecord = cached
			} else {
				cacheGen = s.chainCache.Generation()
				fetchedFromChain = true
				wg.Add(1)
				go func() {
					defer wg.Done()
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
				}()
			}
		}

		wg.Wait()

		source := "none"
		var firstRecord interface{}
		if chainRecord != nil {
			source = "chain"
			view := chainSubmissionView(*chainRecord)
			// view 调用拿不到块号；若该记录已被索引，用数据库中的块号补齐
			var indexedBlock uint64
			for _, row := range sameHashRecords {
				if row.ChainSubmissionID == chainRecord.ID {
					indexedBlock = row.BlockNumber
					view["blockNumber"] = row.BlockNumber
					break
				}
			}
			// 仅当记录已被 Indexer 检查点覆盖且达到足够确认深度时才缓存，避免浅层/检查点后回滚造成误判。
			if fetchedFromChain && indexedBlock > 0 && s.isChainBlockConfirmed(c.Request.Context(), indexedBlock) {
				s.chainCache.SetFirstSubmissionByHash(cacheGen, hash, *chainRecord)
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
	mr, err := c.Request.MultipartReader()
	if err != nil {
		return "", "", errors.New("文件过大或上传格式不正确")
	}

	for {
		part, nextErr := mr.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", "", errors.New("文件过大或上传格式不正确")
		}
			if part.FormName() != "file" || part.FileName() == "" {
				_, _ = io.Copy(io.Discard, io.LimitReader(part, maxMultipartFieldBytes+1))
				_ = part.Close()
				continue
			}

		fileName := part.FileName()
		hasher := sha256.New()
		written, copyErr := io.Copy(hasher, io.LimitReader(part, s.cfg.MaxUploadBytes+1))
		_ = part.Close()
		if copyErr != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(copyErr, &maxBytesErr) {
				return "", "", errors.New("文件超过大小限制")
			}
			return "", "", errors.New("计算文件哈希失败")
		}
		if written > s.cfg.MaxUploadBytes {
			return "", "", errors.New("文件超过大小限制")
		}
		return "0x" + hex.EncodeToString(hasher.Sum(nil)), fileName, nil
	}

	return "", "", errors.New("缺少文件字段 file")
}
