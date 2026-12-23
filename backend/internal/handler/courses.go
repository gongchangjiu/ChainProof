package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/model"
)

type createCourseRequest struct {
	Code string `json:"code" binding:"required"`
	Name string `json:"name" binding:"required"`
	Term string `json:"term"`
}

func (s *Server) listCourses(c *gin.Context) {
	var courses []model.Course
	if err := s.readDB.Order("id DESC").Find(&courses).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询研究项目失败")
		return
	}
	respondOK(c, courses)
}

func (s *Server) getCourse(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "研究项目 ID 不正确")
		return
	}

	var course model.Course
	if err := s.readDB.First(&course, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "研究项目不存在")
		return
	}
	respondOK(c, course)
}

func (s *Server) createCourse(c *gin.Context) {
	var request createCourseRequest
	if !bindJSON(c, &request) {
		return
	}

	code := strings.TrimSpace(request.Code)
	name := strings.TrimSpace(request.Name)
	if code == "" || name == "" {
		fail(c, http.StatusBadRequest, 40001, "研究项目代码和名称不能为空")
		return
	}

	var count int64
	if err := s.db.Model(&model.Course{}).Where("code = ?", code).Count(&count).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "检查研究项目失败")
		return
	}
	if count > 0 {
		fail(c, http.StatusConflict, 40901, "研究项目代码已存在")
		return
	}

	user, _ := currentUser(c)
	course := model.Course{
		Code:      code,
		Name:      name,
		Term:      strings.TrimSpace(request.Term),
		TeacherID: user.ID,
	}
	if err := s.db.Create(&course).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "创建研究项目失败")
		return
	}

	s.audit(c, "course.create", "course", uintToString(course.ID), gin.H{"code": course.Code})
	respondCreated(c, course)
}

func (s *Server) updateCourse(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "研究项目 ID 不正确")
		return
	}

	var request struct {
		Code string `json:"code"`
		Name string `json:"name"`
		Term string `json:"term"`
	}
	if !bindJSON(c, &request) {
		return
	}

	var course model.Course
	if err := s.db.First(&course, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "研究项目不存在")
		return
	}
	if !s.canManageCourse(c, course) {
		fail(c, http.StatusForbidden, 40301, "只能修改自己创建的研究项目")
		return
	}

	updates := map[string]interface{}{}
	if code := strings.TrimSpace(request.Code); code != "" && code != course.Code {
		var count int64
		if err := s.db.Model(&model.Course{}).Where("code = ? AND id <> ?", code, course.ID).Count(&count).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "检查研究项目失败")
			return
		}
		if count > 0 {
			fail(c, http.StatusConflict, 40901, "研究项目代码已存在")
			return
		}
		updates["code"] = code
	}
	if name := strings.TrimSpace(request.Name); name != "" {
		updates["name"] = name
	}
	if term := strings.TrimSpace(request.Term); term != "" {
		updates["term"] = term
	}
	if len(updates) == 0 {
		fail(c, http.StatusBadRequest, 40001, "没有可更新的字段")
		return
	}

	if err := s.db.Model(&course).Updates(updates).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新研究项目失败")
		return
	}
	s.db.First(&course, id)

	s.audit(c, "course.update", "course", uintToString(course.ID), updates)
	respondOK(c, course)
}

func (s *Server) deleteCourse(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "研究项目 ID 不正确")
		return
	}

	var course model.Course
	if err := s.db.First(&course, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "研究项目不存在")
		return
	}
	if !s.canManageCourse(c, course) {
		fail(c, http.StatusForbidden, 40301, "只能删除自己创建的研究项目")
		return
	}

	var assignmentCount int64
	if err := s.db.Model(&model.Assignment{}).
		Where("course_id = ? OR course = ?", course.ID, course.Name).
		Count(&assignmentCount).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "检查研究项目下成果任务失败")
		return
	}
	if assignmentCount > 0 {
		fail(c, http.StatusConflict, 40901, "研究项目下还有成果任务，不能删除")
		return
	}

	if err := s.db.Delete(&model.Course{}, course.ID).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "删除研究项目失败")
		return
	}

	s.audit(c, "course.delete", "course", uintToString(course.ID), gin.H{"code": course.Code})
	respondOK(c, gin.H{"id": course.ID, "deleted": true})
}

// canManageCourse 管理员可管理全部研究项目；项目负责人只能管理自己创建的研究项目。
// TeacherID 为 0 的旧数据允许项目负责人维护，避免升级后无法编辑。
func (s *Server) canManageCourse(c *gin.Context, course model.Course) bool {
	user, _ := currentUser(c)
	if user.Role == "admin" {
		return true
	}
	return course.TeacherID == 0 || course.TeacherID == user.ID
}
