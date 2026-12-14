package middleware

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeVerifier struct{ id identity.Identity }

func (f fakeVerifier) VerifyAccessToken(string) (identity.Identity, error) { return f.id, nil }

type fakeRoles struct{}

func (fakeRoles) ActiveRoleCode(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return identity.RoleSchoolAdmin, nil
}

type recordedEntry struct {
	entry audit.Entry
	meta  audit.Meta
}

type fakeRecorder struct {
	entries []recordedEntry
	err     error
}

func (f *fakeRecorder) Record(ctx context.Context, e audit.Entry) error {
	if f.err != nil {
		return f.err
	}
	m, _ := audit.MetaFrom(ctx)
	f.entries = append(f.entries, recordedEntry{entry: e, meta: m})
	return nil
}

type fakeSessions map[uuid.UUID]bool

func (f fakeSessions) Ended(_ context.Context, id uuid.UUID) (bool, error) { return f[id], nil }

func TestGuardImpersonation(t *testing.T) {
	school, platformUser, session := uuid.New(), uuid.New(), uuid.New()
	imp := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleID: uuid.New(),
		ImpersonatorID: &platformUser, ImpersonationID: &session}

	type result struct {
		status  int
		code    string
		handled bool
	}
	run := func(g *Guard, id identity.Identity, method, path string, extra ...fiber.Handler) result {
		var out result
		app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
			ae, ok := apperror.As(err)
			require.True(t, ok, err)
			return c.Status(ae.HTTPStatus()).SendString(string(ae.Code))
		}})
		handlers := append([]fiber.Handler{g.Authenticated()}, extra...)
		handlers = append(handlers, func(c *fiber.Ctx) error {
			out.handled = true
			// Data audit tersedia di context service.
			m, ok := audit.MetaFrom(c.UserContext())
			require.True(t, ok)
			assert.Equal(t, id.UserID, *m.ActorUserID)
			assert.Equal(t, id.ImpersonatorID, m.ImpersonatorID)
			return c.SendString("ok")
		})
		app.Add(method, path, handlers...)
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer x")
		req.Header.Set("User-Agent", "uji/1.0")
		res, err := app.Test(req)
		require.NoError(t, err)
		buf := make([]byte, 64)
		n, _ := res.Body.Read(buf)
		out.status, out.code = res.StatusCode, string(buf[:n])
		return out
	}
	newGuard := func(id identity.Identity, rec *fakeRecorder, sessions fakeSessions) *Guard {
		g := NewGuard(fakeVerifier{id: id}, fakeRoles{}, nil)
		g.UseAudit(rec, sessions)
		return g
	}

	rec := &fakeRecorder{}
	g := newGuard(imp, rec, fakeSessions{})

	r := run(g, imp, fiber.MethodGet, "/api/v1/students")
	assert.Equal(t, 200, r.status)
	assert.Empty(t, rec.entries, "baca tidak dicatat")

	r = run(g, imp, fiber.MethodPost, "/api/v1/students")
	assert.Equal(t, 200, r.status)
	require.Len(t, rec.entries, 1, "tulis dicatat")
	e := rec.entries[0]
	assert.Equal(t, AuditActionImpRequest, e.entry.Action)
	assert.Equal(t, session.String(), e.entry.EntityID)
	assert.Equal(t, &school, e.entry.SchoolID)
	assert.Equal(t, platformUser, *e.meta.ImpersonatorID)
	assert.Equal(t, "uji/1.0", e.meta.UserAgent)
	assert.Equal(t, map[string]any{"method": "POST", "path": "/api/v1/students"}, e.entry.Changes)

	for _, path := range []string{"/api/v1/platform/invoices/x/mark-paid", "/api/v1/platform/plans"} {
		r = run(g, imp, fiber.MethodPost, path)
		assert.Equal(t, 403, r.status, path)
		assert.Equal(t, string(apperror.CodeImpersonationForbidden), r.code)
		assert.False(t, r.handled)
	}
	r = run(g, imp, fiber.MethodGet, "/api/v1/platform/schools")
	assert.Equal(t, 403, r.status, "baca resource platform juga ditolak")
	r = run(g, imp, fiber.MethodPost, "/api/v1/platform/impersonate/stop")
	assert.Equal(t, 200, r.status, "stop sesi sendiri boleh")
	assert.Len(t, rec.entries, 1, "stop dicatat oleh service, bukan sebagai request")

	r = run(g, imp, fiber.MethodPost, "/api/v1/auth/change-password", g.NotImpersonated())
	assert.Equal(t, 403, r.status)
	assert.Equal(t, string(apperror.CodeImpersonationForbidden), r.code)
	assert.False(t, r.handled)

	// Sesi yang dihentikan ditolak walau token belum kedaluwarsa.
	ended := newGuard(imp, &fakeRecorder{}, fakeSessions{session: true})
	r = run(ended, imp, fiber.MethodGet, "/api/v1/students")
	assert.Equal(t, 401, r.status)

	// Audit gagal → tulis tidak dijalankan (fail-closed).
	failing := newGuard(imp, &fakeRecorder{err: errors.New("db mati")}, fakeSessions{})
	r = run(failing, imp, fiber.MethodPut, "/api/v1/students/1")
	assert.Equal(t, 500, r.status)
	assert.False(t, r.handled)

	// Login biasa tidak terpengaruh.
	plain := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleID: uuid.New()}
	rec = &fakeRecorder{}
	g = newGuard(plain, rec, fakeSessions{})
	assert.Equal(t, 200, run(g, plain, fiber.MethodPost, "/api/v1/students").status)
	assert.Equal(t, 200, run(g, plain, fiber.MethodPost, "/api/v1/auth/change-password", g.NotImpersonated()).status)
	assert.Empty(t, rec.entries)
}

func TestGuardAuthenticatedIsIdempotent(t *testing.T) {
	school, platformUser, session := uuid.New(), uuid.New(), uuid.New()
	imp := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleID: uuid.New(),
		ImpersonatorID: &platformUser, ImpersonationID: &session}
	rec := &fakeRecorder{}
	g := NewGuard(fakeVerifier{id: imp}, fakeRoles{}, nil)
	g.UseAudit(rec, fakeSessions{})
	app := fiber.New()
	// Dua group dengan prefix sama dari modul berbeda: Authenticated berjalan dua kali.
	app.Group("/g", g.Authenticated())
	app.Group("/g", g.Authenticated()).Post("/x", func(c *fiber.Ctx) error { return c.SendString("ok") })
	req := httptest.NewRequest(fiber.MethodPost, "/g/x", nil)
	req.Header.Set("Authorization", "Bearer x")
	res, err := app.Test(req)
	require.NoError(t, err)
	assert.Equal(t, 200, res.StatusCode)
	assert.Len(t, rec.entries, 1, "tulis dicatat sekali")
}

func TestPathHelpers(t *testing.T) {
	assert.True(t, IsPlatformPath("/api/v1/platform/plans"))
	assert.True(t, IsPlatformPath("/api/v1/platform"))
	assert.False(t, IsPlatformPath("/api/v1/platforms"))
	assert.False(t, IsPlatformPath("/api/v1/billing/invoices"))
	assert.True(t, IsWriteMethod(fiber.MethodPatch))
	assert.False(t, IsWriteMethod(fiber.MethodGet))
	assert.False(t, IsWriteMethod(fiber.MethodHead))
}
