package subject

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "subjects"

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }
	g := router.Group("/subjects", m.guard.Authenticated())
	g.Get("/", can(middleware.ActionView), m.handler.List)
	g.Post("/", can(middleware.ActionCreate), m.handler.Create)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
}
