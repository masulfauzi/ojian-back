package teachingschedule

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuMine  = "my_schedule"
	menuAdmin = "teaching_schedules"
)

// Produk Pembelajaran: tanpa langganan aktif modul ini read-only (guard.Product); pratinjau generate
// (POST tanpa menyimpan) tetap boleh.
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	g := router.Group("/schedules", m.guard.Authenticated(),
		m.guard.Product(product.Learning, middleware.ReadOnlyPaths("/generate/preview")))
	g.Get("/me", can(menuMine, middleware.ActionView), m.handler.Mine)
	g.Post("/me/generate/preview", can(menuMine, middleware.ActionView), m.handler.PreviewMine)
	g.Post("/me/generate", can(menuMine, middleware.ActionCreate), m.handler.GenerateMine)
	g.Post("/me", can(menuMine, middleware.ActionCreate), m.handler.CreateMine)
	g.Put("/me/:id", can(menuMine, middleware.ActionUpdate), m.handler.UpdateMine)
	g.Delete("/me/:id", can(menuMine, middleware.ActionDelete), m.handler.DeleteMine)

	g.Get("/", can(menuAdmin, middleware.ActionView), m.handler.List)
	g.Get("/class/:classId", can(menuAdmin, middleware.ActionView), m.handler.ClassSchedule)
	g.Post("/generate/preview", can(menuAdmin, middleware.ActionView), m.handler.Preview)
	g.Post("/generate", can(menuAdmin, middleware.ActionCreate), m.handler.Generate)
	g.Post("/", can(menuAdmin, middleware.ActionCreate), m.handler.Create)
	g.Put("/:id", can(menuAdmin, middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(menuAdmin, middleware.ActionDelete), m.handler.Delete)
}
