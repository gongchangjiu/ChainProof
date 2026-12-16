package handler

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/model"
)

func (s *Server) statsOverview(c *gin.Context) {
	var assignments, submissions, batches, duplicates int64
	s.db.Model(&model.Assignment{}).Count(&assignments)
	s.db.Model(&model.Submission{}).Count(&submissions)
	s.db.Model(&model.Batch{}).Count(&batches)
	s.db.Model(&model.Submission{}).Where("duplicate = ?", true).Count(&duplicates)

	payload := gin.H{
		"assignments": assignments,
		"submissions": submissions,
		"batches":     batches,
		"duplicates":  duplicates,
	}

	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		if chainStats, err := s.chain.Stats(ctx); err == nil {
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
	if err := s.db.First(&assignment, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "成果任务不存在")
		return
	}

	var total, late, duplicate int64
	s.db.Model(&model.Submission{}).Where("assignment_id = ?", id).Count(&total)
	s.db.Model(&model.Submission{}).Where("assignment_id = ? AND late = ?", id, true).Count(&late)
	s.db.Model(&model.Submission{}).Where("assignment_id = ? AND duplicate = ?", id, true).Count(&duplicate)

	respondOK(c, gin.H{
		"assignment":  assignment,
		"submissions": total,
		"late":        late,
		"duplicate":   duplicate,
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
	if err := s.db.First(&target, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "用户不存在")
		return
	}

	var total, late, duplicate int64
	s.db.Model(&model.Submission{}).Where("user_id = ?", id).Count(&total)
	s.db.Model(&model.Submission{}).Where("user_id = ? AND late = ?", id, true).Count(&late)
	s.db.Model(&model.Submission{}).Where("user_id = ? AND duplicate = ?", id, true).Count(&duplicate)

	respondOK(c, gin.H{
		"user":        target,
		"submissions": total,
		"late":        late,
		"duplicate":   duplicate,
	})
}

// sqliteUTCString 把时间归一化为 UTC 文本，配合 SQLite datetime() 处理带时区偏移的存量值。
func sqliteUTCString(value time.Time) string {
	return value.UTC().Format("2006-01-02 15:04:05")
}

func (s *Server) exportReport(c *gin.Context) {
	query := s.db.Model(&model.Submission{})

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

	var submissions []model.Submission
	if err := query.Order("chain_submission_id ASC").Find(&submissions).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "导出数据失败")
		return
	}

	filename := fmt.Sprintf("chainproof-submissions-%s.csv", time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Writer.WriteHeader(http.StatusOK)
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})

	writer := csv.NewWriter(c.Writer)
	_ = writer.Write([]string{
		"chainSubmissionId", "assignmentId", "fileName", "fileHash", "submitter",
		"blockTime", "late", "duplicate", "txHash",
	})
	for _, submission := range submissions {
		_ = writer.Write([]string{
			strconv.FormatUint(submission.ChainSubmissionID, 10),
			strconv.FormatUint(uint64(submission.AssignmentID), 10),
			csvCell(submission.FileName),
			csvCell(submission.FileHash),
			csvCell(submission.Submitter),
			submission.BlockTime.Format(time.RFC3339),
			strconv.FormatBool(submission.Late),
			strconv.FormatBool(submission.Duplicate),
			csvCell(submission.TxHash),
		})
	}
	writer.Flush()

	s.audit(c, "report.export", "submission", "all", gin.H{"count": len(submissions)})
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
	page, pageSize := pagination(c)
	query := s.db.Model(&model.AuditLog{})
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
