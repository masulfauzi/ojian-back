package exam

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "exams"

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }
	g := router.Group("/exams", m.guard.Authenticated())
	g.Get("/", can(middleware.ActionView), m.handler.List)
	g.Post("/", can(middleware.ActionCreate), m.handler.Create)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
	g.Put("/:id/questions", can(middleware.ActionUpdate), m.handler.SetQuestions)
	g.Post("/:id/publish", can(middleware.ActionUpdate), m.handler.Publish)
	g.Patch("/:id/archive", can(middleware.ActionUpdate), m.handler.Archive)
	g.Post("/:id/duplicate", can(middleware.ActionCreate), m.handler.Duplicate)
}
