// Package media adalah modul unggah dan akses file media (soal, selfie presensi, bukti izin) di
// penyimpanan objek MinIO/S3.
package media

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
)

type Module struct {
	handler     *Handler
	guard       *middleware.Guard
	uploadLimit fiber.Handler
}

// New membuat modul media. guard dirakit di internal/app/modules.go. uploadPerMinute membatasi
// unggahan per user dan per IP.
func New(service *Service, guard *middleware.Guard, uploadPerMinute int) *Module {
	limit := middleware.RateLimitPerUserAndIP("media-upload",
		ratelimit.New(uploadPerMinute, time.Minute), ratelimit.New(uploadPerMinute*10, time.Minute))
	return &Module{handler: NewHandler(service), guard: guard, uploadLimit: limit}
}
