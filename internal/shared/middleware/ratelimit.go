package middleware

import (
	"net/http"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
)

// CodeRateLimited adalah kode error untuk permintaan yang melewati batas laju.
const CodeRateLimited apperror.Code = "RATE_LIMITED"

// RateLimitPerUserAndIP membatasi permintaan per user (setelah Authenticated) dan per IP. Setiap
// permintaan dihitung. Penyimpanan di memori: untuk banyak instance perlu penyimpanan bersama.
func RateLimitPerUserAndIP(name string, perUser, perIP *ratelimit.Limiter) fiber.Handler {
	return func(c *fiber.Ctx) error {
		keys := []struct {
			l   *ratelimit.Limiter
			key string
		}{{perIP, name + ":ip:" + c.IP()}}
		if id, ok := CurrentUser(c); ok {
			keys = append(keys, struct {
				l   *ratelimit.Limiter
				key string
			}{perUser, name + ":user:" + id.UserID.String()})
		}
		for _, k := range keys {
			if k.l.Exceeded(k.key) {
				return apperror.Coded(CodeRateLimited, http.StatusTooManyRequests, "Terlalu banyak permintaan, coba lagi dalam satu menit")
			}
		}
		for _, k := range keys {
			k.l.Hit(k.key)
		}
		return c.Next()
	}
}
