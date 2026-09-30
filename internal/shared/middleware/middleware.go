// Package middleware berisi middleware HTTP lintas modul.
package middleware

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/requestid"
)

// Recover menangkap panic, mencatat stack trace lewat slog, lalu meneruskannya sebagai error 500.
func Recover(logger *slog.Logger) fiber.Handler {
	return recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c *fiber.Ctx, e any) {
			logger.Error("panic recovered",
				slog.String("request_id", RequestID(c)),
				slog.String("panic", fmt.Sprint(e)),
				slog.String("path", c.Path()),
			)
		},
	})
}

// RequestIDMiddleware memberi setiap request header X-Request-ID (memakai nilai dari klien bila ada).
func RequestIDMiddleware() fiber.Handler {
	return requestid.New()
}

// RequestID mengambil request id milik request saat ini.
func RequestID(c *fiber.Ctx) string {
	return c.GetRespHeader(fiber.HeaderXRequestID)
}

// Logger mencatat method, path, status, durasi, dan request id setiap request.
// Error dari handler langsung diteruskan ke error handler agar status yang dicatat akurat.
func Logger(logger *slog.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		if err := c.Next(); err != nil {
			if herr := c.App().ErrorHandler(c, err); herr != nil {
				_ = c.SendStatus(fiber.StatusInternalServerError)
			}
		}
		status := c.Response().StatusCode()
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		logger.LogAttrs(c.UserContext(), level, "http request",
			slog.String("method", c.Method()),
			slog.String("path", c.Path()),
			slog.Int("status", status),
			slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			slog.String("request_id", RequestID(c)),
			slog.String("ip", c.IP()),
		)
		return nil
	}
}

// CORS mengizinkan origin yang dipisahkan koma, misalnya "http://localhost:5173,https://app.example.com".
func CORS(allowedOrigins string) fiber.Handler {
	return cors.New(cors.Config{
		AllowOrigins:  strings.ReplaceAll(allowedOrigins, " ", ""),
		AllowMethods:  "GET,POST,PUT,PATCH,DELETE,OPTIONS",
		AllowHeaders:  "Origin, Content-Type, Accept, Authorization, X-Request-ID",
		ExposeHeaders: fiber.HeaderXRequestID,
	})
}
