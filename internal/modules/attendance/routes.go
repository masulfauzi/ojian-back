package attendance

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuMyAttendance = "my_attendance"
	menuSettings     = "attendance_settings"
)

// Produk Pembelajaran: tanpa langganan aktif modul ini read-only (guard.Product).
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	g := router.Group("/attendance", m.guard.Authenticated(), m.guard.Product(product.Learning))

	g.Get("/today", can(menuMyAttendance, middleware.ActionView), m.handler.Today)
	g.Post("/check-in", can(menuMyAttendance, middleware.ActionCreate), m.checkInLimit, m.handler.CheckIn)
	g.Get("/me/monthly", can(menuMyAttendance, middleware.ActionView), m.handler.Monthly)

	g.Get("/records", can(menuRecords, middleware.ActionView), m.handler.Records)
	g.Put("/records/:studentId/:date", can(menuRecords, middleware.ActionUpdate), m.handler.Correct)
	g.Delete("/records/:studentId/:date", can(menuRecords, middleware.ActionDelete), m.handler.Delete)
	g.Get("/records/:studentId/:date/selfie", can(menuRecords, middleware.ActionView), m.handler.Selfie)
	g.Get("/unassigned-students", can(menuRecords, middleware.ActionView), m.handler.Unassigned)

	g.Get("/summary/today", can(menuReports, middleware.ActionView), m.handler.SummaryToday)
	g.Get("/reports/class", can(menuReports, middleware.ActionView), m.handler.ClassReport)
	g.Get("/reports/students/:id", can(menuReports, middleware.ActionView), m.handler.StudentReport)

	g.Get("/settings", can(menuSettings, middleware.ActionView), m.handler.GetSettings)
	g.Put("/settings", can(menuSettings, middleware.ActionUpdate), m.handler.UpdateSettings)
}
