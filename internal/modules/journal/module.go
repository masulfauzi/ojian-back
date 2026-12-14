// Package journal adalah modul jurnal mengajar guru: jurnal per sesi berbasis semester, siswa dan
// kehadiran (presensi pagi), ringkasan, laporan Excel, dan pengaturan jurnal sekolah.
package journal

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler     *Handler
	guard       *middleware.Guard
	exportLimit fiber.Handler
}

// New membuat modul journal. exportPerMinute membatasi ekspor Excel per user dan per IP.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard, exportPerMinute int) *Module {
	limit := middleware.RateLimitPerUserAndIP("journal-export",
		ratelimit.New(exportPerMinute, time.Minute), ratelimit.New(exportPerMinute*10, time.Minute))
	return &Module{handler: NewHandler(service, validate), guard: guard, exportLimit: limit}
}
