package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"backend-go/internal/config"
	"backend-go/internal/exception"
	"backend-go/internal/models"
	"backend-go/internal/security"
)

const (
	AccessTokenExpireMinutes = 1440
	RefreshTokenExpireDays   = 7
)

// Service 认证服务。
type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

// NewService 创建认证服务。
func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

// errRefreshConflict 刷新 Token 并发冲突哨兵错误。
var errRefreshConflict = errors.New("refresh token concurrent conflict")

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func utcNowNaive() time.Time {
	return time.Now().UTC()
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func ptrToString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// LogAuthEvent 记录认证事件（导出包装）。
func LogAuthEvent(action string, userID *uint, username, status string, errorCode *int, ip, userAgent, detail string) {
	evt := log.Info()
	if status == "fail" {
		evt = log.Warn()
	}
	evt.
		Str("event", "AUTH_EVENT").
		Str("action", action).
		Interface("user_id", userID).
		Str("username", username).
		Str("status", status).
		Interface("error_code", errorCode).
		Str("ip", ip).
		Str("user_agent", truncate(userAgent, 120)).
		Str("detail", detail).
		Msg("auth_event")

	persistAuthEvent(action, userID, username, status, errorCode, ip, userAgent, detail)
}

// authEventSink 由 auth 包在启动时注册，用于把认证事件写入审计表。
//
// 使用函数变量而不是直接 import：audit_log 中间件也要依赖 auth 包的
// security/middleware，直接互相 import 会形成循环依赖。
var authEventSink func(entry *models.AuditLogOperation)

// SetAuthEventSink 注册认证事件入库回调（由 cmd/server 或 audit_log 注入）。
func SetAuthEventSink(fn func(*models.AuditLogOperation)) {
	authEventSink = fn
}

// auditActionMap 认证事件 → 审计动作词。
//
// 统一动作词，避免出现 login/logged_in/sign_in 等近义词，
// 让审计页的动作筛选可以按业务语义聚合。
var auditActionMap = map[string]string{
	"login":           "login",
	"logout":          "logout",
	"refresh":         "refresh",
	"change_password": "update",
}

// auditResourceMap 认证事件 → 被操作资源名。
var auditResourceMap = map[string]string{
	"login":           "login",
	"logout":          "logout",
	"refresh":         "token",
	"change_password": "password",
}

// persistAuthEvent 将认证事件写入审计表。
//
// 登录成功与失败都必须留痕：失败事件是暴力破解的主要线索。
func persistAuthEvent(action string, userID *uint, username, status string, errorCode *int, ip, userAgent, detail string) {
	sink := authEventSink
	if sink == nil || username == "" {
		return
	}

	auditAction, ok := auditActionMap[action]
	if !ok {
		return
	}
	resource, ok := auditResourceMap[action]
	if !ok {
		resource = action
	}

	entry := &models.AuditLogOperation{
		UserID:    userID,
		Username:  &username,
		ModuleID:  "auth",
		Action:    auditAction,
		Resource:  &resource,
		Detail:    strPtrOrNil(detail),
		IP:        strPtrOrNil(ip),
		UserAgent: strPtrOrNil(truncate(userAgent, 255)),
		Status:    status,
		ErrorCode: errorCode,
	}
	sink(entry)
}

// logAuthEvent 保留小写函数名作为别名，兼容 auth 包内部现有调用。
func logAuthEvent(action string, userID *uint, username, status string, errorCode *int, ip, userAgent, detail string) {
	LogAuthEvent(action, userID, username, status, errorCode, ip, userAgent, detail)
}

// loadUserWithRBAC 加载用户及其角色（不预加载 Permissions）。
//
// 权限不再来自 auth_role_permission（旧表），而是由 LoadUserPermissions
// （auth_role_menu + platform_menu，带 status=0 过滤）单独计算。
// 本函数只负责拿 user + role code，供 serializeUser 组装角色列表。
func (s *Service) loadUserWithRBAC(userID uint) (*models.User, error) {
	var user models.User
	err := s.db.
		Preload("Roles").
		First(&user, userID).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// loadUserByUsername 按用户名查询用户（仅基本信息）。
//
// 登录校验只需要 user.PasswordHash 与 user.Status，
// 不需要 Preload 角色/权限，避免登录链路触达旧表。
func (s *Service) loadUserByUsername(username string) (*models.User, error) {
	var user models.User
	err := s.db.
		Where("username = ?", username).
		First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// serializeUser 将 models.User 序列化为 UserInfo。
//
// ★ 关键变更：权限来自 s.LoadUserPermissions（新方案），
// 不再从 user.Roles[].Permissions（旧表）读取。
//
// 由包级函数改为 Service 方法：任何遗漏更新签名的调用方都会编译失败，
// 从机制上防止旧表路径残留。
func (s *Service) serializeUser(user *models.User) (*UserInfo, error) {
	perms, err := s.LoadUserPermissions(user.ID)
	if err != nil {
		return nil, err
	}

	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		roles = append(roles, role.Code)
	}
	sort.Strings(roles)
	sort.Strings(perms)

	return &UserInfo{
		ID:           user.ID,
		Username:     user.Username,
		Nickname:     user.Nickname,
		Email:        user.Email,
		Avatar:       user.Avatar,
		Status:       user.Status,
		IsSuperAdmin: user.IsSuperAdmin,
		Roles:        roles,
		Permissions:  perms,
	}, nil
}

// AuthenticateUser 校验用户名密码，更新最后登录信息，返回用户信息。
//
// 权限来源：GetUserInfo → serializeUser → LoadUserPermissions（新方案）。
// 全程不再 Preload("Roles.Permissions")，避免旧表 auth_role_permission
// 干扰登录下发的权限码。
func (s *Service) AuthenticateUser(username, password, ip, userAgent string) (*UserInfo, error) {
	user, err := s.loadUserByUsername(username)
	if err != nil || !security.VerifyPassword(password, user.PasswordHash) {
		logAuthEvent("login", nil, username, "fail",
			intPtr(exception.CodeAuthUnauthorized), ip, userAgent, "用户名或密码错误")
		return nil, exception.New(exception.CodeAuthUnauthorized, "用户名或密码错误", 401, nil)
	}
	if user.Status != 1 {
		logAuthEvent("login", &user.ID, user.Username, "fail",
			intPtr(exception.CodeAuthForbidden), ip, userAgent, "用户已被禁用")
		return nil, exception.New(exception.CodeAuthForbidden, "用户已被禁用", 403, nil)
	}

	now := utcNowNaive()
	updates := map[string]interface{}{
		"last_login_at": now,
		"last_login_ip": strPtrOrNil(ip),
	}
	if err := s.db.Model(&models.User{}).Where("id = ?", user.ID).
		Updates(updates).Error; err != nil {
		return nil, exception.New(exception.CodeInternalError, "更新登录信息失败", 500, nil)
	}

	// ★ 核心：走新权限方案
	userInfo, err := s.GetUserInfo(user.ID)
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "加载用户信息失败", 500, nil)
	}

	logAuthEvent("login", &user.ID, user.Username, "success", nil,
		ip, userAgent, "登录成功")
	return userInfo, nil
}

// CreateTokensForUser 为用户签发 access_token 与 refresh_token，并持久化 Refresh Token。
func (s *Service) CreateTokensForUser(userInfo *UserInfo, ip, userAgent string) (*TokenResp, error) {
	accessToken, err := security.GenerateToken(
		s.cfg.SecretKey,
		fmt.Sprintf("%d", userInfo.ID),
		security.JWTClaims{
			Username:    userInfo.Username,
			Roles:       userInfo.Roles,
			Permissions: userInfo.Permissions,
			Type:        "access",
		},
		time.Now().Add(time.Duration(AccessTokenExpireMinutes)*time.Minute),
	)
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "签发 Access Token 失败", 500, nil)
	}
	refreshToken, err := security.GenerateToken(
		s.cfg.SecretKey,
		fmt.Sprintf("%d", userInfo.ID),
		security.JWTClaims{
			Type: "refresh",
		},
		time.Now().Add(time.Duration(RefreshTokenExpireDays)*24*time.Hour),
	)
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "签发 Refresh Token 失败", 500, nil)
	}
	record := models.RefreshToken{
		UserID:    userInfo.ID,
		TokenHash: hashToken(refreshToken),
		ExpiresAt: time.Now().Add(time.Duration(RefreshTokenExpireDays) * 24 * time.Hour),
		IP:        strPtrOrNil(ip),
		UserAgent: strPtrOrNil(truncate(userAgent, 255)),
	}
	if err := s.db.Create(&record).Error; err != nil {
		return nil, exception.New(exception.CodeInternalError, "持久化 Refresh Token 失败", 500, nil)
	}
	return &TokenResp{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "bearer",
		ExpiresIn:    AccessTokenExpireMinutes,
		User:         userInfo,
	}, nil
}

// RefreshAccessToken 使用 refresh_token 换取新的 access_token。
//
// 中部加载用户信息已改为 GetUserInfo（新权限方案），
// 不再 loadUserWithRBAC + serializeUser（旧表路径）。
func (s *Service) RefreshAccessToken(refreshToken string) (*RefreshResp, error) {
	claims, err := security.ParseToken(s.cfg.SecretKey, refreshToken)
	if err != nil {
		logAuthEvent("refresh", nil, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), "", "", "Token 无法解析")
		return nil, exception.New(exception.CodeAuthUnauthorized, "Token无效或已过期", 401, nil)
	}
	if claims.Type != "refresh" {
		logAuthEvent("refresh", nil, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), "", "", "Token 类型错误")
		return nil, exception.New(exception.CodeAuthUnauthorized, "无效的refresh token", 401, nil)
	}
	var uid uint
	if _, err := fmt.Sscanf(claims.Subject, "%d", &uid); err != nil {
		return nil, exception.New(exception.CodeAuthUnauthorized, "无效的refresh token", 401, nil)
	}
	tokenHash := hashToken(refreshToken)
	var record models.RefreshToken
	if err := s.db.Where("token_hash = ?", tokenHash).First(&record).Error; err != nil {
		logAuthEvent("refresh", nil, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), "", "", "Refresh Token 已失效")
		return nil, exception.New(exception.CodeAuthUnauthorized, "Refresh token 已失效", 401, nil)
	}
	if record.Revoked == 1 {
		logAuthEvent("refresh", nil, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), ptrToString(record.IP), ptrToString(record.UserAgent), "Refresh Token 已撤销")
		return nil, exception.New(exception.CodeAuthUnauthorized, "Refresh token 已失效", 401, nil)
	}
	if record.UserID != uid {
		logAuthEvent("refresh", &record.UserID, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), ptrToString(record.IP), ptrToString(record.UserAgent), "Refresh Token 与用户不匹配")
		return nil, exception.New(exception.CodeAuthUnauthorized, "无效的refresh token", 401, nil)
	}
	if record.ExpiresAt.Before(utcNowNaive()) {
		logAuthEvent("refresh", &record.UserID, "", "fail",
			intPtr(exception.CodeAuthUnauthorized), ptrToString(record.IP), ptrToString(record.UserAgent), "Refresh Token 已过期")
		return nil, exception.New(exception.CodeAuthUnauthorized, "Refresh token 已过期", 401, nil)
	}

	// ★ 核心：走新权限方案
	userInfo, err := s.GetUserInfo(uid)
	if err != nil {
		return nil, exception.New(exception.CodeAuthUserNotFound, "用户不存在", 404, nil)
	}
	if userInfo.Status != 1 {
		return nil, exception.New(exception.CodeAuthForbidden, "用户已被禁用", 403, nil)
	}

	accessToken, err := security.GenerateToken(
		s.cfg.SecretKey,
		fmt.Sprintf("%d", userInfo.ID),
		security.JWTClaims{
			Username:    userInfo.Username,
			Roles:       userInfo.Roles,
			Permissions: userInfo.Permissions,
			Type:        "access",
		},
		time.Now().Add(time.Duration(AccessTokenExpireMinutes)*time.Minute),
	)
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "签发 Access Token 失败", 500, nil)
	}
	newRefreshToken, err := security.GenerateToken(
		s.cfg.SecretKey,
		fmt.Sprintf("%d", userInfo.ID),
		security.JWTClaims{
			Type: "refresh",
		},
		time.Now().Add(time.Duration(RefreshTokenExpireDays)*24*time.Hour),
	)
	if err != nil {
		return nil, exception.New(exception.CodeInternalError, "签发 Refresh Token 失败", 500, nil)
	}
	txErr := s.db.Transaction(func(tx *gorm.DB) error {
		now := utcNowNaive()
		result := tx.Model(&models.RefreshToken{}).
			Where("token_hash = ? AND revoked = 0", tokenHash).
			Updates(map[string]interface{}{
				"revoked":    1,
				"revoked_at": now,
			})
		if result.Error != nil {
			return exception.New(exception.CodeInternalError, "撤销 Refresh Token 失败", 500, nil)
		}
		if result.RowsAffected == 0 {
			return errRefreshConflict
		}
		newRecord := models.RefreshToken{
			UserID:    userInfo.ID,
			TokenHash: hashToken(newRefreshToken),
			ExpiresAt: now.Add(time.Duration(RefreshTokenExpireDays) * 24 * time.Hour),
			IP:        record.IP,
			UserAgent: record.UserAgent,
		}
		if err := tx.Create(&newRecord).Error; err != nil {
			return exception.New(exception.CodeInternalError, "持久化 Refresh Token 失败", 500, nil)
		}
		return nil
	})
	if txErr != nil {
		if errors.Is(txErr, errRefreshConflict) {
			logAuthEvent("refresh", &uid, userInfo.Username, "fail",
				intPtr(exception.CodeAuthUnauthorized), ptrToString(record.IP), ptrToString(record.UserAgent),
				"Refresh Token 已被并发撤销")
			return nil, exception.New(exception.CodeAuthUnauthorized, "Refresh token 已失效", 401, nil)
		}
		return nil, txErr
	}
	logAuthEvent("refresh", &userInfo.ID, userInfo.Username, "success", nil,
		ptrToString(record.IP), ptrToString(record.UserAgent), "")
	return &RefreshResp{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    AccessTokenExpireMinutes,
	}, nil
}

// RevokeRefreshToken 撤销指定的 Refresh Token（幂等）。
func (s *Service) RevokeRefreshToken(refreshToken string) error {
	tokenHash := hashToken(refreshToken)
	now := utcNowNaive()
	return s.db.Model(&models.RefreshToken{}).
		Where("token_hash = ? AND revoked = 0", tokenHash).
		Updates(map[string]interface{}{
			"revoked":    1,
			"revoked_at": now,
		}).Error
}

// revokeAllUserTokensTx 在同一事务内撤销某用户的全部 Refresh Token。
func revokeAllUserTokensTx(tx *gorm.DB, userID uint) error {
	now := utcNowNaive()
	return tx.Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked = 0", userID).
		Updates(map[string]interface{}{
			"revoked":    1,
			"revoked_at": now,
		}).Error
}

// RevokeAllUserTokens 撤销某用户的全部 Refresh Token，返回撤销数量。
func (s *Service) RevokeAllUserTokens(userID uint) (int64, error) {
	now := utcNowNaive()
	result := s.db.Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked = 0", userID).
		Updates(map[string]interface{}{
			"revoked":    1,
			"revoked_at": now,
		})
	return result.RowsAffected, result.Error
}

// GetUserInfo 获取用户完整信息（走新权限方案）。
//
// 用户 + 角色：loadUserWithRBAC（Preload("Roles")，不含 Permissions）；
// 权限码：serializeUser → LoadUserPermissions（auth_role_menu + platform_menu，
// 带 status=0 过滤）。
func (s *Service) GetUserInfo(userID uint) (*UserInfo, error) {
	user, err := s.loadUserWithRBAC(userID)
	if err != nil {
		return nil, exception.New(exception.CodeAuthUserNotFound, "用户不存在", 404, nil)
	}
	return s.serializeUser(user)
}

// ChangePassword 修改当前用户密码。成功后批量撤销该用户全部 Refresh Token。
func (s *Service) ChangePassword(
	userID uint,
	oldPassword, newPassword, confirmPassword string,
	ip, userAgent string,
) error {
	if newPassword != confirmPassword {
		logAuthEvent("change_password", &userID, "", "fail",
			intPtr(exception.CodeAuthPasswordDiff), ip, userAgent, "两次密码不一致")
		return exception.New(exception.CodeAuthPasswordDiff, "两次密码不一致", 400, nil)
	}
	if len(newPassword) < 6 || len(newPassword) > 20 {
		logAuthEvent("change_password", &userID, "", "fail",
			intPtr(exception.CodeAuthPasswordFormat), ip, userAgent, "新密码长度不符合要求")
		return exception.New(exception.CodeAuthPasswordFormat, "密码格式无效", 400, nil)
	}
	var user models.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return exception.New(exception.CodeAuthUserNotFound, "用户不存在", 404, nil)
	}
	if !security.VerifyPassword(oldPassword, user.PasswordHash) {
		logAuthEvent("change_password", &userID, user.Username, "fail",
			intPtr(exception.CodeAuthOldPasswordErr), ip, userAgent, "原密码错误")
		return exception.New(exception.CodeAuthOldPasswordErr, "原密码错误", 400, nil)
	}
	hashed, err := security.HashPassword(newPassword)
	if err != nil {
		return exception.New(exception.CodeInternalError, "密码哈希失败", 500, nil)
	}
	txErr := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.User{}).Where("id = ?", userID).
			Update("password_hash", hashed).Error; err != nil {
			return exception.New(exception.CodeInternalError, "更新密码失败", 500, nil)
		}
		return revokeAllUserTokensTx(tx, userID)
	})
	if txErr != nil {
		return txErr
	}
	logAuthEvent("change_password", &userID, user.Username, "success", nil,
		ip, userAgent, "")
	return nil
}

// IsNotFound 判断错误是否为 gorm.ErrRecordNotFound。
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
