package learningdoc

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Produk Administrasi: tanpa langganan aktif semua route read-only (guard.Product).
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	group := func(prefix string) fiber.Router {
		return router.Group(prefix, m.guard.Authenticated(), m.guard.Product(product.Admin))
	}
	h := m.handler

	t := group("/learning-doc-types")
	t.Get("/", can(menuTypes, middleware.ActionView), h.ListTypes)
	t.Post("/presets", can(menuTypes, middleware.ActionCreate), h.LoadPreset)
	t.Post("/", can(menuTypes, middleware.ActionCreate), h.CreateType)
	t.Put("/:id", can(menuTypes, middleware.ActionUpdate), h.UpdateType)
	t.Delete("/:id", can(menuTypes, middleware.ActionDelete), h.DeleteType)

	r := group("/learning-doc-requirements")
	r.Get("/", can(menuTypes, middleware.ActionView), h.ListRequirements)
	r.Put("/", can(menuTypes, middleware.ActionUpdate), h.PutRequirements)

	d := group("/learning-docs")
	d.Get("/me", can(menuMine, middleware.ActionView), h.MyObligations)
	d.Post("/me/files", can(menuMine, middleware.ActionCreate), h.Upload)
	d.Get("/me/submissions/:id", can(menuMine, middleware.ActionView), h.MySubmission)
	d.Delete("/me/submissions/:id/files/:media_id", can(menuMine, middleware.ActionDelete), h.RemoveFile)
	d.Post("/me/submissions/:id/submit", can(menuMine, middleware.ActionUpdate), h.Submit)
	d.Get("/submissions", can(menuReview, middleware.ActionView), h.Queue)
	d.Get("/submissions/:id/files/:media_id/url", m.guard.CanAny(middleware.ActionView, menuMine, menuReview, menuRecap), h.FileURL)
	d.Get("/submissions/:id", can(menuReview, middleware.ActionView), h.ReviewDetail)
	d.Post("/submissions/:id/approve", can(menuReview, middleware.ActionUpdate), h.Approve)
	d.Post("/submissions/:id/revision", can(menuReview, middleware.ActionUpdate), h.RequestRevision)
	d.Post("/submissions/:id/reopen", can(menuReview, middleware.ActionUpdate), h.Reopen)
	d.Get("/completeness", can(menuRecap, middleware.ActionView), h.Completeness)
	d.Get("/completeness/export", can(menuRecap, middleware.ActionView), h.ExportCompleteness)
}
