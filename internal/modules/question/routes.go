package question

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// menuCode adalah kode menu yang menjadi dasar hak akses endpoint modul ini.
const menuCode = "question_bank"

func (m *Module) RegisterRoutes(router fiber.Router) {
	authed := m.guard.Authenticated()
	can := func(a middleware.Action) fiber.Handler { return m.guard.Can(menuCode, a) }

	router.Get("/question-types", authed, can(middleware.ActionView), m.handler.Types)

	q := router.Group("/questions", authed)
	q.Get("/", can(middleware.ActionView), m.handler.List)
	q.Post("/", can(middleware.ActionCreate), m.handler.Create)
	q.Post("/validate", can(middleware.ActionCreate), m.handler.Validate)
	q.Get("/:id", can(middleware.ActionView), m.handler.Get)
	q.Put("/:id", can(middleware.ActionUpdate), m.handler.Update)
	q.Delete("/:id", can(middleware.ActionDelete), m.handler.Delete)
	q.Patch("/:id/status", can(middleware.ActionUpdate), m.handler.SetStatus)
	q.Post("/:id/copy", can(middleware.ActionCreate), m.handler.Copy)
	q.Get("/:id/versions", can(middleware.ActionView), m.handler.Versions)
	q.Get("/:id/versions/:no", can(middleware.ActionView), m.handler.Version)
	q.Get("/:id/preview", can(middleware.ActionView), m.handler.Preview)

	st := router.Group("/stimuli", authed)
	st.Get("/", can(middleware.ActionView), m.handler.ListStimuli)
	st.Post("/", can(middleware.ActionCreate), m.handler.CreateStimulus)
	st.Get("/:id", can(middleware.ActionView), m.handler.GetStimulus)
	st.Put("/:id", can(middleware.ActionUpdate), m.handler.UpdateStimulus)
	st.Delete("/:id", can(middleware.ActionDelete), m.handler.DeleteStimulus)
}
