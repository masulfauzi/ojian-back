// Package billing adalah modul penagihan & langganan (rencana SaaS §5–§6): paket harga (plans),
// hak pakai produk per sekolah (entitlements: trial, langganan semester, manual), invoice bernomor
// urut beserta PDF, pelunasan manual yang idempoten (siap untuk webhook payment gateway), dan
// pengecekan status produk (IsActive) untuk guard.Product dan gembok menu.
package billing

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul billing. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
