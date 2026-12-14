// Package teachingassignment adalah modul Administrasi (produk 'admin'): struktur kurikulum per
// tingkat, pembagian tugas mengajar per semester (termasuk team teaching), tugas tambahan dengan
// ekuivalensi JP, laporan validasi, rekap beban mengajar, salin semester, impor Excel, dan dokumen
// SK pembagian tugas. Modul lain memakai AssignmentsFor lewat adapter di internal/app.
package teachingassignment

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul teachingassignment. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
