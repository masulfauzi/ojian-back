package media

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode: media soal dikelola sebagai bagian dari bank soal.
const menuCode = "question_bank"

// menuMyLeaves: bukti izin diunggah siswa dari halaman Izin Saya.
const menuMyLeaves = "my_leaves"

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }
	g := router.Group("/media", m.guard.Authenticated())
	uploadPerm := m.guard.CanFunc(func(c *fiber.Ctx) (string, middleware.Action) {
		if c.FormValue("purpose") == PurposeLeaveProof {
			return menuMyLeaves, middleware.ActionCreate
		}
		return menuCode, middleware.ActionCreate
	})
	g.Post("/", m.uploadLimit, uploadPerm, m.handler.Upload)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
}
