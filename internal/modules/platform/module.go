// Package platform adalah konsol super admin platform (rencana SaaS §9): daftar dan detail sekolah
// (produk aktif, trial, pemakaian, tagihan), aktif/nonaktif sekolah, dasbor pendapatan dan langganan
// yang akan berakhir, serta kalender ujian lintas sekolah dengan perkiraan peserta serentak.
package platform

import (
	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
)

// Kode menu dasar hak akses (migrasi 000052).
const (
	menuDashboard = "platform_dashboard"
	menuSchools   = "platform_schools"
	menuCalendar  = "platform_exam_calendar"
)

type Module struct {
	handler *Handler
	guard   *middleware.Guard
}

func New(service *Service, validate *validator.Validator, guard *middleware.Guard) *Module {
	return &Module{handler: NewHandler(service, validate), guard: guard}
}

func (m *Module) RegisterRoutes(router fiber.Router) {
	authed := m.guard.Authenticated()
	can := func(menu string, a middleware.Action) fiber.Handler { return m.guard.Can(menu, a) }
	router.Get("/platform/dashboard", authed, can(menuDashboard, middleware.ActionView), m.handler.Dashboard)
	router.Get("/platform/schools", authed, can(menuSchools, middleware.ActionView), m.handler.Schools)
	router.Get("/platform/schools/:id", authed, can(menuSchools, middleware.ActionView), m.handler.School)
	router.Patch("/platform/schools/:id", authed, can(menuSchools, middleware.ActionUpdate), m.handler.UpdateSchool)
	router.Get("/platform/exam-calendar", authed, can(menuCalendar, middleware.ActionView), m.handler.ExamCalendar)
}
