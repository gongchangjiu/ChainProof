package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/model"
)

type nonceRequest struct {
	Address string `json:"address" binding:"required"`
}

type loginRequest struct {
	Address   string `json:"address" binding:"required"`
	Signature string `json:"signature" binding:"required"`
}

func (s *Server) authNonce(c *gin.Context) {
	var request nonceRequest
	if !bindJSON(c, &request) {
		return
	}
	if !auth.IsAddress(request.Address) {
		fail(c, http.StatusBadRequest, 40001, "钱包地址格式不正确")
		return
	}

	address := auth.NormalizeAddress(request.Address)
	now := time.Now()
	expiresAt := now.Add(5 * time.Minute)

	nonce, err := auth.RandomNonce()
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "生成 nonce 失败")
		return
	}
	message := auth.LoginMessage(address, nonce, now, expiresAt)

	// 清理该地址已过期且未使用的 nonce，避免表膨胀。
	_ = s.db.Where("address = ? AND expires_at < ?", address, now).Delete(&model.AuthNonce{}).Error

	record := model.AuthNonce{
		Address:   address,
		Nonce:     nonce,
		Message:   message,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	if err := s.db.Create(&record).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "保存 nonce 失败")
		return
	}

	respondOK(c, gin.H{
		"nonce":     nonce,
		"message":   message,
		"expiresAt": expiresAt,
	})
}

func (s *Server) authLogin(c *gin.Context) {
	var request loginRequest
	if !bindJSON(c, &request) {
		return
	}
	if !auth.IsAddress(request.Address) {
		fail(c, http.StatusBadRequest, 40001, "钱包地址格式不正确")
		return
	}

	address := auth.NormalizeAddress(request.Address)
	var record model.AuthNonce
	err := s.db.
		Where("address = ? AND used_at IS NULL AND expires_at > ?", address, time.Now()).
		Order("created_at DESC").
		First(&record).Error
	if err != nil {
		fail(c, http.StatusUnauthorized, 40101, "nonce 不存在或已过期，请重新获取")
		return
	}

	if !auth.VerifyPersonalSignature(address, record.Message, request.Signature) {
		fail(c, http.StatusUnauthorized, 40102, "钱包签名无效")
		return
	}

	now := time.Now()
	consume := s.db.Model(&model.AuthNonce{}).
		Where("id = ? AND used_at IS NULL", record.ID).
		Update("used_at", now)
	if consume.Error != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新登录 nonce 失败")
		return
	}
	if consume.RowsAffected != 1 {
		fail(c, http.StatusUnauthorized, 40101, "nonce 已被使用，请重新获取")
		return
	}

	user, err := s.findOrCreateUser(address)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "读取用户失败")
		return
	}
	if user.Status != "" && user.Status != "active" {
		fail(c, http.StatusForbidden, 40301, "账户已被禁用")
		return
	}
	s.reconcileChainTeacherRoleWithContext(c.Request.Context(), user)

	token, err := s.jwt.Issue(*user)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "签发令牌失败")
		return
	}

	c.Set(contextUserKey, *user)
	s.audit(c, "auth.login", "user", uintToString(user.ID), gin.H{"wallet": address})

	respondOK(c, gin.H{
		"token":     token,
		"expiresIn": int(s.jwt.Expiry().Seconds()),
		"user":      user,
	})
}

func (s *Server) findOrCreateUser(address string) (*model.User, error) {
	var user model.User
	err := s.db.Where("wallet_address = ?", address).First(&user).Error
	if err == nil {
		return &user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	role := "student"
	if strings.EqualFold(address, s.cfg.BootstrapTeacher) {
		role = "teacher"
	}

	user = model.User{
		WalletAddress: address,
		Role:          role,
		Status:        "active",
	}
	if err := s.db.Create(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *Server) authRefresh(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	token, err := s.jwt.Issue(user)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "刷新令牌失败")
		return
	}

	respondOK(c, gin.H{
		"token":     token,
		"expiresIn": int(s.jwt.Expiry().Seconds()),
		"user":      user,
	})
}

func (s *Server) authMe(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}
	respondOK(c, user)
}

const (
	teacherRoleSuccessTTL = time.Minute
	teacherRoleFailTTL    = 5 * time.Second
)

// reconcileChainTeacherRole 以链上 TEACHER_ROLE 为最终依据，修正后端角色。
// 这样通过 Remix/Hardhat 在链上授权的项目负责人也能使用相应接口，而链上被撤销权限的项目负责人会被降级。
func (s *Server) reconcileChainTeacherRole(user *model.User) {
	s.reconcileChainTeacherRoleWithContext(context.Background(), user)
}

func (s *Server) reconcileChainTeacherRoleWithContext(parent context.Context, user *model.User) {
	if s.chain == nil || user == nil || user.Role == "admin" {
		return
	}

	isTeacher, cached, failed := s.cachedTeacherRole(user.WalletAddress)
	if cached {
		if failed {
			return
		}
	} else {
		if parent == nil {
			parent = context.Background()
		}
		key := strings.ToLower(user.WalletAddress)
		gen := s.roleGen.Load()
		sfKey := fmt.Sprintf("%d:%s", gen, key)
		ch := s.roleGroup.DoChan(sfKey, func() (interface{}, error) {
			rpcCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
			defer cancel()
			onChain, err := s.chain.HasRole(rpcCtx, chain.TeacherRoleHash(), user.WalletAddress)
			if err != nil {
				log.Printf("reconcile teacher role failed for %s: %v", user.WalletAddress, err)
				// 短暂退避缓存失败结果，避免主链节点宕机时拖死所有受保护接口（包括 /handover/*）。
				s.storeTeacherRoleFailure(user.WalletAddress, gen)
				return false, err
			}
			s.storeTeacherRole(user.WalletAddress, onChain, gen)
			return onChain, nil
		})
		select {
		case <-parent.Done():
			return
		case res := <-ch:
			if res.Err != nil || s.roleGen.Load() != gen {
				return
			}
			isTeacher = res.Val.(bool)
		}
	}

	desired := "student"
	if isTeacher {
		desired = "teacher"
	}
	if user.Role == desired {
		return
	}
	if err := s.db.Model(user).Update("role", desired).Error; err != nil {
		log.Printf("update teacher role failed for %s: %v", user.WalletAddress, err)
		return
	}
	user.Role = desired
	log.Printf("reconciled user %s role to %s from chain", user.WalletAddress, desired)
}

func (s *Server) cachedTeacherRole(address string) (teacher bool, ok bool, failed bool) {
	key := strings.ToLower(address)
	s.roleCacheMu.Lock()
	defer s.roleCacheMu.Unlock()
	entry, exists := s.roleCache[key]
	if !exists || time.Now().After(entry.expires) {
		delete(s.roleCache, key)
		return false, false, false
	}
	return entry.teacher, true, entry.failed
}

func (s *Server) storeTeacherRole(address string, teacher bool, expectedGen uint64) {
	s.storeTeacherRoleEntry(address, roleCacheEntry{
		teacher: teacher,
		expires: time.Now().Add(teacherRoleSuccessTTL),
	}, expectedGen)
}

func (s *Server) storeTeacherRoleFailure(address string, expectedGen uint64) {
	s.storeTeacherRoleEntry(address, roleCacheEntry{
		failed:  true,
		expires: time.Now().Add(teacherRoleFailTTL),
	}, expectedGen)
}

func (s *Server) storeTeacherRoleEntry(address string, entry roleCacheEntry, expectedGen uint64) {
	key := strings.ToLower(address)
	s.roleCacheMu.Lock()
	defer s.roleCacheMu.Unlock()
	if s.roleGen.Load() != expectedGen {
		return
	}
	if len(s.roleCache) >= 4096 {
		now := time.Now()
		for itemKey, item := range s.roleCache {
			if now.After(item.expires) {
				delete(s.roleCache, itemKey)
			}
		}
		// 全部未过期时清空缓存，宁可多一次链上调用，也不让 map 无界增长。
		if len(s.roleCache) >= 4096 {
			s.roleCache = make(map[string]roleCacheEntry)
		}
	}
	s.roleCache[key] = entry
}

func (s *Server) invalidateTeacherRole(address string) {
	if strings.TrimSpace(address) == "" {
		return
	}
	s.roleCacheMu.Lock()
	defer s.roleCacheMu.Unlock()
	s.roleGen.Add(1)
	delete(s.roleCache, strings.ToLower(address))
}

func (s *Server) updateMe(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}

	var request struct {
		StudentNo  *string `json:"studentNo"`
		Name       *string `json:"name"`
		Email      *string `json:"email"`
		Department *string `json:"department"`
	}
	if !bindJSON(c, &request) {
		return
	}

	if user.Role == "student" && (request.Name != nil || request.StudentNo != nil) {
		fail(c, http.StatusForbidden, 40301, "研究者姓名和成员编号由项目负责人维护，不能自行修改")
		return
	}

	updates := map[string]interface{}{}
	if request.StudentNo != nil {
		updates["student_no"] = strings.TrimSpace(*request.StudentNo)
	}
	if request.Name != nil {
		updates["name"] = strings.TrimSpace(*request.Name)
	}
	if request.Email != nil {
		updates["email"] = strings.TrimSpace(*request.Email)
	}
	if request.Department != nil {
		updates["department"] = strings.TrimSpace(*request.Department)
	}
	if len(updates) == 0 {
		respondOK(c, user)
		return
	}
	if err := s.db.Model(&model.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新资料失败")
		return
	}

	s.db.First(&user, user.ID)
	s.audit(c, "user.update_profile", "user", uintToString(user.ID), nil)
	respondOK(c, user)
}
