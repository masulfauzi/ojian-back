// Command seed membuat akun admin pertama dari variabel SEED_ADMIN_* di .env.
// Aman dijalankan berulang kali: bila email sudah terdaftar, seed dilewati.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/USERNAME/exam-api/internal/config"
	"github.com/USERNAME/exam-api/internal/database"
	"github.com/USERNAME/exam-api/internal/modules/user"
	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/validator"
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

	req := user.CreateUserRequest{
		Name:     cfg.Seed.AdminName,
		Email:    cfg.Seed.AdminEmail,
		Password: cfg.Seed.AdminPassword,
		Role:     user.RoleAdmin,
	}
	if err := validator.New().Struct(req); err != nil {
		if appErr, ok := apperror.As(err); ok {
			for _, f := range appErr.Fields {
				logger.Error("SEED_ADMIN tidak valid", slog.String("field", f.Field), slog.String("message", f.Message))
			}
		}
		return errors.New("periksa SEED_ADMIN_NAME, SEED_ADMIN_EMAIL, dan SEED_ADMIN_PASSWORD")
	}

	db, err := database.Connect(cfg.DB, cfg.App.IsProduction())
	if err != nil {
		return err
	}
	defer database.Close(db)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	service := user.NewService(user.NewRepository(db), cfg.BcryptCost)
	created, err := service.Create(ctx, req)
	if apperror.HasCode(err, apperror.CodeConflict) {
		logger.Info("admin sudah ada, seed dilewati", slog.String("email", user.NormalizeEmail(req.Email)))
		return nil
	}
	if err != nil {
		return err
	}
	logger.Info("admin berhasil dibuat", slog.String("id", created.ID.String()), slog.String("email", created.Email))
	return nil
}
