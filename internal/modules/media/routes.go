package media

import (
	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/middleware"
)

// menuCode: media soal dikelola sebagai bagian dari bank soal.
const menuCode = "question_bank"

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }
	g := router.Group("/media", m.guard.Authenticated())
	g.Post("/", can(middleware.ActionCreate), m.handler.Upload)
	g.Get("/:id", can(middleware.ActionView), m.handler.Get)
	g.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
}
