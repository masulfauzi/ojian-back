// Package question adalah modul bank soal: soal beserta versinya, teks bacaan (stimulus), jenis
// soal, dan sub-paket grader (validasi, penyajian, dan penilaian per jenis soal).
package question

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul question. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
