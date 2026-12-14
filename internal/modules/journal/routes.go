package journal

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuMine     = "my_journals"
	menuSettings = "journal_settings"
)

// Produk Pembelajaran: tanpa langganan aktif modul ini read-only (guard.Product).
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	g := router.Group("/journals", m.guard.Authenticated(), m.guard.Product(product.Learning))
	g.Get("/me", can(menuMine, middleware.ActionView), m.handler.Mine)
	g.Get("/options", can(menuMine, middleware.ActionView), m.handler.Options)
	g.Get("/me/summary", can(menuMine, middleware.ActionView), m.handler.Summary)
	g.Get("/me/export", can(menuMine, middleware.ActionView), m.exportLimit, m.handler.ExportMine)
	g.Get("/export", can(menuReports, middleware.ActionView), m.exportLimit, m.handler.Export)
	g.Get("/", can(menuReports, middleware.ActionView), m.handler.List)
	g.Post("/", can(menuMine, middleware.ActionCreate), m.handler.Create)
	g.Get("/:id/students", m.guard.CanAny(middleware.ActionView, menuMine, menuReports), m.handler.Students)
	g.Get("/:id", can(menuMine, middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(menuMine, middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(menuMine, middleware.ActionDelete), m.handler.Delete)

	s := router.Group("/journal-settings", m.guard.Authenticated(), m.guard.Product(product.Learning))
	s.Get("/", can(menuSettings, middleware.ActionView), m.handler.GetSettings)
	s.Put("/", can(menuSettings, middleware.ActionUpdate), m.handler.UpdateSettings)
}
