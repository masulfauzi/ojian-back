// Package media adalah modul unggah dan akses file media soal (penyimpanan objek MinIO/S3).
package media

import (
	"github.com/USERNAME/exam-api/internal/shared/middleware"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

// New membuat modul media. guard dirakit di internal/app/modules.go.
func New(service *Service, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service), guard: guard}
}
