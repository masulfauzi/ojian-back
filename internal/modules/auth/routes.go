package auth

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

const (
	loginRateLimitMax    = 10
	loginRateLimitWindow = time.Minute
)

func (m *Module) RegisterRoutes(router fiber.Router) {
	auth := router.Group("/auth")
	auth.Post("/login", loginRateLimiter(), m.handler.Login)
	auth.Post("/refresh", m.handler.Refresh)

	authed := m.guard.Authenticated()
	auth.Get("/me", authed, m.handler.Me)
	auth.Get("/menus", authed, m.handler.Menus)
	auth.Get("/permissions", authed, m.handler.Permissions)
	auth.Post("/switch-role", authed, m.handler.SwitchRole)
	auth.Post("/change-password", authed, m.handler.ChangePassword)
}

// loginRateLimiter membatasi percobaan login per IP (penyimpanan in-memory per instance).
func loginRateLimiter() fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          loginRateLimitMax,
		Expiration:   loginRateLimitWindow,
		KeyGenerator: func(c *fiber.Ctx) string { return c.IP() },
		LimitReached: func(c *fiber.Ctx) error {
			return apperror.TooManyRequests("Terlalu banyak percobaan login, coba lagi nanti")
		},
	})
}
