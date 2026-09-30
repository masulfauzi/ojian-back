package middleware

import (
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

// Identity adalah identitas user yang sudah terautentikasi.
type Identity struct {
	UserID uuid.UUID
	Role   string
}

// AccessTokenVerifier memverifikasi access token (bukan refresh token) dan mengembalikan identitasnya.
// Diimplementasikan oleh modul auth; middleware tidak mengenal detail JWT.
type AccessTokenVerifier interface {
	VerifyAccessToken(token string) (Identity, error)
}

// identityKey adalah tipe privat agar key c.Locals tidak bertabrakan dengan paket lain.
type identityKey struct{}

// Authenticated mewajibkan header `Authorization: Bearer <access token>` yang valid.
func Authenticated(verifier AccessTokenVerifier) fiber.Handler {
	return func(c *fiber.Ctx) error {
		header := c.Get(fiber.HeaderAuthorization)
		scheme, token, found := strings.Cut(header, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
			return apperror.Unauthorized("Token tidak ditemukan")
		}
		identity, err := verifier.VerifyAccessToken(strings.TrimSpace(token))
		if err != nil {
			return apperror.Unauthorized("Token tidak valid atau sudah kedaluwarsa")
		}
		c.Locals(identityKey{}, identity)
		return c.Next()
	}
}

// RequireRole menolak (403) user yang role-nya tidak ada di daftar. Pasang setelah Authenticated.
func RequireRole(roles ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		identity, ok := CurrentUser(c)
		if !ok {
			return apperror.Unauthorized("Tidak terautentikasi")
		}
		if !slices.Contains(roles, identity.Role) {
			return apperror.Forbidden("Anda tidak memiliki akses ke resource ini")
		}
		return c.Next()
	}
}

// CurrentUser mengambil identitas user yang disimpan oleh Authenticated.
func CurrentUser(c *fiber.Ctx) (Identity, bool) {
	identity, ok := c.Locals(identityKey{}).(Identity)
	return identity, ok
}

// MustCurrentUser seperti CurrentUser tetapi mengembalikan error 401 bila identitas tidak ada.
func MustCurrentUser(c *fiber.Ctx) (Identity, error) {
	identity, ok := CurrentUser(c)
	if !ok {
		return Identity{}, apperror.Unauthorized("Tidak terautentikasi")
	}
	return identity, nil
}
