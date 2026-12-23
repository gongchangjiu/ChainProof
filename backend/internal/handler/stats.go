package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/model"
)

func (s *Server) statsOverview(c *gin.Context) {
	var assignments, batches int64
	var subAgg struct {
		Total      int64
		Duplicates int64
	}
	s.readDB.Model(&model.Assignment{}).Count(&assignments)
	s.readDB.Model(&model.Submission{}).
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN duplicate = 1 THEN 1 ELSE 0 END), 0) AS duplicates").
		Scan(&subAgg)
	s.readDB.Model(&model.Batch{}).Count(&batches)

	payload := gin.H{
		"assignments": assignments,
		"submissions": subAgg.Total,
		"batches":     batches,
		"duplicates":  subAgg.Duplicates,
	}

	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		if chainStats, err := s.chainCache.Stats(ctx, s.chain); err == nil {
			payload["chain"] = chainStats
		} else {
			payload["chainError"] = err.Error()
		}
	}

	respondOK(c, payload)
}

func (s *Server) assignmentStats(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "成果任务 ID 不正确")
		return
	}

	var assignment model.Assignment
	if err := s.readDB.First(&assignment, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "成果任务不存在")
		return
	}

	var agg struct {
		Total     int64
		Late      int64
		Duplicate int64
	}
	s.readDB.Model(&model.Submission{}).
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN late = 1 THEN 1 ELSE 0 END), 0) AS late, COALESCE(SUM(CASE WHEN duplicate = 1 THEN 1 ELSE 0 END), 0) AS duplicate").
		Where("assignment_id = ?", id).
		Scan(&agg)

	respondOK(c, gin.H{
		"assignment":  assignment,
		"submissions": agg.Total,
		"late":        agg.Late,
		"duplicate":   agg.Duplicate,
	})
}

func (s *Server) studentStats(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "用户 ID 不正确")
		return
	}

	user, _ := currentUser(c)
	if user.Role == "student" && user.ID != id {
		fail(c, http.StatusForbidden, 40301, "只能查看自己的统计")
		return
	}

	var target model.User
	if err := s.readDB.First(&target, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "用户不存在")
		return
	}

	var agg struct {
		Total     int64
		Late      int64
		Duplicate int64
	}
	s.readDB.Model(&model.Submission{}).
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN late = 1 THEN 1 ELSE 0 END), 0) AS late, COALESCE(SUM(CASE WHEN duplicate = 1 THEN 1 ELSE 0 END), 0) AS duplicate").
		Where("user_id = ?", id).
		Scan(&agg)

	respondOK(c, gin.H{
		"user":        target,
		"submissions": agg.Total,
		"late":        agg.Late,
		"duplicate":   agg.Duplicate,
	})
}

// sqliteUTCString 把时间归一化为 UTC 文本，配合 SQLite datetime() 处理带时区偏移的存量值。
func sqliteUTCString(value time.Time) string {
	return value.UTC().Format("2006-01-02 15:04:05")
}

func (s *Server) exportReport(c *gin.Context) {
	query := s.readDB.Model(&model.Submission{})

	if assignmentID := strings.TrimSpace(c.Query("assignmentId")); assignmentID != "" {
		query = query.Where("assignment_id = ?", assignmentID)
	}
	if chainAssignmentID := strings.TrimSpace(c.Query("chainAssignmentId")); chainAssignmentID != "" {
		if parsed, err := strconv.ParseUint(chainAssignmentID, 10, 64); err == nil {
			query = query.Where("chain_assignment_id = ?", parsed)
		}
	}
	if from := strings.TrimSpace(c.Query("from")); from != "" {
		parsed, err := time.Parse(time.RFC3339, from)
		if err != nil {
			fail(c, http.StatusBadRequest, 40001, "from 必须是 RFC3339 时间")
			return
		}
		query = query.Where("datetime(block_time) >= datetime(?)", sqliteUTCString(parsed))
	}
	if to := strings.TrimSpace(c.Query("to")); to != "" {
		parsed, err := time.Parse(time.RFC3339, to)
		if err != nil {
			fail(c, http.StatusBadRequest, 40001, "to 必须是 RFC3339 时间")
			return
		}
		query = query.Where("datetime(block_time) <= datetime(?)", sqliteUTCString(parsed))
	}

	// 使用游标分批短查询 + 内存溢写临时文件缓冲：
	// 1. 每批 500 行查完立刻归还 readDB 连接池，慢速下载不会占满连接池拖死 authRequired；
	// 2. 全部数据查询并格式化成功前不写 200 响应头，任意批次失败直接返回 500 且不记成功审计。
	const (
		exportBatchSize  = 500
		exportSpillLimit = 1 << 20 // 1 MiB 以上溢写到系统临时文件，限制内存峰值
	)

	var (
		memBuf    bytes.Buffer
		spillFile *os.File
		dst       io.Writer = &memBuf
	)
	defer func() {
		if spillFile != nil {
			name := spillFile.Name()
			_ = spillFile.Close()
			_ = os.Remove(name)
		}
	}()

	_, _ = dst.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(dst)
	if err := writer.Write([]string{
		"chainSubmissionId", "assignmentId", "fileName", "fileHash", "submitter",
		"blockTime", "late", "duplicate", "txHash",
	}); err != nil {
		fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
		return
	}

	var lastID uint64
	count := 0
	for {
		var batch []model.Submission
		batchQuery := query.Session(&gorm.Session{})
		if lastID > 0 {
			batchQuery = batchQuery.Where("chain_submission_id > ?", lastID)
		}
		if err := batchQuery.Order("chain_submission_id ASC").Limit(exportBatchSize).Find(&batch).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
			return
		}
		if len(batch) == 0 {
			break
		}

		for _, submission := range batch {
			if err := writer.Write([]string{
				strconv.FormatUint(submission.ChainSubmissionID, 10),
				strconv.FormatUint(uint64(submission.AssignmentID), 10),
				csvCell(submission.FileName),
				csvCell(submission.FileHash),
				csvCell(submission.Submitter),
				submission.BlockTime.Format(time.RFC3339),
				strconv.FormatBool(submission.Late),
				strconv.FormatBool(submission.Duplicate),
				csvCell(submission.TxHash),
			}); err != nil {
				fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
				return
			}
			count++
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
			return
		}

		if spillFile == nil && memBuf.Len() > exportSpillLimit {
			tmp, tmpErr := os.CreateTemp("", "chainproof-export-*.csv")
			if tmpErr != nil {
				fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
				return
			}
			if _, wErr := tmp.Write(memBuf.Bytes()); wErr != nil {
				_ = tmp.Close()
				_ = os.Remove(tmp.Name())
				fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
				return
			}
			memBuf.Reset()
			spillFile = tmp
			dst = spillFile
			writer = csv.NewWriter(dst)
		}

		lastID = batch[len(batch)-1].ChainSubmissionID
		if len(batch) < exportBatchSize {
			break
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
		return
	}

	filename := fmt.Sprintf("chainproof-submissions-%s.csv", time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Writer.WriteHeader(http.StatusOK)

	if spillFile != nil {
		if _, err := spillFile.Seek(0, io.SeekStart); err != nil {
			log.Printf("export csv seek temp file failed: %v", err)
			return
		}
		if _, err := io.Copy(c.Writer, spillFile); err != nil {
			log.Printf("export csv stream temp file failed: %v", err)
			return
		}
	} else {
		if _, err := c.Writer.Write(memBuf.Bytes()); err != nil {
			log.Printf("export csv write response failed: %v", err)
			return
		}
	}

	s.audit(c, "report.export", "submission", "all", gin.H{"count": count})
}

// csvCell 防止表格软件把用户可控字段当作公式执行。
func csvCell(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

func (s *Server) listAuditLogs(c *gin.Context) {
	s.FlushAudit(c.Request.Context())

	page, pageSize := pagination(c)
	query := s.readDB.Model(&model.AuditLog{})
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		query = query.Where("action = ?", action)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询审计日志失败")
		return
	}

	var logs []model.AuditLog
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询审计日志失败")
		return
	}

	respondOK(c, gin.H{
		"items":    logs,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
	})
}
