// Package app membuat Fiber app, memasang middleware global, error handler, dan modul.
package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/swagger"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/config"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/storage"
)

// New merakit Fiber app lengkap dengan middleware global dan semua modul. Pekerjaan latar belakang
// (penilaian, pengumpulan otomatis) dikembalikan untuk dijalankan dan dihentikan pemanggil.
func New(cfg *config.Config, db *gorm.DB, store storage.Storage, logger *slog.Logger) (*fiber.App, []Background) {
	app := fiber.New(fiber.Config{
		AppName: cfg.App.Name,
		// 25 MB: cukup untuk unggah media soal (maks MEDIA_MAX_SIZE_MB) dan Excel impor siswa.
		BodyLimit:    25 * 1024 * 1024,
		ErrorHandler: ErrorHandler(logger),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	})

	// Urutan: recover -> request id -> logger -> CORS -> routing.
	app.Use(middleware.Recover(logger))
	app.Use(middleware.RequestIDMiddleware())
	app.Use(middleware.Logger(logger))
	app.Use(middleware.CORS(cfg.App.CORSAllowedOrigins))

	app.Get("/health", healthHandler(db))
	if !cfg.App.IsProduction() {
		registerSwagger(app)
	}

	api := app.Group("/api/v1")
	jobs := registerModules(api, cfg, db, store, logger)

	app.Use(func(c *fiber.Ctx) error {
		return apperror.NotFound("Endpoint tidak ditemukan")
	})
	return app, jobs
}

// ErrorHandler memetakan error ke format response standar.
// Error yang tidak dikenal dicatat detailnya dan dikirim sebagai 500 generik.
func ErrorHandler(logger *slog.Logger) fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		if appErr, ok := apperror.As(err); ok {
			if appErr.Code == apperror.CodeInternal {
				logInternal(c, logger, err)
				return response.Error(c, fiber.StatusInternalServerError, apperror.InternalMessage, nil)
			}
			return response.AppError(c, appErr)
		}

		// Error bawaan Fiber (route tidak ada, method salah, body terlalu besar, dsb).
		var fiberErr *fiber.Error
		if errors.As(err, &fiberErr) && fiberErr.Code < fiber.StatusInternalServerError {
			return response.Error(c, fiberErr.Code, fiberErr.Message, nil)
		}

		logInternal(c, logger, err)
		return response.Error(c, fiber.StatusInternalServerError, apperror.InternalMessage, nil)
	}
}

// registerSwagger memasang Swagger UI di /swagger/*. Spec didaftarkan oleh paket docs
// (di-import di cmd/api/main.go) yang dihasilkan `make swag`.
func registerSwagger(app *fiber.App) {
	app.Get("/swagger/*", swagger.HandlerDefault)
}

func logInternal(c *fiber.Ctx, logger *slog.Logger, err error) {
	logger.ErrorContext(c.UserContext(), "internal error",
		slog.String("request_id", middleware.RequestID(c)),
		slog.String("method", c.Method()),
		slog.String("path", c.Path()),
		slog.String("error", err.Error()),
	)
}

type healthData struct {
	Status   string `json:"status" example:"ok"`
	Database string `json:"database" example:"up"`
}

// healthHandler melaporkan status aplikasi dan hasil ping database (200 atau 503).
// Tidak dimasukkan ke Swagger karena berada di luar basePath /api/v1.
func healthHandler(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
		defer cancel()

		data := healthData{Status: "ok", Database: "up"}
		status := fiber.StatusOK
		sqlDB, err := db.DB()
		if err == nil {
			err = sqlDB.PingContext(ctx)
		}
		if err != nil {
			data = healthData{Status: "degraded", Database: "down"}
			status = fiber.StatusServiceUnavailable
		}
		return response.Success(c, status, "OK", data)
	}
}
