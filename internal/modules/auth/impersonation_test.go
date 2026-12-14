package auth

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type memRecorder struct{ entries []audit.Entry }

func (m *memRecorder) Record(_ context.Context, e audit.Entry) error {
	m.entries = append(m.entries, e)
	return nil
}

type memSessions struct {
	rec *memRecorder
}

// Session membangun sesi dari entri yang sudah dicatat (meniru modul auditlog).
func (m memSessions) Session(_ context.Context, id uuid.UUID) (*ImpersonationSession, error) {
	var s *ImpersonationSession
	for _, e := range m.rec.entries {
		if e.EntityID != id.String() {
			continue
		}
		switch e.Action {
		case "impersonation.start":
			ch := e.Changes.(map[string]any)
			s = &ImpersonationSession{ID: id, SchoolID: *e.SchoolID, UserID: ch["user_id"].(uuid.UUID)}
		case "impersonation.stop":
			if s != nil {
				s.Ended = true
			}
		}
	}
	if s == nil {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

type impFixture struct {
	*fixture
	rec      *memRecorder
	admin    *Account
	roleSA   AccountRole
	platform identity.Identity
}

func newImpFixture(t *testing.T) *impFixture {
	f := &impFixture{fixture: newFixture(t), rec: &memRecorder{}}
	f.admin = &Account{ID: uuid.New(), SchoolID: &f.school.ID, Name: "Admin", Username: "admin01", IsActive: true}
	f.roleSA = AccountRole{ID: uuid.New(), Code: identity.RoleSchoolAdmin, Name: "Admin Sekolah", IsActive: true}
	f.users.accounts[f.admin.ID] = f.admin
	f.users.roles[f.admin.ID] = []AccountRole{f.roleT, f.roleSA}
	f.svc.UseAudit(f.rec, memSessions{rec: f.rec}, 0)
	f.platform = identity.Identity{UserID: uuid.New(), RoleID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	return f
}

func TestImpersonate_IssuesShortLivedAccessTokenWithImpClaim(t *testing.T) {
	f := newImpFixture(t)
	res, err := f.svc.Impersonate(context.Background(), f.platform, ImpersonateRequest{
		SchoolID: f.school.ID, UserID: f.admin.ID, Reason: "Bantu atur jadwal"})
	require.NoError(t, err)
	assert.Equal(t, f.roleSA.ID, res.Role.ID, "memakai role school_admin walau bukan default")
	assert.WithinDuration(t, time.Now().Add(DefaultImpersonationTTL), res.AccessTokenExpiresAt, 5*time.Second)

	claims, err := f.tokens.Parse(res.AccessToken, TokenTypeAccess)
	require.NoError(t, err)
	assert.Equal(t, f.platform.UserID.String(), claims.Impersonator)
	assert.Equal(t, res.SessionID.String(), claims.ID)

	id, err := f.tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, f.admin.ID, id.UserID)
	assert.Equal(t, f.school.ID, *id.SchoolID)
	assert.True(t, id.IsImpersonated())
	assert.Equal(t, f.platform.UserID, *id.ImpersonatorID)
	assert.Equal(t, res.SessionID, *id.ImpersonationID)

	require.Len(t, f.rec.entries, 1)
	e := f.rec.entries[0]
	assert.Equal(t, "impersonation.start", e.Action)
	assert.Equal(t, res.SessionID.String(), e.EntityID)
	assert.Equal(t, f.school.ID, *e.SchoolID)
	assert.Equal(t, "Bantu atur jadwal", e.Changes.(map[string]any)["reason"])

	// Tidak ada refresh token: access token impersonasi tidak bisa dipakai untuk refresh.
	_, err = f.svc.Refresh(context.Background(), RefreshRequest{RefreshToken: res.AccessToken})
	requireCode(t, err, apperror.CodeUnauthorized)
}

func TestImpersonate_Rejections(t *testing.T) {
	f := newImpFixture(t)
	ctx := context.Background()
	req := ImpersonateRequest{SchoolID: f.school.ID, UserID: f.admin.ID, Reason: "Bantu atur jadwal"}

	_, err := f.svc.Impersonate(ctx, f.actor(f.roleT.ID), req)
	requireCode(t, err, apperror.CodeForbidden)

	notSuper := f.platform
	notSuper.RoleCode = "platform_support"
	_, err = f.svc.Impersonate(ctx, notSuper, req)
	requireCode(t, err, apperror.CodeForbidden)

	imp := f.actor(f.roleSA.ID)
	imp.ImpersonatorID = &f.platform.UserID
	_, err = f.svc.Impersonate(ctx, imp, req)
	requireCode(t, err, apperror.CodeImpersonationForbidden)

	_, err = f.svc.Impersonate(ctx, f.platform, ImpersonateRequest{SchoolID: f.school.ID, UserID: f.admin.ID, Reason: " ok "})
	requireCode(t, err, apperror.CodeValidation)

	_, err = f.svc.Impersonate(ctx, f.platform, ImpersonateRequest{SchoolID: f.school.ID, UserID: f.teacher.ID,
		Reason: "Bantu atur jadwal"})
	requireCode(t, err, apperror.CodeValidation) // guru bukan admin sekolah

	_, err = f.svc.Impersonate(ctx, f.platform, ImpersonateRequest{SchoolID: uuid.New(), UserID: f.admin.ID,
		Reason: "Bantu atur jadwal"})
	requireCode(t, err, apperror.CodeNotFound) // sekolah lain

	f.school.IsActive = false
	_, err = f.svc.Impersonate(ctx, f.platform, req)
	requireCode(t, err, apperror.CodeConflict)
	assert.Empty(t, f.rec.entries)
}

func TestImpersonatedSession_ForbiddenActions(t *testing.T) {
	f := newImpFixture(t)
	imp := f.actor(f.roleT.ID)
	imp.ImpersonatorID = &f.platform.UserID
	_, err := f.svc.SwitchRole(context.Background(), imp, SwitchRoleRequest{RoleID: f.roleWK.ID})
	requireCode(t, err, apperror.CodeImpersonationForbidden)
	err = f.svc.ChangePassword(context.Background(), imp, ChangePasswordRequest{OldPassword: f.password, NewPassword: "baru12345"})
	requireCode(t, err, apperror.CodeImpersonationForbidden)
	assert.Empty(t, f.users.passwordSets)
}

func TestStopImpersonation(t *testing.T) {
	f := newImpFixture(t)
	ctx := context.Background()
	res, err := f.svc.Impersonate(ctx, f.platform, ImpersonateRequest{SchoolID: f.school.ID, UserID: f.admin.ID,
		Reason: "Bantu atur jadwal"})
	require.NoError(t, err)
	id, err := f.tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)

	out, err := f.svc.StopImpersonation(ctx, id, StopImpersonationRequest{})
	require.NoError(t, err)
	assert.False(t, out.AlreadyEnded)
	assert.Equal(t, "impersonation.stop", f.rec.entries[1].Action)

	out, err = f.svc.StopImpersonation(ctx, f.platform, StopImpersonationRequest{SessionID: &res.SessionID})
	require.NoError(t, err)
	assert.True(t, out.AlreadyEnded, "idempoten")
	assert.Len(t, f.rec.entries, 2)

	_, err = f.svc.StopImpersonation(ctx, f.platform, StopImpersonationRequest{})
	requireCode(t, err, apperror.CodeValidation)
	missing := uuid.New()
	_, err = f.svc.StopImpersonation(ctx, f.platform, StopImpersonationRequest{SessionID: &missing})
	requireCode(t, err, apperror.CodeNotFound)
	_, err = f.svc.StopImpersonation(ctx, f.actor(f.roleT.ID), StopImpersonationRequest{SessionID: &res.SessionID})
	requireCode(t, err, apperror.CodeForbidden)
}

func TestParse_ImpersonationClaims(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	school := uuid.New()
	sign := func(c Claims) string {
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(testSecret))
		require.NoError(t, err)
		return s
	}
	base := func() Claims {
		return Claims{SchoolID: school.String(), RoleID: uuid.NewString(), Type: TokenTypeAccess,
			Impersonator: uuid.NewString(), RegisteredClaims: jwt.RegisteredClaims{Subject: uuid.NewString(),
				ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(time.Now()),
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}
	}
	_, err := tokens.VerifyAccessToken(sign(base()))
	require.NoError(t, err)

	refresh := base()
	refresh.Type = TokenTypeRefresh
	_, err = tokens.Parse(sign(refresh), TokenTypeRefresh)
	assert.ErrorIs(t, err, ErrInvalidToken, "refresh token impersonasi selalu ditolak")

	bad := base()
	bad.Impersonator = "bukan-uuid"
	_, err = tokens.VerifyAccessToken(sign(bad))
	assert.ErrorIs(t, err, ErrInvalidToken)

	noJTI := base()
	noJTI.ID = ""
	_, err = tokens.VerifyAccessToken(sign(noJTI))
	assert.ErrorIs(t, err, ErrInvalidToken)

	noSchool := base()
	noSchool.SchoolID = ""
	_, err = tokens.VerifyAccessToken(sign(noSchool))
	assert.ErrorIs(t, err, ErrInvalidToken)

	// Token biasa tidak membawa imp.
	plain, _, err := tokens.Generate(uuid.New(), &school, uuid.New(), TokenTypeAccess)
	require.NoError(t, err)
	id, err := tokens.VerifyAccessToken(plain)
	require.NoError(t, err)
	assert.False(t, id.IsImpersonated())
	assert.Nil(t, id.ImpersonationID)
}
