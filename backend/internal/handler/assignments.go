package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/model"
)

type createAssignmentRequest struct {
	CourseID          uint       `json:"courseId"`
	ChainAssignmentID uint64     `json:"chainAssignmentId" binding:"required"`
	Title             string     `json:"title" binding:"required"`
	Description       string     `json:"description"`
	Deadline          *time.Time `json:"deadline"`
	MetadataURI       string     `json:"metadataUri"`
}

func (s *Server) listAssignments(c *gin.Context) {
	query := s.readDB.Model(&model.Assignment{})

	if courseID := strings.TrimSpace(c.Query("courseId")); courseID != "" {
		query = query.Where("course_id = ?", courseID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}

	var assignments []model.Assignment
	if err := query.Order("id DESC").Find(&assignments).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询成果任务失败")
		return
	}

	respondOK(c, assignments)
}

func (s *Server) createAssignment(c *gin.Context) {
	var request createAssignmentRequest
	if !bindJSON(c, &request) {
		return
	}
	if request.ChainAssignmentID == 0 {
		fail(c, http.StatusBadRequest, 40001, "chainAssignmentId 必须大于 0")
		return
	}
	if strings.TrimSpace(request.Title) == "" {
		fail(c, http.StatusBadRequest, 40001, "成果任务名称不能为空")
		return
	}
	if request.Deadline != nil && request.Deadline.Before(time.Now()) {
		fail(c, http.StatusBadRequest, 40001, "截止时间必须晚于当前时间")
		return
	}

	var count int64
	if err := s.db.Model(&model.Assignment{}).
		Where("chain_assignment_id = ?", request.ChainAssignmentID).
		Count(&count).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "检查成果任务失败")
		return
	}
	if count > 0 {
		fail(c, http.StatusConflict, 40901, "该链上成果任务已存在")
		return
	}
	if request.CourseID != 0 {
		var course model.Course
		if err := s.db.First(&course, request.CourseID).Error; err != nil {
			fail(c, http.StatusBadRequest, 40001, "研究项目不存在")
			return
		}
		if !s.canManageCourse(c, course) {
			fail(c, http.StatusForbidden, 40301, "只能把成果任务关联到自己创建的研究项目")
			return
		}
	}
	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		if byID, ok := s.chain.(chain.AssignmentByIDReader); ok {
			onChain, err := byID.AssignmentByID(ctx, request.ChainAssignmentID)
			if err != nil {
				fail(c, http.StatusBadGateway, 50201, "无法读取链上成果任务: "+err.Error())
				return
			}
			if onChain == nil {
				fail(c, http.StatusBadRequest, 40001, "链上不存在该成果任务编号")
				return
			}
		} else {
			chainAssignments, err := s.chain.Assignments(ctx)
			if err != nil {
				fail(c, http.StatusBadGateway, 50201, "无法读取链上成果任务: "+err.Error())
				return
			}
			found := false
			for _, item := range chainAssignments {
				if item.ID == request.ChainAssignmentID {
					found = true
					break
				}
			}
			if !found {
				fail(c, http.StatusBadRequest, 40001, "链上不存在该成果任务编号")
				return
			}
		}
	}

	assignment := model.Assignment{
		CourseID:          request.CourseID,
		ChainAssignmentID: request.ChainAssignmentID,
		Title:             strings.TrimSpace(request.Title),
		Description:       request.Description,
		Deadline:          request.Deadline,
		Status:            "active",
		MetadataURI:       request.MetadataURI,
	}
	if err := s.db.Create(&assignment).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "创建成果任务失败")
		return
	}

	s.audit(c, "assignment.create", "assignment", uintToString(assignment.ID), gin.H{
		"chainAssignmentId": assignment.ChainAssignmentID,
	})
	respondCreated(c, assignment)
}

func (s *Server) getAssignment(c *gin.Context) {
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

	var counts struct {
		Total     int64
		Late      int64
		Duplicate int64
	}
	s.readDB.Model(&model.Submission{}).
		Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN late = 1 THEN 1 ELSE 0 END), 0) AS late, COALESCE(SUM(CASE WHEN duplicate = 1 THEN 1 ELSE 0 END), 0) AS duplicate").
		Where("assignment_id = ?", id).
		Scan(&counts)

	respondOK(c, gin.H{
		"assignment": assignment,
		"stats": gin.H{
			"submissions": counts.Total,
			"late":        counts.Late,
			"duplicate":   counts.Duplicate,
		},
	})
}

func (s *Server) updateAssignment(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "成果任务 ID 不正确")
		return
	}

	var request struct {
		Title       *string    `json:"title"`
		Description *string    `json:"description"`
		Deadline    *time.Time `json:"deadline"`
		Status      *string    `json:"status"`
		MetadataURI *string    `json:"metadataUri"`
		CourseID    *uint      `json:"courseId"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if request.Status != nil && *request.Status != "" && *request.Status != "active" && *request.Status != "closed" {
		fail(c, http.StatusBadRequest, 40001, "状态只能是 active 或 closed")
		return
	}

	var assignment model.Assignment
	if err := s.db.First(&assignment, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "成果任务不存在")
		return
	}
	if !s.canManageAssignment(c, assignment) {
		fail(c, http.StatusForbidden, 40301, "只能修改自己创建的成果任务")
		return
	}
	if request.Deadline != nil && request.Deadline.Before(time.Now()) {
		fail(c, http.StatusBadRequest, 40001, "截止时间必须晚于当前时间")
		return
	}

	updates := map[string]interface{}{}
	if request.Title != nil && strings.TrimSpace(*request.Title) != "" {
		updates["title"] = strings.TrimSpace(*request.Title)
	}
	if request.Description != nil {
		updates["description"] = strings.TrimSpace(*request.Description)
	}
	if request.Deadline != nil {
		updates["deadline"] = request.Deadline
	}
	if request.Status != nil && *request.Status != "" {
		updates["status"] = *request.Status
	}
	if request.MetadataURI != nil {
		updates["metadata_uri"] = strings.TrimSpace(*request.MetadataURI)
	}
	if request.CourseID != nil {
		if *request.CourseID != 0 {
			var course model.Course
			if err := s.db.First(&course, *request.CourseID).Error; err != nil {
				fail(c, http.StatusBadRequest, 40001, "研究项目不存在")
				return
			}
		}
		updates["course_id"] = *request.CourseID
	}

	if len(updates) > 0 {
		if err := s.db.Model(&assignment).Updates(updates).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "更新成果任务失败")
			return
		}
	}

	s.db.First(&assignment, id)
	s.audit(c, "assignment.update", "assignment", uintToString(id), updates)
	respondOK(c, assignment)
}

// canManageAssignment 管理员可管理全部成果任务；项目负责人优先按链上 Creator 判断，
// 没有 Creator 的旧数据再按关联研究项目归属判断。
func (s *Server) canManageAssignment(c *gin.Context, assignment model.Assignment) bool {
	user, _ := currentUser(c)
	if user.Role == "admin" {
		return true
	}
	if assignment.Creator != "" {
		return strings.EqualFold(assignment.Creator, user.WalletAddress)
	}
	if assignment.CourseID != 0 {
		var course model.Course
		if err := s.db.First(&course, assignment.CourseID).Error; err == nil {
			return s.canManageCourse(c, course)
		}
	}
	return true
}

func (s *Server) listAssignmentSubmissions(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "成果任务 ID 不正确")
		return
	}

	user, _ := currentUser(c)
	query := s.readDB.Model(&model.Submission{}).Where("assignment_id = ?", id)
	if user.Role == "student" {
		query = query.Where("user_id = ?", user.ID)
	}

	var submissions []model.Submission
	if err := query.Order("chain_submission_id DESC").Find(&submissions).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}

	respondOK(c, submissions)
}
