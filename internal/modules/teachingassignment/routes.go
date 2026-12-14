package teachingassignment

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini (seed migrasi 000048).
const (
	menuCurriculum  = "curriculum_structure"
	menuAssignments = "teaching_assignments"
	menuDuties      = "additional_duties"
	menuWorkload    = "workload_recap"
	menuMine        = "my_teaching_load"
)

// Produk Administrasi: tanpa langganan aktif semua route read-only (guard.Product); pratinjau impor
// dan salin semester (POST tanpa menyimpan) tetap boleh.
func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	group := func(prefix string, opts ...middleware.ProductOption) fiber.Router {
		return router.Group(prefix, m.guard.Authenticated(), m.guard.Product(product.Admin, opts...))
	}
	h := m.handler

	ca := group("/curriculum-allocations")
	ca.Get("/", can(menuCurriculum, middleware.ActionView), h.ListAllocations)
	ca.Post("/bulk", can(menuCurriculum, middleware.ActionCreate), h.BulkAllocations)
	ca.Post("/", can(menuCurriculum, middleware.ActionCreate), h.CreateAllocation)
	ca.Put("/:id", can(menuCurriculum, middleware.ActionUpdate), h.UpdateAllocation)
	ca.Delete("/:id", can(menuCurriculum, middleware.ActionDelete), h.DeleteAllocation)

	ta := group("/teaching-assignments", middleware.ReadOnlyPaths("/import/preview", "/copy/preview"))
	ta.Get("/me", can(menuMine, middleware.ActionView), h.MyAssignments)
	ta.Get("/me/realization", can(menuMine, middleware.ActionView), h.MyRealization)
	ta.Get("/realization", can(menuAssignments, middleware.ActionView), h.Realization)
	ta.Get("/", can(menuAssignments, middleware.ActionView), h.ListAssignments)
	ta.Get("/validation", can(menuAssignments, middleware.ActionView), h.Validation)
	ta.Get("/matrix", can(menuAssignments, middleware.ActionView), h.Matrix)
	ta.Get("/export/sk", can(menuAssignments, middleware.ActionView), h.ExportSK)
	ta.Get("/import/template", can(menuAssignments, middleware.ActionView), h.ImportTemplate)
	ta.Post("/import/preview", can(menuAssignments, middleware.ActionCreate), h.PreviewImport)
	ta.Post("/import", can(menuAssignments, middleware.ActionCreate), h.Import)
	ta.Post("/copy/preview", can(menuAssignments, middleware.ActionCreate), h.PreviewCopy)
	ta.Post("/copy", can(menuAssignments, middleware.ActionCreate), h.Copy)
	ta.Post("/bulk", can(menuAssignments, middleware.ActionCreate), h.BulkCreate)
	ta.Post("/", can(menuAssignments, middleware.ActionCreate), h.CreateAssignment)
	ta.Get("/:id", can(menuAssignments, middleware.ActionView), h.GetAssignment)
	ta.Put("/:id", can(menuAssignments, middleware.ActionUpdate), h.UpdateAssignment)
	ta.Delete("/:id", can(menuAssignments, middleware.ActionDelete), h.DeleteAssignment)

	dt := group("/duty-types")
	dt.Get("/", can(menuDuties, middleware.ActionView), h.ListDutyTypes)
	dt.Post("/", can(menuDuties, middleware.ActionCreate), h.CreateDutyType)
	dt.Put("/:id", can(menuDuties, middleware.ActionUpdate), h.UpdateDutyType)
	dt.Delete("/:id", can(menuDuties, middleware.ActionDelete), h.DeleteDutyType)

	ad := group("/additional-duties")
	ad.Get("/", can(menuDuties, middleware.ActionView), h.ListDuties)
	ad.Post("/", can(menuDuties, middleware.ActionCreate), h.CreateDuty)
	ad.Put("/:id", can(menuDuties, middleware.ActionUpdate), h.UpdateDuty)
	ad.Delete("/:id", can(menuDuties, middleware.ActionDelete), h.DeleteDuty)

	wl := group("/workload")
	wl.Get("/me", can(menuMine, middleware.ActionView), h.MyWorkload)
	wl.Get("/", can(menuWorkload, middleware.ActionView), h.Workload)
	wl.Get("/export", can(menuWorkload, middleware.ActionView), h.ExportWorkload)
	wl.Get("/settings", can(menuWorkload, middleware.ActionView), h.GetSettings)
	wl.Put("/settings", can(menuWorkload, middleware.ActionUpdate), h.UpdateSettings)
}
