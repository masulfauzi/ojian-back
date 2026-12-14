package role

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "roles"

func (m *Module) RegisterRoutes(router fiber.Router) {
	g := router.Group("/roles", m.guard.Authenticated())
	g.Get("/", m.guard.Can(menuCode, middleware.ActionView), m.handler.List)
	g.Post("/", m.guard.Can(menuCode, middleware.ActionCreate), m.handler.Create)
	g.Get("/:id", m.guard.Can(menuCode, middleware.ActionView), m.handler.Get)
	g.Put("/:id", m.guard.Can(menuCode, middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", m.guard.Can(menuCode, middleware.ActionDelete), m.handler.Delete)
	g.Get("/:id/menus", m.guard.Can(menuCode, middleware.ActionView), m.handler.Matrix)
	g.Put("/:id/menus", m.guard.Can(menuCode, middleware.ActionUpdate), m.handler.UpdateMatrix)
}
