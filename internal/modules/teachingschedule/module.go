// Package teachingschedule adalah modul jadwal mengajar berbasis semester yang dibentuk dari pola
// jurnal (generator.go, fungsi murni) dan dapat dikoreksi manual. Route: /schedules. Nama paket
// berbeda dari modul schedule (jadwal ujian, /exam-schedules).
package teachingschedule

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul teachingschedule. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
