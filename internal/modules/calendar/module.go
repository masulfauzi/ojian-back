// Package calendar adalah modul hari libur sekolah. Hari sekolah sendiri dihitung fungsi SQL
// school_days() (migrasi 000033).
package calendar

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul calendar. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
