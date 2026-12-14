package middleware

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeProducts map[string]bool

func (f fakeProducts) IsActive(_ context.Context, _ uuid.UUID, p string) (bool, error) {
	return f[p], nil
}

func TestGuardProduct(t *testing.T) {
	school := uuid.New()
	g := &Guard{}
	g.UseProducts(fakeProducts{"learning": false, "admin": true})

	run := func(id identity.Identity, method, prod string) (int, string) {
		app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
			ae, ok := apperror.As(err)
			require.True(t, ok)
			return c.Status(ae.HTTPStatus()).SendString(string(ae.Code))
		}})
		app.Use(func(c *fiber.Ctx) error {
			c.Locals(identityKey{}, id)
			return c.Next()
		})
		app.All("/x", g.Product(prod), func(c *fiber.Ctx) error { return c.SendString("ok") })
		res, err := app.Test(httptest.NewRequest(method, "/x", nil))
		require.NoError(t, err)
		buf := make([]byte, 64)
		n, _ := res.Body.Read(buf)
		return res.StatusCode, string(buf[:n])
	}

	schoolUser := identity.Identity{UserID: uuid.New(), SchoolID: &school}
	platform := identity.Identity{UserID: uuid.New()}

	code, _ := run(schoolUser, fiber.MethodGet, "learning")
	assert.Equal(t, 200, code, "baca tetap boleh")
	code, body := run(schoolUser, fiber.MethodPost, "learning")
	assert.Equal(t, 403, code)
	assert.Equal(t, string(apperror.CodeProductInactive), body)
	code, _ = run(schoolUser, fiber.MethodDelete, "learning")
	assert.Equal(t, 403, code)
	code, _ = run(schoolUser, fiber.MethodPut, "admin")
	assert.Equal(t, 200, code, "produk aktif")
	code, _ = run(platform, fiber.MethodPost, "learning")
	assert.Equal(t, 200, code, "pengguna platform dikecualikan")

	// Route pratinjau (POST hanya membaca) ditandai ReadOnlyPaths.
	preview := func(path string) int {
		app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
			ae, _ := apperror.As(err)
			return c.Status(ae.HTTPStatus()).SendString(string(ae.Code))
		}})
		app.Use(func(c *fiber.Ctx) error {
			c.Locals(identityKey{}, schoolUser)
			return c.Next()
		})
		grp := app.Group("/s", g.Product("learning", ReadOnlyPaths("/generate/preview/")))
		grp.Post("/*", func(c *fiber.Ctx) error { return c.SendString("ok") })
		res, err := app.Test(httptest.NewRequest(fiber.MethodPost, path, nil))
		require.NoError(t, err)
		return res.StatusCode
	}
	assert.Equal(t, 200, preview("/s/generate/preview"))
	assert.Equal(t, 200, preview("/s/me/generate/preview/"))
	assert.Equal(t, 403, preview("/s/generate"))
	assert.Equal(t, 403, preview("/s/generate/preview/x"))

	// Tanpa ProductChecker: gagal tertutup.
	g.products = nil
	code, _ = run(schoolUser, fiber.MethodPost, "learning")
	assert.Equal(t, 500, code)
}
