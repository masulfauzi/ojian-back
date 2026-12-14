package leave

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuMyLeaves = "my_leaves"

// Produk Pembelajaran: tanpa langganan aktif modul ini read-only (guard.Product).
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	g := router.Group("/leaves", m.guard.Authenticated(), m.guard.Product(product.Learning))
	g.Get("/me", can(menuMyLeaves, middleware.ActionView), m.handler.Mine)
	g.Get("/", can(menuLeaves, middleware.ActionView), m.handler.List)
	g.Post("/", can(menuMyLeaves, middleware.ActionCreate), m.handler.Create)
	g.Get("/:id", m.guard.CanAny(middleware.ActionView, menuMyLeaves, menuLeaves), m.handler.Get)
	g.Get("/:id/files/:mediaId", m.guard.CanAny(middleware.ActionView, menuMyLeaves, menuLeaves), m.handler.FileURL)
	g.Post("/:id/cancel", can(menuMyLeaves, middleware.ActionUpdate), m.handler.Cancel)
	g.Post("/:id/approve", can(menuLeaves, middleware.ActionUpdate), m.handler.Approve)
	g.Post("/:id/reject", can(menuLeaves, middleware.ActionUpdate), m.handler.Reject)
	g.Post("/:id/revoke", can(menuLeaves, middleware.ActionUpdate), m.handler.Revoke)
}
