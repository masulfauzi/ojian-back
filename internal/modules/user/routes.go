package user

import "github.com/gofiber/fiber/v2"

func (m *Module) RegisterRoutes(router fiber.Router) {
	users := router.Group("/users", m.authenticated, m.adminOnly)
	users.Get("/", m.handler.List)
	users.Post("/", m.handler.Create)
	users.Get("/:id", m.handler.Get)
	users.Put("/:id", m.handler.Update)
	users.Delete("/:id", m.handler.Delete)
}
