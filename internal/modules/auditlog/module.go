// Package auditlog adalah modul baca audit log (rencana SaaS §7 butir 3): daftar jejak aksi untuk
// konsol platform dan untuk admin sekolah (hanya sekolahnya), serta pembacaan sesi impersonasi.
// Penulisan dilakukan modul lain lewat shared/audit.Recorder di dalam transaksinya.
package auditlog

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// Kode menu dasar hak akses.
const (
	menuSchool   = "audit_logs"
	menuPlatform = "platform_audit_logs"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

func New(service *Service, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service), guard: guard}
}

func (m *Module) RegisterRoutes(router fiber.Router) {
	authed := m.guard.Authenticated()
	router.Get("/audit-logs", authed, m.guard.Can(menuSchool, middleware.ActionView), m.handler.SchoolList)
	router.Get("/platform/audit-logs", authed, m.guard.Can(menuPlatform, middleware.ActionView), m.handler.PlatformList)
}
