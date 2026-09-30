package auth

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/identity"
)

const testSecret = "test-secret-yang-panjangnya-lebih-dari-32-karakter"

// ---- fakes (tanpa database) ----

type fakeUsers struct {
	accounts     map[uuid.UUID]*Account
	roles        map[uuid.UUID][]AccountRole
	passwordSets map[uuid.UUID]string
}

func (f *fakeUsers) find(match func(*Account) bool) (*Account, error) {
	for _, a := range f.accounts {
		if match(a) {
			cp := *a
			return &cp, nil
		}
	}
	return nil, ErrUserNotFound
}

func (f *fakeUsers) FindByEmail(_ context.Context, email string) (*Account, error) {
	return f.find(func(a *Account) bool { return a.Email != nil && *a.Email == email })
}

func (f *fakeUsers) FindByUsername(_ context.Context, schoolID *uuid.UUID, username string) (*Account, error) {
	return f.find(func(a *Account) bool {
		same := (a.SchoolID == nil && schoolID == nil) || (a.SchoolID != nil && schoolID != nil && *a.SchoolID == *schoolID)
		return same && a.Username == username
	})
}

func (f *fakeUsers) FindByID(_ context.Context, id uuid.UUID) (*Account, error) {
	return f.find(func(a *Account) bool { return a.ID == id })
}

func (f *fakeUsers) Roles(_ context.Context, id uuid.UUID) ([]AccountRole, error) {
	return f.roles[id], nil
}

func (f *fakeUsers) UpdatePassword(_ context.Context, id uuid.UUID, hash string) error {
	f.passwordSets[id] = hash
	return nil
}

func (f *fakeUsers) TouchLastLogin(context.Context, uuid.UUID, time.Time) error { return nil }

type fakeSchools map[uuid.UUID]*School

func (f fakeSchools) FindByCode(_ context.Context, code string) (*School, error) {
	for _, s := range f {
		if s.Code == code {
			return s, nil
		}
	}
	return nil, ErrSchoolNotFound
}

func (f fakeSchools) FindByID(_ context.Context, id uuid.UUID) (*School, error) {
	if s, ok := f[id]; ok {
		return s, nil
	}
	return nil, ErrSchoolNotFound
}

type fakeAccess struct{}

func (fakeAccess) MenuTree(context.Context, uuid.UUID) ([]SidebarMenu, error) { return nil, nil }

func (fakeAccess) Permissions(context.Context, uuid.UUID) (map[string]Permission, error) {
	return map[string]Permission{}, nil
}

// ---- fixture ----

type fixture struct {
	svc      *Service
	tokens   *TokenManager
	users    *fakeUsers
	schools  fakeSchools
	school   *School
	teacher  *Account
	roleT    AccountRole // teacher (default)
	roleWK   AccountRole // wali_kelas
	password string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{password: "rahasia123"}
	hash, err := bcrypt.GenerateFromPassword([]byte(f.password), bcrypt.MinCost)
	require.NoError(t, err)

	f.school = &School{ID: uuid.New(), Code: "sman1", Name: "SMAN 1", IsActive: true}
	f.schools = fakeSchools{f.school.ID: f.school}
	email := "guru@example.com"
	f.teacher = &Account{ID: uuid.New(), SchoolID: &f.school.ID, Name: "Guru", Username: "guru01",
		Email: &email, PasswordHash: string(hash), IsActive: true, MustChangePassword: true}
	f.roleT = AccountRole{ID: uuid.New(), Code: identity.RoleTeacher, Name: "Guru", IsDefault: true, IsActive: true}
	f.roleWK = AccountRole{ID: uuid.New(), Code: "wali_kelas", Name: "Wali Kelas", IsActive: true}
	f.users = &fakeUsers{
		accounts:     map[uuid.UUID]*Account{f.teacher.ID: f.teacher},
		roles:        map[uuid.UUID][]AccountRole{f.teacher.ID: {f.roleWK, f.roleT}},
		passwordSets: map[uuid.UUID]string{},
	}
	f.tokens = NewTokenManager(testSecret, 15*time.Minute, 24*time.Hour)
	f.svc = NewService(f.users, f.schools, fakeAccess{}, f.tokens, bcrypt.MinCost)
	return f
}

func (f *fixture) actor(roleID uuid.UUID) identity.Identity {
	return identity.Identity{UserID: f.teacher.ID, SchoolID: f.teacher.SchoolID, RoleID: roleID}
}

func requireCode(t *testing.T, err error, code apperror.Code) *apperror.Error {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	require.Equal(t, code, appErr.Code, appErr.Message)
	return appErr
}

// ---- login ----

func TestLogin_ByEmailStartsFromDefaultRole(t *testing.T) {
	f := newFixture(t)
	res, err := f.svc.Login(context.Background(), LoginRequest{Login: " GURU@example.com ", Password: f.password})
	require.NoError(t, err)
	assert.Equal(t, f.roleT.ID, res.ActiveRole.ID, "login selalu dimulai dari role default")
	assert.Len(t, res.Roles, 2)
	assert.True(t, res.User.MustChangePassword)
	require.NotNil(t, res.User.School)
	assert.Equal(t, "sman1", res.User.School.Code)

	id, err := f.tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, f.teacher.ID, id.UserID)
	assert.Equal(t, f.roleT.ID, id.RoleID)
	assert.Equal(t, f.school.ID, *id.SchoolID)
}

func TestLogin_ByUsernameAndSchoolCode(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Login(context.Background(), LoginRequest{Login: "guru01", SchoolCode: "SMAN1", Password: f.password})
	require.NoError(t, err)

	// Tanpa school_code username dicari di antara user platform → tidak ditemukan.
	_, err = f.svc.Login(context.Background(), LoginRequest{Login: "guru01", Password: f.password})
	appErr := requireCode(t, err, apperror.CodeUnauthorized)
	assert.Equal(t, msgInvalidCredentials, appErr.Message)

	// Kode sekolah tidak dikenal → pesan tetap generik.
	_, err = f.svc.Login(context.Background(), LoginRequest{Login: "guru01", SchoolCode: "entah", Password: f.password})
	appErr = requireCode(t, err, apperror.CodeUnauthorized)
	assert.Equal(t, msgInvalidCredentials, appErr.Message)
}

func TestLogin_WrongPasswordIsGeneric(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Login(context.Background(), LoginRequest{Login: "guru@example.com", Password: "salah12345"})
	appErr := requireCode(t, err, apperror.CodeUnauthorized)
	assert.Equal(t, msgInvalidCredentials, appErr.Message)
}

func TestLogin_RejectedStates(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	f.teacher.IsActive = false
	_, err := f.svc.Login(ctx, LoginRequest{Login: "guru@example.com", Password: f.password})
	requireCode(t, err, apperror.CodeUnauthorized)

	f = newFixture(t)
	f.school.IsActive = false
	_, err = f.svc.Login(ctx, LoginRequest{Login: "guru@example.com", Password: f.password})
	requireCode(t, err, apperror.CodeUnauthorized)

	f = newFixture(t)
	f.users.roles[f.teacher.ID] = nil
	_, err = f.svc.Login(ctx, LoginRequest{Login: "guru@example.com", Password: f.password})
	requireCode(t, err, apperror.CodeForbidden)

	// Role default nonaktif → role aktif lain dipakai.
	f = newFixture(t)
	f.users.roles[f.teacher.ID] = []AccountRole{{ID: f.roleT.ID, IsDefault: true}, f.roleWK}
	res, err := f.svc.Login(ctx, LoginRequest{Login: "guru@example.com", Password: f.password})
	require.NoError(t, err)
	assert.Equal(t, f.roleWK.ID, res.ActiveRole.ID)
}

// ---- refresh & switch role ----

func TestRefresh_KeepsActiveRoleWhileValid(t *testing.T) {
	f := newFixture(t)
	refresh, _, err := f.tokens.Generate(f.teacher.ID, f.teacher.SchoolID, f.roleWK.ID, TokenTypeRefresh)
	require.NoError(t, err)

	res, err := f.svc.Refresh(context.Background(), RefreshRequest{RefreshToken: refresh})
	require.NoError(t, err)
	assert.Equal(t, f.roleWK.ID, res.ActiveRole.ID)
	assert.False(t, res.RoleChanged)
}

func TestRefresh_FallsBackToDefaultWhenRoleRevoked(t *testing.T) {
	f := newFixture(t)
	refresh, _, err := f.tokens.Generate(f.teacher.ID, f.teacher.SchoolID, f.roleWK.ID, TokenTypeRefresh)
	require.NoError(t, err)
	f.users.roles[f.teacher.ID] = []AccountRole{f.roleT} // wali_kelas dicabut

	res, err := f.svc.Refresh(context.Background(), RefreshRequest{RefreshToken: refresh})
	require.NoError(t, err)
	assert.Equal(t, f.roleT.ID, res.ActiveRole.ID)
	assert.True(t, res.RoleChanged)
}

func TestRefresh_WithAccessTokenRejected(t *testing.T) {
	f := newFixture(t)
	access, _, err := f.tokens.Generate(f.teacher.ID, f.teacher.SchoolID, f.roleT.ID, TokenTypeAccess)
	require.NoError(t, err)
	_, err = f.svc.Refresh(context.Background(), RefreshRequest{RefreshToken: access})
	requireCode(t, err, apperror.CodeUnauthorized)
}

func TestRefresh_InactiveUserRejected(t *testing.T) {
	f := newFixture(t)
	refresh, _, err := f.tokens.Generate(f.teacher.ID, f.teacher.SchoolID, f.roleT.ID, TokenTypeRefresh)
	require.NoError(t, err)
	f.teacher.IsActive = false
	_, err = f.svc.Refresh(context.Background(), RefreshRequest{RefreshToken: refresh})
	requireCode(t, err, apperror.CodeUnauthorized)
}

func TestSwitchRole(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	res, err := f.svc.SwitchRole(ctx, f.actor(f.roleT.ID), SwitchRoleRequest{RoleID: f.roleWK.ID})
	require.NoError(t, err)
	assert.Equal(t, f.roleWK.ID, res.ActiveRole.ID)
	id, err := f.tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, f.roleWK.ID, id.RoleID)

	_, err = f.svc.SwitchRole(ctx, f.actor(f.roleT.ID), SwitchRoleRequest{RoleID: uuid.New()})
	requireCode(t, err, apperror.CodeForbidden)
}

func TestMe_RevokedActiveRole(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Me(context.Background(), f.actor(uuid.New()))
	requireCode(t, err, apperror.CodeRoleNotActive)
}

// ---- token ----

func TestVerifyAccessToken_RejectsRefreshToken(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	refresh, _, err := tokens.Generate(uuid.New(), nil, uuid.New(), TokenTypeRefresh)
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(refresh)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_RejectsOtherAlgorithmsAndBadClaims(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	claims := Claims{
		RoleID: uuid.NewString(),
		Type:   TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	}

	hs512, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(testSecret))
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(hs512)
	assert.ErrorIs(t, err, ErrInvalidToken)

	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(none)
	assert.ErrorIs(t, err, ErrInvalidToken)

	claims.RoleID = "bukan-uuid"
	badRID, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(badRID)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_RejectsExpiredAndWrongSecret(t *testing.T) {
	tokens := NewTokenManager(testSecret, time.Minute, time.Hour)
	tokens.now = func() time.Time { return time.Now().Add(-2 * time.Minute) }
	expired, _, err := tokens.Generate(uuid.New(), nil, uuid.New(), TokenTypeAccess)
	require.NoError(t, err)
	tokens.now = time.Now
	_, err = tokens.VerifyAccessToken(expired)
	assert.ErrorIs(t, err, ErrInvalidToken)

	other := NewTokenManager("secret-lain-yang-juga-panjangnya-lebih-dari-32", time.Minute, time.Hour)
	foreign, _, err := other.Generate(uuid.New(), nil, uuid.New(), TokenTypeAccess)
	require.NoError(t, err)
	_, err = tokens.VerifyAccessToken(foreign)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

// ---- change password ----

func TestChangePassword(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	err := f.svc.ChangePassword(ctx, f.actor(f.roleT.ID), ChangePasswordRequest{OldPassword: "salah12345", NewPassword: "baru123456"})
	requireCode(t, err, apperror.CodeBadRequest)
	assert.Empty(t, f.users.passwordSets)

	err = f.svc.ChangePassword(ctx, f.actor(f.roleT.ID), ChangePasswordRequest{OldPassword: f.password, NewPassword: f.password})
	requireCode(t, err, apperror.CodeValidation)

	require.NoError(t, f.svc.ChangePassword(ctx, f.actor(f.roleT.ID), ChangePasswordRequest{OldPassword: f.password, NewPassword: "baru123456"}))
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(f.users.passwordSets[f.teacher.ID]), []byte("baru123456")))
}
