// Package auth adalah modul autentikasi: login, refresh token, profil, dan ganti password.
package auth

import (
	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/validator"
)

type Module struct {
	handler       *Handler
	authenticated fiber.Handler
}

// New membuat modul auth. authenticated adalah middleware autentikasi yang sudah dirakit
// di internal/app/modules.go.
func New(service *Service, validate *validator.Validator, authenticated fiber.Handler) *Module {
	return &Module{
		handler:       NewHandler(service, validate),
		authenticated: authenticated,
	}
}
