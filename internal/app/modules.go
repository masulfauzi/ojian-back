package app

import (
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"

	"github.com/USERNAME/exam-api/internal/config"
)

// Module adalah kontrak minimal setiap modul fitur.
type Module interface {
	RegisterRoutes(router fiber.Router)
}

// registerModules merakit dependency setiap modul secara manual lalu mendaftarkan route-nya.
func registerModules(api fiber.Router, cfg *config.Config, db *gorm.DB) {
	modules := []Module{}
	for _, m := range modules {
		m.RegisterRoutes(api)
	}
}
