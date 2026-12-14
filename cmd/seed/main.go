// Command seed membuat akun super admin pertama (level platform, tanpa sekolah) dari variabel
// SEED_ADMIN_* di .env. Aman dijalankan berulang kali: bila username atau email sudah terdaftar,
// seed dilewati. Role sistem dan menu dibuat oleh migrasi 000008.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/masulfauzi/ojian-back/internal/config"
	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/role"
	"github.com/masulfauzi/ojian-back/internal/modules/user"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("seed gagal", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Validasi memakai aturan yang sama dengan pembuatan user lewat API.
	req := user.CreateUserRequest{
		Name:     cfg.Seed.AdminName,
		Username: cfg.Seed.AdminUsername,
		Email:    cfg.Seed.AdminEmail,
		Password: cfg.Seed.AdminPassword,
		RoleIDs:  []uuid.UUID{uuid.New()}, // placeholder; role super_admin diambil dari DB
	}
	err = validator.New().Struct(req)
	if err == nil && user.NormalizeEmail(req.Email) == "" {
		// Admin login dengan email, jadi SEED_ADMIN_EMAIL wajib diisi.
		err = apperror.Validation([]apperror.FieldError{{Field: "email", Message: "wajib diisi untuk admin"}})
	}
	if err != nil {
		if appErr, ok := apperror.As(err); ok {
			for _, f := range appErr.Fields {
				logger.Error("SEED_ADMIN tidak valid", slog.String("field", f.Field), slog.String("message", f.Message))
			}
		}
		return errors.New("periksa SEED_ADMIN_NAME, SEED_ADMIN_USERNAME, SEED_ADMIN_EMAIL, dan SEED_ADMIN_PASSWORD")
	}

	db, err := database.Connect(cfg.DB, cfg.App.IsProduction())
	if err != nil {
		return err
	}
	defer database.Close(db)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	users := user.NewRepository(db)
	email := user.NormalizeEmail(req.Email)
	if exists, err := users.UsernameExists(ctx, req.Username, uuid.Nil); err != nil || exists {
		if err == nil {
			logger.Info("admin sudah ada, seed dilewati", slog.String("username", req.Username))
		}
		return err
	}
	if exists, err := users.EmailExists(ctx, email, uuid.Nil); err != nil || exists {
		if err == nil {
			logger.Info("email admin sudah dipakai, seed dilewati", slog.String("email", email))
		}
		return err
	}

	superAdmin, err := role.NewRepository(db).FindSystemByCode(ctx, identity.RoleSuperAdmin)
	if err != nil {
		return errors.New("role super_admin tidak ditemukan, jalankan `make migrate-up` terlebih dahulu")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), cfg.BcryptCost)
	if err != nil {
		return err
	}
	admin := &user.User{
		Name:         req.Name,
		Username:     req.Username,
		Email:        &email,
		PasswordHash: string(hash),
		IsActive:     true,
	}
	if err := users.CreateWithRoles(ctx, admin, []user.UserRole{{RoleID: superAdmin.ID, IsDefault: true}}); err != nil {
		return err
	}
	logger.Info("super admin berhasil dibuat",
		slog.String("id", admin.ID.String()), slog.String("username", admin.Username), slog.String("email", email))
	return nil
}
