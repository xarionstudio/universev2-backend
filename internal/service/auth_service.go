package service

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"universev/internal/config"
	"universev/internal/dto"
	"universev/internal/model"
	internalpkg "universev/internal/pkg"
	"universev/internal/repository"
)

// RegisterEmailDomain locks self-registration to the company email domain.
// Keep in sync with EMAIL_DOMAIN on the frontend register page; existing
// accounts on other domains are unaffected (login does not check this).
const RegisterEmailDomain = "@universe.com"

// AuthService handles authentication business logic
type AuthService struct {
	cfg         *config.Config
	userRepo    *repository.UserRepo
	roleRepo    *repository.RoleRepo
	settingsSvc *SettingsService
}

// NewAuthService creates a new AuthService. settingsRepo supplies the
// superadmin-configured default role for new registrations (may be nil in
// legacy call sites — Register then falls back to Viewer).
func NewAuthService(cfg *config.Config, userRepo *repository.UserRepo, roleRepo *repository.RoleRepo, settingsRepo *repository.SettingsRepo) *AuthService {
	var settingsSvc *SettingsService
	if settingsRepo != nil {
		settingsSvc = NewSettingsService(settingsRepo)
	}
	return &AuthService{
		cfg:         cfg,
		userRepo:    userRepo,
		roleRepo:    roleRepo,
		settingsSvc: settingsSvc,
	}
}

// LoginResult contains the login response data
type LoginResult struct {
	Token string            `json:"token"`
	User  *model.User       `json:"user"`
	Perms map[string]string `json:"perms"`
}

// Login authenticates a user and returns JWT token
func (s *AuthService) Login(req dto.LoginRequest) (*LoginResult, error) {
	if s.userRepo == nil {
		return nil, fmt.Errorf("user repository unavailable")
	}

	if internalpkg.IsTrimmedEmpty(req.Email) || req.Password == "" {
		return nil, fmt.Errorf("email and password are required")
	}
	if !internalpkg.IsValidEmail(req.Email) {
		return nil, fmt.Errorf("invalid email format")
	}

	user, err := s.userRepo.GetByEmail(req.Email)
	if err != nil || user == nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	if !user.IsActive {
		return nil, fmt.Errorf("account is inactive")
	}

	// Verify hash with FE format or fallback to legacy format
	computedHash := internalpkg.HashPasswordFE(req.Password, user.PasswordSalt)
	legacyHash := internalpkg.HashPasswordLegacy(req.Password, user.PasswordSalt)

	if computedHash != user.PasswordHash && legacyHash != user.PasswordHash {
		return nil, fmt.Errorf("invalid credentials")
	}

	userIDStr := fmt.Sprintf("%d", user.ID)
	tokenStr, err := internalpkg.GenerateToken(userIDStr, user.Email, user.Roles, s.cfg.JWTSecret, s.cfg.JWTExpiration)
	if err != nil {
		return nil, fmt.Errorf("failed to generate token")
	}

	var perms map[string]string
	if s.roleRepo != nil {
		roleIDs := make([]uint, 0, len(user.Roles))
		for _, roleStr := range user.Roles {
			id, parseErr := strconv.ParseUint(roleStr, 10, 64)
			if parseErr == nil {
				roleIDs = append(roleIDs, uint(id))
			}
		}
		perms, _ = s.roleRepo.GetPermissionsForRoles(roleIDs)
	}

	return &LoginResult{
		Token: tokenStr,
		User:  user,
		Perms: perms,
	}, nil
}

// RegisterResult contains the register response data
type RegisterResult struct {
	User *model.User `json:"user"`
}

// Register creates a new user account
func (s *AuthService) Register(req dto.RegisterRequest) (*RegisterResult, error) {
	if internalpkg.IsTrimmedEmpty(req.Name) {
		return nil, fmt.Errorf("name is required")
	}
	if !internalpkg.IsValidNIK(req.NIK) {
		return nil, fmt.Errorf("NIK must be exactly 9 digits")
	}
	if internalpkg.IsTrimmedEmpty(req.Dept) {
		return nil, fmt.Errorf("department is required")
	}
	if internalpkg.IsTrimmedEmpty(req.Pos) {
		return nil, fmt.Errorf("position is required")
	}
	if !internalpkg.IsValidEmail(req.Email) {
		return nil, fmt.Errorf("invalid email format")
	}
	if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(req.Email)), RegisterEmailDomain) {
		return nil, fmt.Errorf("email must use the " + RegisterEmailDomain + " domain")
	}
	if !internalpkg.IsPasswordStrong(req.Password) {
		return nil, fmt.Errorf("password must be at least 8 characters and contain both letters and numbers")
	}
	if len(req.Password) > 72 {
		return nil, fmt.Errorf("password must not exceed 72 characters")
	}
	// Hitung karakter (rune), bukan byte — konsisten dengan batas judul di
	// settings_service.go dan paritas dengan maxLength=100 di form register.
	if len([]rune(req.Name)) > 100 {
		return nil, fmt.Errorf("name must not exceed 100 characters")
	}
	if len(req.NIK) > 9 {
		return nil, fmt.Errorf("NIK must not exceed 9 characters")
	}

	if s.userRepo.ExistsByEmail(req.Email) {
		return nil, fmt.Errorf("email is already registered")
	}

	if s.userRepo.ExistsByNIK(req.NIK) {
		return nil, fmt.Errorf("NIK is already registered")
	}

	salt := internalpkg.GenerateSalt()
	hash := internalpkg.HashPasswordFE(req.Password, salt)
	now := time.Now()

	nikPtr := req.NIK
	user := &model.User{
		Email:        req.Email,
		Name:         req.Name,
		NIK:          &nikPtr,
		PasswordHash: hash,
		PasswordSalt: salt,
		IsActive:     true,
		// Role selalu ditentukan server dari pengaturan superadmin —
		// payload register dari klien tidak pernah membawa role.
		Roles:     []string{s.resolveDefaultRoleID()},
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := s.userRepo.Create(user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return &RegisterResult{User: user}, nil
}

// resolveDefaultRoleID returns the role ID for newly registered accounts:
// the superadmin-configured default (business_rules category "registration")
// when it still points at an existing, unlocked role — otherwise the safe
// fallback (Viewer). The value is never taken from the client payload.
func (s *AuthService) resolveDefaultRoleID() string {
	roleID := FallbackRegistrationRoleID
	if s.settingsSvc != nil {
		roleID = s.settingsSvc.GetRegistrationDefaultRoleID()
	}
	if roleID == FallbackRegistrationRoleID {
		return roleID
	}

	// Validate the configured role still exists and is not locked
	// (e.g. it was deleted, or the raw business rule was hand-edited).
	if s.roleRepo == nil {
		return FallbackRegistrationRoleID
	}
	id, err := strconv.ParseUint(roleID, 10, 64)
	if err != nil {
		return FallbackRegistrationRoleID
	}
	role, err := s.roleRepo.GetByID(uint(id))
	if err != nil || role == nil || role.IsLocked {
		return FallbackRegistrationRoleID
	}
	return roleID
}

// RefreshTokenResult contains the refresh token response data
type RefreshTokenResult struct {
	Token string            `json:"token"`
	User  *model.User       `json:"user"`
	Perms map[string]string `json:"perms"`
}

// RefreshToken refreshes an existing JWT token
func (s *AuthService) RefreshToken(tokenStr string) (*RefreshTokenResult, error) {
	claims, err := internalpkg.ParseToken(tokenStr, s.cfg.JWTSecret)
	if err != nil {
		return nil, fmt.Errorf("invalid or expired token")
	}

	uid, err := strconv.ParseUint(claims.UserID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid token: invalid user ID")
	}

	user, err := s.userRepo.GetByID(uint(uid))
	if err != nil || user == nil {
		return nil, fmt.Errorf("user not found")
	}
	if !user.IsActive {
		return nil, fmt.Errorf("account is inactive")
	}

	userIDStr := fmt.Sprintf("%d", user.ID)
	newToken, err := internalpkg.GenerateToken(userIDStr, user.Email, user.Roles, s.cfg.JWTSecret, s.cfg.JWTExpiration)
	if err != nil {
		return nil, fmt.Errorf("failed to generate new token")
	}

	var perms map[string]string
	if s.roleRepo != nil {
		roleIDs := make([]uint, 0, len(user.Roles))
		for _, roleStr := range user.Roles {
			id, parseErr := strconv.ParseUint(roleStr, 10, 64)
			if parseErr == nil {
				roleIDs = append(roleIDs, uint(id))
			}
		}
		perms, _ = s.roleRepo.GetPermissionsForRoles(roleIDs)
	}

	return &RefreshTokenResult{
		Token: newToken,
		User:  user,
		Perms: perms,
	}, nil
}
