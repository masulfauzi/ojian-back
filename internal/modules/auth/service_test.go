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

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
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

func (f *fakeUsers) FindByUsername(_ context.Context, username string) (*Account, error) {
	return f.find(func(a *Account) bool { return a.Username == username })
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

// fakeRegistrar mensimulasikan pembuatan sekolah + admin; admin baru ditambahkan ke fakeUsers.
type fakeRegistrar struct {
	users      *fakeUsers
	schools    fakeSchools
	registered map[string]bool
	err        error
	adminRole  AccountRole
}

func (r *fakeRegistrar) NPSNRegistered(_ context.Context, npsn string) (bool, error) {
	return r.registered[npsn], nil
}

func (r *fakeRegistrar) RegisterSchool(_ context.Context, req RegisterSchoolRequest) (uuid.UUID, error) {
	if r.err != nil {
		return uuid.Nil, r.err
	}
	sc := &School{ID: uuid.New(), Code: req.NPSN, Name: req.SchoolName, IsActive: true}
	r.schools[sc.ID] = sc
	hash, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.MinCost)
	email := req.AdminEmail
	acc := &Account{ID: uuid.New(), SchoolID: &sc.ID, Name: req.AdminName, Username: req.AdminUsername,
		Email: &email, PasswordHash: string(hash), IsActive: true}
	r.users.accounts[acc.ID] = acc
	r.users.roles[acc.ID] = []AccountRole{r.adminRole}
	r.registered[req.NPSN] = true
	return acc.ID, nil
}

// ---- fixture ----

type fixture struct {
	svc       *Service
	tokens    *TokenManager
	users     *fakeUsers
	registrar *fakeRegistrar
	schools   fakeSchools
	school    *School
	teacher   *Account
	roleT     AccountRole // teacher (default)
	roleWK    AccountRole // wali_kelas
	password  string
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
	f.registrar = &fakeRegistrar{users: f.users, schools: f.schools, registered: map[string]bool{"20100001": true},
		adminRole: AccountRole{ID: uuid.New(), Code: identity.RoleSchoolAdmin, Name: "Admin Sekolah", IsDefault: true, IsActive: true}}
	f.svc = NewService(f.users, f.schools, fakeAccess{}, f.registrar, nil, f.tokens, bcrypt.MinCost)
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

func TestLogin_ByGlobalUsernameWithoutSchoolCode(t *testing.T) {
	f := newFixture(t)
	res, err := f.svc.Login(context.Background(), LoginRequest{Login: " guru01 ", Password: f.password})
	require.NoError(t, err)
	assert.Equal(t, f.teacher.ID, res.User.ID)

	// Siswa login dengan NISN (username global).
	hash, _ := bcrypt.GenerateFromPassword([]byte(f.password), bcrypt.MinCost)
	student := &Account{ID: uuid.New(), SchoolID: &f.school.ID, Username: "0012345678", PasswordHash: string(hash), IsActive: true}
	studentRole := AccountRole{ID: uuid.New(), Code: identity.RoleStudent, IsDefault: true, IsActive: true}
	f.users.accounts[student.ID] = student
	f.users.roles[student.ID] = []AccountRole{studentRole}
	res, err = f.svc.Login(context.Background(), LoginRequest{Login: "0012345678", Password: f.password})
	require.NoError(t, err)
	assert.Equal(t, identity.RoleStudent, res.ActiveRole.Code)

	_, err = f.svc.Login(context.Background(), LoginRequest{Login: "9999999999", Password: f.password})
	appErr := requireCode(t, err, apperror.CodeUnauthorized)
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

// ---- registrasi sekolah ----

func validRegistration() RegisterSchoolRequest {
	return RegisterSchoolRequest{
		NPSN: "20100002", SchoolName: "SMA Negeri 2", EducationLevel: "SMA",
		AdminName: "Admin SMAN 2", AdminUsername: "admin.sman2", AdminEmail: "admin@sman2.sch.id", Password: "rahasia123",
	}
}

func TestCheckNPSN(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	res, err := f.svc.CheckNPSN(ctx, "20100001")
	require.NoError(t, err)
	assert.True(t, res.Registered)

	res, err = f.svc.CheckNPSN(ctx, " 20100002 ")
	require.NoError(t, err)
	assert.False(t, res.Registered)
	assert.Equal(t, "20100002", res.NPSN)

	_, err = f.svc.CheckNPSN(ctx, "123")
	requireCode(t, err, apperror.CodeValidation)
}

func TestRegisterSchool_LogsInAsSchoolAdmin(t *testing.T) {
	f := newFixture(t)
	res, err := f.svc.RegisterSchool(context.Background(), validRegistration())
	require.NoError(t, err)
	assert.Equal(t, identity.RoleSchoolAdmin, res.ActiveRole.Code)
	require.NotNil(t, res.User.School)
	assert.Equal(t, "20100002", res.User.School.Code)
	assert.NotNil(t, res.User.LastLoginAt)

	id, err := f.tokens.VerifyAccessToken(res.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, res.User.ID, id.UserID)
	assert.Equal(t, res.User.School.ID, *id.SchoolID)
}

func TestRegisterSchool_NPSNOnlyOnce(t *testing.T) {
	f := newFixture(t)
	req := validRegistration()
	req.NPSN = "20100001" // sudah terdaftar
	_, err := f.svc.RegisterSchool(context.Background(), req)
	requireCode(t, err, apperror.CodeConflict)

	// Pendaftaran kedua untuk NPSN yang sama juga ditolak.
	f = newFixture(t)
	_, err = f.svc.RegisterSchool(context.Background(), validRegistration())
	require.NoError(t, err)
	_, err = f.svc.RegisterSchool(context.Background(), validRegistration())
	requireCode(t, err, apperror.CodeConflict)
}

func TestRegisterSchool_PropagatesValidationFromRegistrar(t *testing.T) {
	f := newFixture(t)
	f.registrar.err = apperror.Conflict("Username sudah digunakan")
	_, err := f.svc.RegisterSchool(context.Background(), validRegistration())
	appErr := requireCode(t, err, apperror.CodeConflict)
	assert.Equal(t, "Username sudah digunakan", appErr.Message)
}

type treeAccess struct{ fakeAccess }

func (treeAccess) MenuTree(context.Context, uuid.UUID) ([]SidebarMenu, error) {
	return []SidebarMenu{
		{Code: "dashboard", Product: "core"},
		{Code: "attendance", Product: "learning", Children: []SidebarMenu{{Code: "my_attendance", Product: "learning"}}},
		{Code: "exam_events", Product: "exam"},
	}, nil
}

type fakeProducts map[string]bool

func (f fakeProducts) IsActive(_ context.Context, _ uuid.UUID, p string) (bool, error) {
	if p == "core" || p == "exam" {
		return true, nil
	}
	return f[p], nil
}

func TestMenusLocked(t *testing.T) {
	school := uuid.New()
	svc := NewService(nil, nil, treeAccess{}, nil, fakeProducts{"learning": false}, nil, bcrypt.MinCost)
	ctx := context.Background()

	menus, err := svc.Menus(ctx, identity.Identity{UserID: uuid.New(), SchoolID: &school})
	require.NoError(t, err)
	assert.False(t, menus[0].Locked, "core")
	assert.True(t, menus[1].Locked, "learning tidak aktif")
	assert.True(t, menus[1].Children[0].Locked)
	assert.False(t, menus[2].Locked, "ujian dikunci per event, bukan per menu")

	menus, err = svc.Menus(ctx, identity.Identity{UserID: uuid.New()})
	require.NoError(t, err)
	assert.False(t, menus[1].Locked, "pengguna platform tidak dikunci")
}
