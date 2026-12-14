// Package learningdoc adalah modul pengumpulan perangkat pembelajaran (produk 'admin'): jenis
// perangkat per sekolah (dengan preset Kurikulum Merdeka/K13), pengaturan batas waktu per semester,
// kewajiban yang diturunkan dari pembagian tugas mengajar (lewat adapter, bukan import), unggah
// berkas ke media, verifikasi dengan riwayat, dan rekap kelengkapan beserta ekspor Excel.
package learningdoc

import (
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul learningdoc. guard dirakit di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}
