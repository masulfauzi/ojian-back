package student

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "students"

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }

	g := router.Group("/students", m.guard.Authenticated())
	g.Get("/", can(middleware.ActionView), m.handler.List)
	g.Post("/", can(middleware.ActionCreate), m.handler.Create)
	// Rute statis /import didaftarkan sebelum /:id.
	g.Get("/import/template", can(middleware.ActionCreate), m.handler.ImportTemplate)
	g.Post("/import", can(middleware.ActionCreate), m.handler.Import)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
	g.Get("/:id/class-history", can(middleware.ActionView), m.handler.ClassHistory)
}
