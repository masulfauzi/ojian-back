// Package attempt adalah modul pengerjaan ujian: mulai, ambil soal, simpan jawaban, kumpulkan,
// tindakan pengawas, dan penilaian (otomatis lewat Worker dan manual oleh guru).
package attempt

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul attempt. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
