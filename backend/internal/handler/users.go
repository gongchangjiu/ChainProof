package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/model"
)

func (s *Server) listUsers(c *gin.Context) {
	page, pageSize := pagination(c)
	query := s.readDB.Model(&model.User{})

	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where(
			"wallet_address LIKE ? OR name LIKE ? OR student_no LIKE ? OR email LIKE ?",
			like, like, like, like,
		)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询用户失败")
		return
	}

	var users []model.User
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&users).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询用户失败")
		return
	}

	respondOK(c, gin.H{
		"items":    users,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
	})
}

func (s *Server) getUser(c *gin.Context) {
	userID, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "用户 ID 不正确")
		return
	}

	var user model.User
	if err := s.readDB.First(&user, userID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "用户不存在")
		return
	}

	var submissions int64
	_ = s.readDB.Model(&model.Submission{}).Where("user_id = ?", user.ID).Count(&submissions).Error

	respondOK(c, gin.H{
		"user":        user,
		"submissions": submissions,
	})
}

func (s *Server) upsertStudentProfile(c *gin.Context) {
	var request struct {
		WalletAddress string  `json:"walletAddress" binding:"required"`
		Name          *string `json:"name"`
		StudentNo     *string `json:"studentNo"`
		Note          *string `json:"note"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if !auth.IsAddress(request.WalletAddress) {
		fail(c, http.StatusBadRequest, 40001, "钱包地址格式不正确")
		return
	}

	address := auth.NormalizeAddress(request.WalletAddress)
	var user model.User
	err := s.db.Where("wallet_address = ?", address).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询用户失败")
		return
	}

	actor, _ := currentUser(c)
	if err == nil && user.Role == "admin" && actor.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "只有管理员可以修改管理员资料")
		return
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		user = model.User{
			WalletAddress: address,
			Role:          "student",
			Status:        "active",
		}
	}
	// 只更新请求中出现的字段，避免项目负责人同步姓名/备注时清空研究者自己维护的学号。
	if request.Name != nil {
		user.Name = strings.TrimSpace(*request.Name)
	}
	if request.StudentNo != nil {
		user.StudentNo = strings.TrimSpace(*request.StudentNo)
	}
	if request.Note != nil {
		user.Note = strings.TrimSpace(*request.Note)
	}

	if user.ID == 0 {
		if err := s.db.Create(&user).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "创建研究者资料失败")
			return
		}
	} else if err := s.db.Save(&user).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新研究者资料失败")
		return
	}

	s.audit(c, "user.update_student_profile", "user", uintToString(user.ID), gin.H{
		"wallet": user.WalletAddress,
		"name":   user.Name,
		"note":   user.Note,
	})
	respondOK(c, user)
}

func (s *Server) updateUserRole(c *gin.Context) {
	userID, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "用户 ID 不正确")
		return
	}

	var request struct {
		Role string `json:"role" binding:"required"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if request.Role != "student" && request.Role != "teacher" && request.Role != "admin" {
		fail(c, http.StatusBadRequest, 40001, "角色只能是 student、teacher 或 admin")
		return
	}

	actor, _ := currentUser(c)
	if actor.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "只有管理员可以修改用户角色")
		return
	}

	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "用户不存在")
		return
	}
	if err := s.db.Model(&user).Update("role", request.Role).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新角色失败")
		return
	}
	s.invalidateTeacherRole(user.WalletAddress)

	s.audit(c, "user.update_role", "user", uintToString(userID), gin.H{"role": request.Role})
	respondOK(c, gin.H{"id": userID, "role": request.Role})
}

func (s *Server) updateUserWallet(c *gin.Context) {
	userID, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "用户 ID 不正确")
		return
	}
	actor, _ := currentUser(c)
	if actor.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "只有管理员可以更换绑定钱包")
		return
	}

	var request struct {
		WalletAddress string `json:"walletAddress" binding:"required"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if !auth.IsAddress(request.WalletAddress) {
		fail(c, http.StatusBadRequest, 40001, "钱包地址格式不正确")
		return
	}

	address := auth.NormalizeAddress(request.WalletAddress)
	var count int64
	if err := s.db.Model(&model.User{}).
		Where("wallet_address = ? AND id <> ?", address, userID).
		Count(&count).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "检查地址失败")
		return
	}
	if count > 0 {
		fail(c, http.StatusConflict, 40901, "该钱包地址已绑定其他用户")
		return
	}

	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "用户不存在")
		return
	}
	if err := s.db.Model(&user).Update("wallet_address", address).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新钱包地址失败")
		return
	}
	s.invalidateTeacherRole(user.WalletAddress)
	s.invalidateTeacherRole(address)

	s.audit(c, "user.update_wallet", "user", uintToString(userID), gin.H{"wallet": address})
	respondOK(c, gin.H{"id": userID, "walletAddress": address})
}

func pagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func parseID(value string) (uint, bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

func uintToString(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}
