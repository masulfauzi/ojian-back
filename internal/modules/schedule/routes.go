package schedule

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuSchedules = "exam_schedules"
	menuMonitor   = "exam_monitor"
	menuResults   = "exam_results"
)

func (m *Module) RegisterRoutes(router fiber.Router) {
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	g := router.Group("/exam-schedules", m.guard.Authenticated())
	g.Get("/", can(menuSchedules, middleware.ActionView), m.handler.List)
	g.Post("/", can(menuSchedules, middleware.ActionCreate), m.handler.Create)
	g.Get("/:id", can(menuSchedules, middleware.ActionView), m.handler.Get)
	g.Put("/:id", can(menuSchedules, middleware.ActionUpdate), m.handler.Update)
	g.Delete("/:id", can(menuSchedules, middleware.ActionDelete), m.handler.Delete)
	g.Put("/:id/classes", can(menuSchedules, middleware.ActionUpdate), m.handler.SetClasses)
	g.Get("/:id/participants", can(menuSchedules, middleware.ActionView), m.handler.Participants)
	g.Post("/:id/participants", can(menuSchedules, middleware.ActionUpdate), m.handler.AddParticipant)
	g.Post("/:id/participants/sync", can(menuSchedules, middleware.ActionUpdate), m.handler.SyncParticipants)
	g.Patch("/:id/participants/:studentId", can(menuSchedules, middleware.ActionUpdate), m.handler.UpdateParticipant)
	g.Post("/:id/publish", can(menuSchedules, middleware.ActionUpdate), m.handler.Publish)
	g.Post("/:id/cancel", can(menuSchedules, middleware.ActionUpdate), m.handler.Cancel)
	g.Post("/:id/extend", can(menuSchedules, middleware.ActionUpdate), m.handler.Extend)
	g.Post("/:id/remedial", can(menuSchedules, middleware.ActionCreate), m.handler.Remedial)

	g.Get("/:id/token", can(menuMonitor, middleware.ActionView), m.handler.Token)
	g.Post("/:id/token/regenerate", can(menuMonitor, middleware.ActionUpdate), m.handler.RegenerateToken)
	g.Get("/:id/monitor", can(menuMonitor, middleware.ActionView), m.handler.Monitor)

	g.Get("/:id/results", can(menuResults, middleware.ActionView), m.handler.Results)
	g.Post("/:id/results/publish", can(menuResults, middleware.ActionUpdate), m.handler.PublishResults)
}
