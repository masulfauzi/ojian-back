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

// Entitas dan aksi audit sesi impersonasi. entity_id = ID sesi (jti token impersonasi), sehingga
// semua jejak satu sesi (mulai, setiap request tulis, berhenti) bisa ditelusuri bersama.
const (
	AuditEntityImpersonation = "impersonation"
	AuditActionImpStart      = "impersonation.start"
	AuditActionImpRequest    = "impersonation.request"
	AuditActionImpStop       = "impersonation.stop"
)

// impersonationStopSuffix adalah satu-satunya route platform yang boleh dipanggil dengan token
// impersonasi (menghentikan sesinya sendiri).
const impersonationStopSuffix = "/platform/impersonate/stop"

// ImpersonationSessions memeriksa apakah sesi impersonasi sudah dihentikan sebelum token kedaluwarsa.
type ImpersonationSessions interface {
	Ended(ctx context.Context, sessionID uuid.UUID) (bool, error)
}

// UseAudit memasang pencatat audit dan pemeriksa sesi impersonasi (dirakit setelah guard).
func (g *Guard) UseAudit(rec audit.Recorder, sessions ImpersonationSessions) {
	g.audit = audit.OrNop(rec)
	g.sessions = sessions
}

// NotImpersonated menolak request selama impersonasi (mis. ganti password, ganti role yang
// menerbitkan refresh token). Pasang setelah Authenticated.
func (g *Guard) NotImpersonated() fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := MustCurrentUser(c)
		if err != nil {
			return err
		}
		if id.IsImpersonated() {
			return apperror.ImpersonationForbidden("Aksi ini tidak dapat dilakukan selama impersonasi")
		}
		return c.Next()
	}
}

func auditMeta(c *fiber.Ctx, id identity.Identity) audit.Meta {
	uid := id.UserID
	return audit.Meta{ActorUserID: &uid, ActorRole: id.RoleCode, ImpersonatorID: id.ImpersonatorID,
		IP: c.IP(), UserAgent: c.Get(fiber.HeaderUserAgent), RequestID: RequestID(c)}
}

// impersonated menegakkan aturan token impersonasi lalu meneruskan request. Request tulis dicatat
// SEBELUM handler berjalan (fail-closed): bila audit gagal, perubahan tidak dijalankan.
func (g *Guard) impersonated(c *fiber.Ctx, id identity.Identity) error {
	if id.ImpersonationID == nil {
		return apperror.Unauthorized("Token impersonasi tidak valid")
	}
	if g.sessions != nil {
		ended, err := g.sessions.Ended(c.UserContext(), *id.ImpersonationID)
		if err != nil {
			return apperror.Internal(err)
		}
		if ended {
			return apperror.Unauthorized("Sesi impersonasi sudah dihentikan")
		}
	}
	path := c.Path()
	if IsPlatformPath(path) && !strings.HasSuffix(path, impersonationStopSuffix) {
		return apperror.ImpersonationForbidden("Resource platform tidak dapat diakses selama impersonasi")
	}
	if IsWriteMethod(c.Method()) && !strings.HasSuffix(path, impersonationStopSuffix) {
		if err := g.audit.Record(c.UserContext(), audit.Entry{SchoolID: id.SchoolID, Action: AuditActionImpRequest,
			EntityType: AuditEntityImpersonation, EntityID: id.ImpersonationID.String(),
			Changes: map[string]any{"method": c.Method(), "path": path}}); err != nil {
			return apperror.Internal(err)
		}
	}
	return c.Next()
}

// IsWriteMethod: method yang mengubah data (dicatat saat impersonasi).
func IsWriteMethod(method string) bool {
	switch method {
	case fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete:
		return true
	}
	return false
}

// IsPlatformPath bernilai true untuk route konsol platform (/api/v1/platform/...).
func IsPlatformPath(path string) bool {
	for _, seg := range strings.Split(strings.Trim(path, "/"), "/") {
		if seg == "platform" {
			return true
		}
	}
	return false
}
