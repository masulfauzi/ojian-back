package academic

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "academic_years"

func (m *Module) RegisterRoutes(router fiber.Router) {
	authed := m.guard.Authenticated()
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }

	years := router.Group("/academic-years", authed)
	years.Get("/", can(middleware.ActionView), m.handler.ListYears)
	years.Post("/", can(middleware.ActionCreate), m.handler.CreateYear)
	years.Get("/:id", can(middleware.ActionView), m.handler.GetYear)
	years.Put("/:id", can(middleware.ActionUpdate), m.handler.UpdateYear)
	years.Delete("/:id", can(middleware.ActionDelete), m.handler.DeleteYear)

	// /semesters dibagi dengan modul classroom (copy-memberships), jadi middleware dipasang
	// per route, bukan di group, agar tidak berjalan dua kali.
	// Membaca semester cukup login: guru juga membutuhkannya untuk halaman kelas dan siswa.
	router.Get("/semesters", authed, m.handler.ListSemesters)
	router.Get("/semesters/active", authed, m.handler.ActiveSemester)
	router.Put("/semesters/:id", authed, can(middleware.ActionUpdate), m.handler.UpdateSemester)
	router.Post("/semesters/:id/activate", authed, can(middleware.ActionUpdate), m.handler.ActivateSemester)
}
