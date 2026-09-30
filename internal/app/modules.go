package app

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/USERNAME/exam-api/internal/config"
	"github.com/USERNAME/exam-api/internal/modules/auth"
	"github.com/USERNAME/exam-api/internal/modules/user"
	"github.com/USERNAME/exam-api/internal/shared/middleware"
	"github.com/USERNAME/exam-api/internal/shared/validator"
)

// Module adalah kontrak minimal setiap modul fitur.
type Module interface {
	RegisterRoutes(router fiber.Router)
}

// registerModules merakit dependency setiap modul secara manual (tanpa DI framework)
// lalu mendaftarkan route-nya di bawah /api/v1.
func registerModules(api fiber.Router, cfg *config.Config, db *gorm.DB) {
	validate := validator.New()
	tokens := auth.NewTokenManager(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	authenticated := middleware.Authenticated(tokens)

	// user
	userRepo := user.NewRepository(db)
	userService := user.NewService(userRepo, cfg.BcryptCost)
	userModule := user.New(userService, validate, authenticated)

	// auth (bergantung pada penyimpanan user lewat interface auth.UserFinder)
	authService := auth.NewService(authUserFinder{repo: userRepo}, tokens, cfg.BcryptCost)
	authModule := auth.New(authService, validate, authenticated)

	modules := []Module{authModule, userModule}
	for _, m := range modules {
		m.RegisterRoutes(api)
	}
}

// authUserFinder menyambungkan user.Repository ke interface auth.UserFinder,
// sehingga modul auth dan user tidak saling import.
type authUserFinder struct {
	repo user.Repository
}

func (f authUserFinder) FindByEmail(ctx context.Context, email string) (*auth.Account, error) {
	u, err := f.repo.FindByEmail(ctx, email)
	return toAuthAccount(u, err)
}

func (f authUserFinder) FindByID(ctx context.Context, id uuid.UUID) (*auth.Account, error) {
	u, err := f.repo.FindByID(ctx, id)
	return toAuthAccount(u, err)
}

func (f authUserFinder) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	err := f.repo.UpdatePassword(ctx, id, passwordHash)
	if errors.Is(err, user.ErrNotFound) {
		return auth.ErrUserNotFound
	}
	return err
}

func toAuthAccount(u *user.User, err error) (*auth.Account, error) {
	if errors.Is(err, user.ErrNotFound) {
		return nil, auth.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.Account{
		ID:           u.ID,
		Name:         u.Name,
		Email:        u.Email,
		PasswordHash: u.PasswordHash,
		Role:         u.Role,
		IsActive:     u.IsActive,
		CreatedAt:    u.CreatedAt,
	}, nil
}
