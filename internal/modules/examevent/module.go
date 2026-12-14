// Package examevent adalah modul event ujian resmi: wadah semua jadwal ujian (maks. 31 hari),
// kelas sasaran, peserta berbayar (snapshot saat diajukan), siklus draft → awaiting_payment →
// active → closed, dan penutupan otomatis.
package examevent

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul examevent. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
