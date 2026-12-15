package attempt

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// Kode menu yang menjadi dasar hak akses endpoint modul ini.
const (
	menuMyExams = "my_exams"
	menuMonitor = "exam_monitor"
	menuResults = "exam_results"
)

func (m *Module) RegisterRoutes(router fiber.Router) {
	auth := m.guard.Authenticated()
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	student := can(menuMyExams, middleware.ActionView)

	router.Get("/my-exams", auth, student, m.handler.MyExams)
	router.Post("/exam-schedules/:id/start", auth, student, m.handler.Start)

	a := router.Group("/attempts", auth)
	a.Get("/:id", student, m.handler.View)
	a.Put("/:id/answers/:examQuestionId", student, m.handler.SaveAnswer)
	a.Post("/:id/submit", student, m.handler.Submit)
	a.Get("/:id/result", student, m.handler.Result)
	a.Post("/:id/force-submit", can(menuMonitor, middleware.ActionUpdate), m.handler.ForceSubmit)
	a.Post("/:id/void", can(menuMonitor, middleware.ActionUpdate), m.handler.Void)
	a.Patch("/:id/extra-time", can(menuMonitor, middleware.ActionUpdate), m.handler.ExtraTime)

	// Antrian memuat isi soal dan kunci, jadi hanya untuk penilai (update); pemegang hak lihat saja
	// (mis. Kepala Sekolah) cukup dengan rekap nilai.
	router.Get("/grading/queue", auth, can(menuResults, middleware.ActionUpdate), m.handler.Queue)
	router.Put("/answers/:attemptId/:examQuestionId/score", auth, can(menuResults, middleware.ActionUpdate), m.handler.Score)
	router.Post("/exam-questions/:id/regrade", auth, can(menuResults, middleware.ActionUpdate), m.handler.Regrade)
	router.Get("/exam-questions/:id/analysis", auth, can(menuResults, middleware.ActionView), m.handler.Analysis)
}
