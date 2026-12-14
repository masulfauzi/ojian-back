package auth

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

const (
	loginRateLimitMax    = 10
	loginRateLimitWindow = time.Minute

	registerRateLimitMax    = 5
	registerRateLimitWindow = time.Hour

	npsnCheckRateLimitMax    = 30
	npsnCheckRateLimitWindow = time.Minute
)

func (m *Module) RegisterRoutes(router fiber.Router) {
	auth := router.Group("/auth")
	auth.Post("/login", rateLimiter(loginRateLimitMax, loginRateLimitWindow, "Terlalu banyak percobaan login, coba lagi nanti"), m.handler.Login)
	auth.Post("/refresh", m.handler.Refresh)

	// Registrasi mandiri sekolah (publik).
	auth.Get("/register-school/npsn/:npsn",
		rateLimiter(npsnCheckRateLimitMax, npsnCheckRateLimitWindow, "Terlalu banyak permintaan, coba lagi nanti"),
		m.handler.CheckNPSN)
	auth.Post("/register-school",
		rateLimiter(registerRateLimitMax, registerRateLimitWindow, "Terlalu banyak percobaan registrasi, coba lagi nanti"),
		m.handler.RegisterSchool)

	authed := m.guard.Authenticated()
	auth.Get("/me", authed, m.handler.Me)
	auth.Get("/menus", authed, m.handler.Menus)
	auth.Get("/permissions", authed, m.handler.Permissions)
	// Ganti role menerbitkan refresh token dan ganti password tidak boleh saat impersonasi.
	auth.Post("/switch-role", authed, m.guard.NotImpersonated(), m.handler.SwitchRole)
	auth.Post("/change-password", authed, m.guard.NotImpersonated(), m.handler.ChangePassword)

	// Impersonasi admin sekolah oleh super admin platform. Stop juga menerima token impersonasi
	// (satu-satunya route /platform yang boleh, lihat middleware.Guard).
	router.Post("/platform/impersonate", authed, m.guard.NotImpersonated(),
		m.guard.Can(menuPlatformSchools, middleware.ActionUpdate), m.handler.Impersonate)
	router.Post("/platform/impersonate/stop", authed, m.handler.StopImpersonation)
}

// menuPlatformSchools: hak update pada halaman Sekolah konsol platform mengizinkan impersonasi.
const menuPlatformSchools = "platform_schools"


// rateLimiter membatasi jumlah permintaan per IP dalam satu jendela waktu
// (penyimpanan in-memory per instance).
func rateLimiter(max int, window time.Duration, message string) fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          max,
		Expiration:   window,
		KeyGenerator: func(c *fiber.Ctx) string { return c.IP() },
		LimitReached: func(c *fiber.Ctx) error {
			return apperror.TooManyRequests(message)
		},
	})
}
