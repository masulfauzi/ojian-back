package classroom

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "classes"

func (m *Module) RegisterRoutes(router fiber.Router) {
	authed := m.guard.Authenticated()
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }

	g := router.Group("/classes", authed)
	g.Get("/", can(middleware.ActionView), m.handler.List)
	g.Post("/", can(middleware.ActionCreate), m.handler.Create)
	g.Post("/copy", can(middleware.ActionCreate), m.handler.Copy)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
	g.Get("/:id/students", can(middleware.ActionView), m.handler.Members)
	g.Put("/:id/students", can(middleware.ActionUpdate), m.handler.SetMembers)
	g.Delete("/:id/students/:studentId", can(middleware.ActionUpdate), m.handler.RemoveMember)

	// Path /semesters dibagi dengan modul academic: middleware dipasang per route.
	router.Post("/semesters/:id/copy-memberships", authed, can(middleware.ActionUpdate), m.handler.CopyMemberships)
	router.Post("/promotions", authed, can(middleware.ActionUpdate), m.handler.Promote)
}
