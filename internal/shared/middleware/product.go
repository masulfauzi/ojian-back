package middleware

import (
	"context"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

// ProductChecker memeriksa apakah produk berbayar aktif untuk sekolah (modul billing, lewat adapter).
type ProductChecker interface {
	IsActive(ctx context.Context, schoolID uuid.UUID, product string) (bool, error)
}

// UseProducts memasang pemeriksa produk untuk Product. Dipanggil saat perakitan di internal/app.
func (g *Guard) UseProducts(p ProductChecker) { g.products = p }

// productNames dipakai pada pesan error.
var productNames = map[string]string{"admin": "Administrasi", "learning": "Pembelajaran", "exam": "Ujian"}

// Product menegakkan langganan produk pada grup route: bila produk sekolah tidak aktif (belum
// berlangganan atau masa berlaku habis), permintaan tulis ditolak 403 PRODUCT_INACTIVE sedangkan
// baca (GET/HEAD/OPTIONS) tetap diizinkan — data tidak pernah hilang, hanya read-only. Pengguna
// platform dikecualikan. Pasang setelah Authenticated.
func (g *Guard) Product(product string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if isReadMethod(c.Method()) {
			return c.Next()
		}
		id, err := MustCurrentUser(c)
		if err != nil {
			return err
		}
		if id.IsPlatform() {
			return c.Next()
		}
		if g.products == nil {
			return apperror.Internal(errNoProductChecker)
		}
		ok, err := g.products.IsActive(c.UserContext(), *id.SchoolID, product)
		if err != nil {
			return apperror.Internal(err)
		}
		if !ok {
			name := productNames[product]
			if name == "" {
				name = product
			}
			return apperror.Coded(apperror.CodeProductInactive, http.StatusForbidden,
				"Produk "+name+" belum aktif atau masa langganan sudah habis; data hanya dapat dilihat. "+
					"Aktifkan lewat menu Langganan & Tagihan.")
		}
		return c.Next()
	}
}

func isReadMethod(m string) bool {
	return m == fiber.MethodGet || m == fiber.MethodHead || m == fiber.MethodOptions
}

type guardError string

func (e guardError) Error() string { return string(e) }

const errNoProductChecker = guardError("guard.Product dipakai tanpa ProductChecker (UseProducts)")
