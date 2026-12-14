// Package attendance adalah modul presensi siswa: presensi selfie harian, rekap, koreksi manual,
// pengaturan, penutupan harian (alpa), dan dampak izin yang disetujui.
package attendance

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler      *Handler
	guard        *middleware.Guard
	checkInLimit fiber.Handler
}

// Options mengatur batas unggah selfie dan pembatasan laju presensi.
type Options struct {
	MaxSelfieBytes   int64
	CheckinPerMinute int
}

// New membuat modul attendance. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard, opt Options) *Module {
	limit := middleware.RateLimitPerUserAndIP("checkin",
		ratelimit.New(opt.CheckinPerMinute, time.Minute), ratelimit.New(opt.CheckinPerMinute*20, time.Minute))
	return &Module{handler: NewHandler(service, validate, opt.MaxSelfieBytes), guard: guard, checkInLimit: limit}
}

func tooLarge(max int64) error {
	return apperror.Coded("FILE_TOO_LARGE", http.StatusRequestEntityTooLarge,
		"Ukuran foto maksimal "+strconv.FormatInt(max/1024/1024, 10)+" MB")
}
