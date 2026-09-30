package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

// ErrUserNotFound dikembalikan implementasi UserFinder bila user tidak ada.
var ErrUserNotFound = errors.New("user tidak ditemukan")

// Account adalah data user yang dibutuhkan modul auth.
type Account struct {
	ID           uuid.UUID
	Name         string
	Email        string
	PasswordHash string
	Role         string
	IsActive     bool
	CreatedAt    time.Time
}

// UserFinder adalah kebutuhan modul auth terhadap penyimpanan user. Modul auth tidak
// mengimpor modul user; implementasinya disambungkan di internal/app/modules.go.
type UserFinder interface {
	FindByEmail(ctx context.Context, email string) (*Account, error)
	FindByID(ctx context.Context, id uuid.UUID) (*Account, error)
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
}

const msgInvalidCredentials = "Email atau password salah"

// Service berisi logika autentikasi. Tidak mengenal Fiber maupun GORM.
type Service struct {
	users      UserFinder
	tokens     *TokenManager
	bcryptCost int
	// dummyHash dipakai saat email tidak ditemukan agar waktu respons login setara.
	dummyHash []byte
}

func NewService(users UserFinder, tokens *TokenManager, bcryptCost int) *Service {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcryptCost)
	return &Service{users: users, tokens: tokens, bcryptCost: bcryptCost, dummyHash: dummy}
}

func (s *Service) Login(ctx context.Context, req LoginRequest) (*TokenResponse, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	account, err := s.users.FindByEmail(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(req.Password))
		return nil, apperror.Unauthorized(msgInvalidCredentials)
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(req.Password)) != nil {
		return nil, apperror.Unauthorized(msgInvalidCredentials)
	}
	if !account.IsActive {
		return nil, apperror.Unauthorized("Akun tidak aktif")
	}
	return s.issueTokens(account)
}

func (s *Service) Refresh(ctx context.Context, req RefreshRequest) (*TokenResponse, error) {
	claims, err := s.tokens.Parse(req.RefreshToken, TokenTypeRefresh)
	if err != nil {
		return nil, apperror.Unauthorized("Refresh token tidak valid atau sudah kedaluwarsa")
	}
	account, err := s.activeAccount(ctx, uuid.MustParse(claims.Subject))
	if err != nil {
		return nil, err
	}
	return s.issueTokens(account)
}

func (s *Service) Me(ctx context.Context, userID uuid.UUID) (*MeResponse, error) {
	account, err := s.activeAccount(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := toMeResponse(account)
	return &res, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, req ChangePasswordRequest) error {
	if req.NewPassword == req.OldPassword {
		return apperror.Validation([]apperror.FieldError{
			{Field: "new_password", Message: "tidak boleh sama dengan password lama"},
		})
	}
	account, err := s.activeAccount(ctx, userID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(req.OldPassword)) != nil {
		return apperror.BadRequest("Password lama salah")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), s.bcryptCost)
	if err != nil {
		return apperror.Internal(err)
	}
	if err := s.users.UpdatePassword(ctx, userID, string(hash)); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return apperror.Unauthorized("User tidak ditemukan atau tidak aktif")
		}
		return apperror.Internal(err)
	}
	return nil
}

// activeAccount memastikan user masih ada dan aktif.
func (s *Service) activeAccount(ctx context.Context, id uuid.UUID) (*Account, error) {
	account, err := s.users.FindByID(ctx, id)
	if errors.Is(err, ErrUserNotFound) {
		return nil, apperror.Unauthorized("User tidak ditemukan atau tidak aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !account.IsActive {
		return nil, apperror.Unauthorized("User tidak ditemukan atau tidak aktif")
	}
	return account, nil
}

func (s *Service) issueTokens(a *Account) (*TokenResponse, error) {
	access, accessExp, err := s.tokens.Generate(a.ID, a.Role, TokenTypeAccess)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	refresh, refreshExp, err := s.tokens.Generate(a.ID, a.Role, TokenTypeRefresh)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &TokenResponse{
		AccessToken:           access,
		AccessTokenExpiresAt:  accessExp,
		RefreshToken:          refresh,
		RefreshTokenExpiresAt: refreshExp,
		TokenType:             "Bearer",
	}, nil
}
