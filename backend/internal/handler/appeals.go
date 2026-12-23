package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/model"
)

type appealView struct {
	model.Appeal
	ChainSubmissionID uint64 `json:"chainSubmissionId"`
	FileName          string `json:"fileName"`
}

func (s *Server) createAppeal(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	var request struct {
		SubmissionID      *uint   `json:"submissionId"`
		ChainSubmissionID *uint64 `json:"chainSubmissionId"`
		Reason            string  `json:"reason" binding:"required"`
	}
	if !bindJSON(c, &request) {
		return
	}
	reason := strings.TrimSpace(request.Reason)
	if len(reason) < 4 {
		fail(c, http.StatusBadRequest, 40001, "申诉理由至少 4 个字")
		return
	}

	var submission model.Submission
	var err error
	switch {
	case request.SubmissionID != nil:
		err = s.db.First(&submission, *request.SubmissionID).Error
	case request.ChainSubmissionID != nil:
		err = s.db.Where("chain_submission_id = ?", *request.ChainSubmissionID).First(&submission).Error
	default:
		fail(c, http.StatusBadRequest, 40001, "缺少 submissionId 或 chainSubmissionId")
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) && request.ChainSubmissionID != nil && s.chain != nil {
		// 刚完成留证的记录可能还没被 3 秒轮询的索引器写入；直接回读链上并补一条本地索引。
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		onChain, chainErr := s.chain.SubmissionByID(ctx, *request.ChainSubmissionID)
		if chainErr != nil {
			fail(c, http.StatusBadGateway, 50201, "读取链上留证记录失败: "+chainErr.Error())
			return
		}
		if onChain == nil {
			fail(c, http.StatusNotFound, 40401, "链上不存在该留证记录")
			return
		}
		if !strings.EqualFold(onChain.Submitter, user.WalletAddress) {
			fail(c, http.StatusForbidden, 40301, "只能对自己的留证成果发起申诉")
			return
		}

		assignmentID := uint(0)
		var assignment model.Assignment
		if err := s.db.Where("chain_assignment_id = ?", onChain.AssignmentID).First(&assignment).Error; err == nil {
			assignmentID = assignment.ID
		}
		submission = model.Submission{
			ChainSubmissionID: onChain.ID,
			ChainAssignmentID: onChain.AssignmentID,
			AssignmentID:      assignmentID,
			UserID:            user.ID,
			Submitter:         onChain.Submitter,
			FileHash:          onChain.FileHash,
			FileName:          onChain.FileName,
			URI:               onChain.URI,
			BlockTime:         time.Unix(int64(onChain.Timestamp), 0),
			Late:              onChain.Late,
			Duplicate:         onChain.Duplicate,
		}
		if createErr := s.db.Create(&submission).Error; createErr != nil {
			if requeryErr := s.db.Where("chain_submission_id = ?", onChain.ID).First(&submission).Error; requeryErr != nil {
				fail(c, http.StatusInternalServerError, 50001, "保存留证索引失败")
				return
			}
		}
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusNotFound, 40401, "留证记录不存在")
		return
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}
	if submission.UserID != user.ID {
		// 索引器可能先创建了 UserID=0 的记录；留证者地址一致时允许认领。
		if submission.UserID == 0 && strings.EqualFold(submission.Submitter, user.WalletAddress) {
			_ = s.db.Model(&submission).Update("user_id", user.ID).Error
			submission.UserID = user.ID
		} else {
			fail(c, http.StatusForbidden, 40301, "只能对自己的留证成果发起申诉")
			return
		}
	}

	appeal := model.Appeal{
		SubmissionID: submission.ID,
		UserID:       user.ID,
		Reason:       reason,
		Status:       "pending",
	}
	if err := s.db.Create(&appeal).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "创建申诉失败")
		return
	}

	s.audit(c, "appeal.create", "appeal", uintToString(appeal.ID), gin.H{
		"submissionId":      submission.ID,
		"chainSubmissionId": submission.ChainSubmissionID,
	})
	respondCreated(c, appealView{
		Appeal:            appeal,
		ChainSubmissionID: submission.ChainSubmissionID,
		FileName:          submission.FileName,
	})
}

func (s *Server) listAppeals(c *gin.Context) {
	user, _ := currentUser(c)
	page, pageSize := pagination(c)

	query := s.readDB.Model(&model.Appeal{})
	if user.Role == "student" {
		query = query.Where("user_id = ?", user.ID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询申诉失败")
		return
	}

	var appeals []model.Appeal
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&appeals).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询申诉失败")
		return
	}

	submissionIDs := make([]uint, 0, len(appeals))
	for _, appeal := range appeals {
		submissionIDs = append(submissionIDs, appeal.SubmissionID)
	}
	submissionMap := map[uint]model.Submission{}
	if len(submissionIDs) > 0 {
		var submissions []model.Submission
		_ = s.readDB.Where("id IN ?", submissionIDs).Find(&submissions).Error
		for _, submission := range submissions {
			submissionMap[submission.ID] = submission
		}
	}

	items := make([]appealView, 0, len(appeals))
	for _, appeal := range appeals {
		submission := submissionMap[appeal.SubmissionID]
		items = append(items, appealView{
			Appeal:            appeal,
			ChainSubmissionID: submission.ChainSubmissionID,
			FileName:          submission.FileName,
		})
	}

	respondOK(c, gin.H{
		"items":    items,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
	})
}

func (s *Server) resolveAppeal(c *gin.Context) {
	appealID, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "申诉 ID 不正确")
		return
	}

	var request struct {
		Status     string `json:"status" binding:"required"`
		Resolution string `json:"resolution"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if request.Status != "accepted" && request.Status != "rejected" {
		fail(c, http.StatusBadRequest, 40001, "处理结果只能是 accepted 或 rejected")
		return
	}

	var appeal model.Appeal
	if err := s.db.First(&appeal, appealID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "申诉不存在")
		return
	}
	if appeal.Status != "pending" {
		fail(c, http.StatusConflict, 40901, "该申诉已处理")
		return
	}

	appeal.Status = request.Status
	appeal.Resolution = strings.TrimSpace(request.Resolution)
	if err := s.db.Save(&appeal).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "保存申诉处理结果失败")
		return
	}

	title := "申诉已受理"
	tone := "accepted"
	if request.Status == "rejected" {
		title = "申诉未通过"
		tone = "rejected"
	}
	notification := model.Notification{
		UserID: appeal.UserID,
		Type:   "appeal",
		Title:  title,
		Body:   appeal.Resolution,
	}
	if notification.Body == "" {
		notification.Body = "项目负责人已完成申诉处理（" + tone + "）。"
	}
	if err := s.db.Create(&notification).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "创建通知失败")
		return
	}

	s.audit(c, "appeal.resolve", "appeal", uintToString(appeal.ID), gin.H{
		"status":     appeal.Status,
		"resolution": appeal.Resolution,
	})
	respondOK(c, gin.H{
		"appeal":       appeal,
		"notification": notification,
	})
}

func (s *Server) listNotifications(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}
	page, pageSize := pagination(c)

	query := s.readDB.Model(&model.Notification{}).Where("user_id = ?", user.ID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询通知失败")
		return
	}

	var notifications []model.Notification
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&notifications).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询通知失败")
		return
	}

	var unread int64
	_ = s.readDB.Model(&model.Notification{}).
		Where("user_id = ? AND read_at IS NULL", user.ID).
		Count(&unread).Error

	respondOK(c, gin.H{
		"items":    notifications,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
		"unread":   unread,
	})
}

func (s *Server) markNotificationRead(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}
	notificationID, valid := parseID(c.Param("id"))
	if !valid {
		fail(c, http.StatusBadRequest, 40001, "通知 ID 不正确")
		return
	}

	var notification model.Notification
	if err := s.db.First(&notification, notificationID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "通知不存在")
		return
	}
	if notification.UserID != user.ID {
		fail(c, http.StatusForbidden, 40301, "无权操作该通知")
		return
	}

	now := time.Now()
	if notification.ReadAt == nil {
		if err := s.db.Model(&notification).Update("read_at", now).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "更新通知失败")
			return
		}
		notification.ReadAt = &now
	}
	respondOK(c, notification)
}

func (s *Server) markAllNotificationsRead(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	now := time.Now()
	result := s.db.Model(&model.Notification{}).
		Where("user_id = ? AND read_at IS NULL", user.ID).
		Update("read_at", now)
	if result.Error != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新通知失败")
		return
	}
	respondOK(c, gin.H{"updated": result.RowsAffected})
}
