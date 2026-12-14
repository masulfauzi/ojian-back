package middleware

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Action adalah jenis hak akses pada sebuah menu.
type Action string

const (
	ActionView   Action = "view"
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionDelete Action = "delete"
)

// AccessTokenVerifier memverifikasi access token (bukan refresh token). Identity yang dikembalikan
// belum berisi RoleCode; itu diisi setelah role aktif divalidasi.
type AccessTokenVerifier interface {
	VerifyAccessToken(token string) (identity.Identity, error)
}

// ActiveRoleChecker memastikan role aktif (rid) masih dimiliki user dan masih aktif,
// lalu mengembalikan kode role tersebut. Bila tidak valid, kembalikan apperror.RoleNotActive.
type ActiveRoleChecker interface {
	ActiveRoleCode(ctx context.Context, userID, roleID uuid.UUID) (string, error)
}

// PermissionChecker memeriksa hak akses sebuah role pada menu tertentu.
type PermissionChecker interface {
	HasPermission(ctx context.Context, roleID uuid.UUID, menuCode string, action Action) (bool, error)
}

// Guard menggabungkan autentikasi dan otorisasi berbasis menu. Dirakit di internal/app/modules.go
// lalu diberikan ke setiap modul.
type Guard struct {
	verifier AccessTokenVerifier
	roles    ActiveRoleChecker
	perms    PermissionChecker
	// products dipasang lewat UseProducts (modul billing dirakit setelah guard).
	products ProductChecker
	// audit dan sessions dipasang lewat UseAudit: pencatatan tulis saat impersonasi dan sesi
	// impersonasi yang sudah dihentikan.
	audit    audit.Recorder
	sessions ImpersonationSessions
}

func NewGuard(verifier AccessTokenVerifier, roles ActiveRoleChecker, perms PermissionChecker) *Guard {
	return &Guard{verifier: verifier, roles: roles, perms: perms, audit: audit.Nop{}}
}

// identityKey adalah tipe privat agar key c.Locals tidak bertabrakan dengan paket lain.
type identityKey struct{}

// Authenticated mewajibkan header `Authorization: Bearer <access token>` yang valid, lalu
// memvalidasi bahwa role aktif di token masih dimiliki user dan masih aktif. Data audit (pelaku,
// IP, request id) dipasang ke c.UserContext(). Untuk token impersonasi: sesi yang sudah dihentikan
// ditolak, resource platform ditolak, dan setiap request tulis dicatat di audit log.
//
// Aman dipasang berlapis (mis. group /platform milik beberapa modul): bila identitas sudah ada,
// middleware langsung meneruskan.
func (g *Guard) Authenticated() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if _, ok := CurrentUser(c); ok {
			return c.Next()
		}
		header := c.Get(fiber.HeaderAuthorization)
		scheme, token, found := strings.Cut(header, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
			return apperror.Unauthorized("Token tidak ditemukan")
		}
		id, err := g.verifier.VerifyAccessToken(strings.TrimSpace(token))
		if err != nil {
			return apperror.Unauthorized("Token tidak valid atau sudah kedaluwarsa")
		}
		code, err := g.roles.ActiveRoleCode(c.UserContext(), id.UserID, id.RoleID)
		if err != nil {
			return err
		}
		id.RoleCode = code
		c.Locals(identityKey{}, id)
		c.SetUserContext(audit.WithMeta(c.UserContext(), auditMeta(c, id)))
		if id.IsImpersonated() {
			return g.impersonated(c, id)
		}
		return c.Next()
	}
}

// Can mewajibkan role aktif punya hak `action` pada menu `menuCode`. Pasang setelah Authenticated.
func (g *Guard) Can(menuCode string, action Action) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := MustCurrentUser(c)
		if err != nil {
			return err
		}
		ok, err := g.perms.HasPermission(c.UserContext(), id.RoleID, menuCode, action)
		if err != nil {
			return apperror.Internal(err)
		}
		if !ok {
			return apperror.Forbidden("Anda tidak memiliki akses ke resource ini")
		}
		return c.Next()
	}
}

// CanAny mewajibkan role aktif punya hak `action` pada salah satu menu (mis. halaman milik siswa
// atau halaman admin). Service tetap memeriksa kepemilikan data.
func (g *Guard) CanAny(action Action, menuCodes ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := MustCurrentUser(c)
		if err != nil {
			return err
		}
		for _, menu := range menuCodes {
			ok, err := g.perms.HasPermission(c.UserContext(), id.RoleID, menu, action)
			if err != nil {
				return apperror.Internal(err)
			}
			if ok {
				return c.Next()
			}
		}
		return apperror.Forbidden("Anda tidak memiliki akses ke resource ini")
	}
}

// CanFunc seperti Can, tetapi menu dan aksi ditentukan dari request (mis. dari field purpose).
func (g *Guard) CanFunc(resolve func(c *fiber.Ctx) (menuCode string, action Action)) fiber.Handler {
	return func(c *fiber.Ctx) error {
		menu, action := resolve(c)
		return g.Can(menu, action)(c)
	}
}

// HasPermission dipakai lewat adapter oleh service yang aturan datanya bergantung pada hak akses
// role aktif (mis. wali kelas vs admin presensi).
func (g *Guard) HasPermission(ctx context.Context, roleID uuid.UUID, menuCode string, action Action) (bool, error) {
	return g.perms.HasPermission(ctx, roleID, menuCode, action)
}

// CurrentUser mengambil identitas user yang disimpan oleh Authenticated.
func CurrentUser(c *fiber.Ctx) (identity.Identity, bool) {
	id, ok := c.Locals(identityKey{}).(identity.Identity)
	return id, ok
}

// MustCurrentUser seperti CurrentUser tetapi mengembalikan error 401 bila identitas tidak ada.
func MustCurrentUser(c *fiber.Ctx) (identity.Identity, error) {
	id, ok := CurrentUser(c)
	if !ok {
		return identity.Identity{}, apperror.Unauthorized("Tidak terautentikasi")
	}
	return id, nil
}
