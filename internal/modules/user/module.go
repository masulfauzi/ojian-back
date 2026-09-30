// Package user adalah modul manajemen user (khusus admin).
package user

import (
	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/middleware"
	"github.com/USERNAME/exam-api/internal/shared/validator"
)

type Module struct {
	handler       *Handler
	authenticated fiber.Handler
	adminOnly     fiber.Handler
}

// New membuat modul user. authenticated adalah middleware autentikasi yang sudah dirakit
// di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, authenticated fiber.Handler) *Module {
	return &Module{
		handler:       NewHandler(service, validate),
		authenticated: authenticated,
		adminOnly:     middleware.RequireRole(RoleAdmin),
	}
}
