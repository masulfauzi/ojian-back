package user

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- fakes (tanpa database) ----

type fakeRepo struct {
	users map[uuid.UUID]*User
	roles map[uuid.UUID][]UserRole
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[uuid.UUID]*User{}, roles: map[uuid.UUID][]UserRole{}}
}

func (r *fakeRepo) add(u *User, roles ...UserRole) *User {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	r.users[u.ID] = u
	for i := range roles {
		roles[i].UserID = u.ID
	}
	r.roles[u.ID] = roles
	return u
}

func (r *fakeRepo) CreateWithRoles(_ context.Context, u *User, roles []UserRole) error {
	cp := *u
	r.add(&cp, roles...)
	u.ID = cp.ID
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (*User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *fakeRepo) FindByEmail(context.Context, string) (*User, error) { return nil, ErrNotFound }

func (r *fakeRepo) FindByUsername(context.Context, string) (*User, error) { return nil, ErrNotFound }

func (r *fakeRepo) EmailExists(_ context.Context, email string, excludeID uuid.UUID) (bool, error) {
	for _, u := range r.users {
		if u.Email != nil && *u.Email == email && u.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) UsernameExists(_ context.Context, username string, excludeID uuid.UUID) (bool, error) {
	for _, u := range r.users {
		if u.Username == username && u.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]User, int64, error) { return nil, 0, nil }

func (r *fakeRepo) UpdateWithRoles(_ context.Context, u *User, roles []UserRole) error {
	cp := *u
	r.add(&cp, roles...)
	return nil
}

func (r *fakeRepo) UpdatePassword(context.Context, uuid.UUID, string) error { return nil }

func (r *fakeRepo) TouchLastLogin(context.Context, uuid.UUID, time.Time) error { return nil }

func (r *fakeRepo) UpdateProfile(_ context.Context, u *User) error {
	cur := r.users[u.ID]
	cur.Name, cur.Username, cur.Email = u.Name, u.Username, u.Email
	return nil
}

func (r *fakeRepo) SetActive(_ context.Context, id uuid.UUID, active bool) error {
	r.users[id].IsActive = active
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.users, id)
	delete(r.roles, id)
	return nil
}

func (r *fakeRepo) RolesOf(_ context.Context, ids []uuid.UUID) ([]UserRole, error) {
	var out []UserRole
	for _, id := range ids {
		out = append(out, r.roles[id]...)
	}
	return out, nil
}

func (r *fakeRepo) CountBySchool(context.Context, uuid.UUID) (int64, error) { return 0, nil }

func (r *fakeRepo) CountActiveUsersWithRole(_ context.Context, roleID uuid.UUID) (int64, error) {
	var n int64
	for id, u := range r.users {
		for _, ur := range r.roles[id] {
			if u.IsActive && ur.RoleID == roleID {
				n++
			}
		}
	}
	return n, nil
}

type fakeRoles struct{ roles map[uuid.UUID]RoleRef }

func (f fakeRoles) FindRoles(_ context.Context, ids []uuid.UUID) ([]RoleRef, error) {
	var out []RoleRef
	for _, id := range ids {
		if r, ok := f.roles[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f fakeRoles) FindSystemRole(_ context.Context, code string) (*RoleRef, error) {
	for _, r := range f.roles {
		if r.Code == code && r.SchoolID == nil {
			return &r, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) ActiveWithRole(_ context.Context, schoolID, roleID uuid.UUID) ([]TeacherOption, error) {
	out := []TeacherOption{}
	for id, u := range r.users {
		for _, ur := range r.roles[id] {
			if ur.RoleID == roleID && u.IsActive && u.SchoolID != nil && *u.SchoolID == schoolID {
				out = append(out, TeacherOption{ID: id, Name: u.Name, Username: u.Username})
			}
		}
	}
	return out, nil
}

type fakeSchools struct{}

func (fakeSchools) SchoolExists(context.Context, uuid.UUID) (bool, error) { return true, nil }

// ---- fixture ----

type fixture struct {
	svc                           *Service
	repo                          *fakeRepo
	school, otherSchool           uuid.UUID
	superAdmin, schoolAdmin       RoleRef
	teacher, student, otherCustom RoleRef
	customRole                    RoleRef
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), school: uuid.New(), otherSchool: uuid.New()}
	sys := func(code string) RoleRef { return RoleRef{ID: uuid.New(), Code: code, Name: code, IsActive: true} }
	f.superAdmin = sys(identity.RoleSuperAdmin)
	f.schoolAdmin = sys(identity.RoleSchoolAdmin)
	f.teacher = sys(identity.RoleTeacher)
	f.student = sys(identity.RoleStudent)
	f.customRole = RoleRef{ID: uuid.New(), SchoolID: &f.school, Code: "wali_kelas", IsActive: true}
	f.otherCustom = RoleRef{ID: uuid.New(), SchoolID: &f.otherSchool, Code: "piket", IsActive: true}
	roles := map[uuid.UUID]RoleRef{}
	for _, r := range []RoleRef{f.superAdmin, f.schoolAdmin, f.teacher, f.student, f.customRole, f.otherCustom} {
		roles[r.ID] = r
	}
	f.svc = NewService(f.repo, fakeRoles{roles: roles}, fakeSchools{}, bcrypt.MinCost)
	return f
}

func (f *fixture) superAdminActor() identity.Identity {
	return identity.Identity{UserID: uuid.New(), RoleID: f.superAdmin.ID, RoleCode: identity.RoleSuperAdmin}
}

func (f *fixture) schoolAdminActor() identity.Identity {
	return identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleID: f.schoolAdmin.ID, RoleCode: identity.RoleSchoolAdmin}
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

// ---- tests ----

func TestCreate_FirstRoleBecomesDefaultAndMustChangePassword(t *testing.T) {
	f := newFixture()
	res, err := f.svc.Create(context.Background(), f.schoolAdminActor(), CreateUserRequest{
		Name: "Bu Guru", Username: "guru01", Email: " Guru@Example.COM ", Password: "rahasia123",
		RoleIDs: []uuid.UUID{f.teacher.ID, f.customRole.ID},
	})
	require.NoError(t, err)
	assert.Equal(t, f.school, *res.SchoolID, "admin sekolah selalu membuat user di sekolahnya")
	assert.Equal(t, "guru@example.com", *res.Email)
	assert.True(t, res.MustChangePassword)
	require.Len(t, res.Roles, 2)
	assert.True(t, res.Roles[0].IsDefault)
	assert.False(t, res.Roles[1].IsDefault)
}

func TestCreate_RoleScopeRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	base := func(school *uuid.UUID, roles ...uuid.UUID) CreateUserRequest {
		return CreateUserRequest{SchoolID: school, Name: "User", Username: "user01", Email: "user01@example.com", Password: "rahasia123", RoleIDs: roles}
	}

	_, err := f.svc.Create(ctx, f.schoolAdminActor(), base(nil, f.otherCustom.ID))
	requireCode(t, err, apperror.CodeValidation) // role kustom sekolah lain

	_, err = f.svc.Create(ctx, f.schoolAdminActor(), base(nil, f.superAdmin.ID))
	requireCode(t, err, apperror.CodeForbidden) // super_admin hanya oleh super_admin

	_, err = f.svc.Create(ctx, f.superAdminActor(), base(&f.school, f.superAdmin.ID))
	requireCode(t, err, apperror.CodeValidation) // super_admin tidak boleh punya sekolah

	_, err = f.svc.Create(ctx, f.superAdminActor(), base(nil, f.teacher.ID))
	requireCode(t, err, apperror.CodeValidation) // user platform hanya super_admin

	_, err = f.svc.Create(ctx, f.schoolAdminActor(), base(&f.otherSchool, f.teacher.ID))
	requireCode(t, err, apperror.CodeForbidden) // admin sekolah tidak boleh ke sekolah lain

	res, err := f.svc.Create(ctx, f.superAdminActor(), base(nil, f.superAdmin.ID))
	require.NoError(t, err)
	assert.Nil(t, res.SchoolID)
}

func TestCreate_UsernameAndEmailAreGloballyUnique(t *testing.T) {
	f := newFixture()
	email := "budi@example.com"
	// Siswa di sekolah LAIN dengan NISN yang sama tetap bentrok karena username global.
	f.repo.add(&User{SchoolID: &f.otherSchool, Username: "0012345678", Email: &email, IsActive: true})

	_, err := f.svc.Create(context.Background(), f.schoolAdminActor(), CreateUserRequest{
		Name: "Budi", Username: "0012345678", Password: "rahasia123", RoleIDs: []uuid.UUID{f.student.ID},
	})
	requireCode(t, err, apperror.CodeConflict)

	_, err = f.svc.Create(context.Background(), f.schoolAdminActor(), CreateUserRequest{
		Name: "Budi", Username: "0012345679", Email: "BUDI@example.com", Password: "rahasia123", RoleIDs: []uuid.UUID{f.student.ID},
	})
	requireCode(t, err, apperror.CodeConflict)
}

func TestCreate_LoginIdentityPerRole(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	req := func(username, email string, role uuid.UUID) CreateUserRequest {
		return CreateUserRequest{Name: "User", Username: username, Email: email, Password: "rahasia123", RoleIDs: []uuid.UUID{role}}
	}

	// Siswa wajib memakai NISN 10 digit sebagai username.
	_, err := f.svc.Create(ctx, f.schoolAdminActor(), req("budi", "", f.student.ID))
	requireCode(t, err, apperror.CodeValidation)
	_, err = f.svc.Create(ctx, f.schoolAdminActor(), req("123456789", "", f.student.ID))
	requireCode(t, err, apperror.CodeValidation)
	res, err := f.svc.Create(ctx, f.schoolAdminActor(), req("0012345678", "", f.student.ID))
	require.NoError(t, err)
	assert.Nil(t, res.Email, "siswa boleh tanpa email")

	// Admin wajib punya email.
	_, err = f.svc.Create(ctx, f.schoolAdminActor(), req("admin.sekolah", "", f.schoolAdmin.ID))
	requireCode(t, err, apperror.CodeValidation)
	_, err = f.svc.Create(ctx, f.schoolAdminActor(), req("admin.sekolah", "admin@sekolah.id", f.schoolAdmin.ID))
	require.NoError(t, err)

	// Guru bebas: username (mis. NIP) tanpa email diterima.
	_, err = f.svc.Create(ctx, f.schoolAdminActor(), req("198001012005011001", "", f.teacher.ID))
	require.NoError(t, err)
}

func TestUpdate_DefaultRoleKeptOrReassigned(t *testing.T) {
	f := newFixture()
	u := f.repo.add(&User{SchoolID: &f.school, Username: "guru01", IsActive: true},
		UserRole{RoleID: f.teacher.ID}, UserRole{RoleID: f.customRole.ID, IsDefault: true})
	active := true
	req := UpdateUserRequest{Name: "Guru", Username: "guru01", IsActive: &active,
		RoleIDs: []uuid.UUID{f.teacher.ID, f.customRole.ID}}

	res, err := f.svc.Update(context.Background(), f.schoolAdminActor(), u.ID, req)
	require.NoError(t, err)
	assert.True(t, res.Roles[1].IsDefault, "default lama dipertahankan bila masih ada")

	// Role default dicabut → role tersisa menjadi default.
	req.RoleIDs = []uuid.UUID{f.teacher.ID}
	res, err = f.svc.Update(context.Background(), f.schoolAdminActor(), u.ID, req)
	require.NoError(t, err)
	require.Len(t, res.Roles, 1)
	assert.True(t, res.Roles[0].IsDefault)

	bad := uuid.New()
	req.DefaultRoleID = &bad
	_, err = f.svc.Update(context.Background(), f.schoolAdminActor(), u.ID, req)
	requireCode(t, err, apperror.CodeValidation)
}

func TestDelete_Self(t *testing.T) {
	f := newFixture()
	actor := f.schoolAdminActor()
	f.repo.add(&User{ID: actor.UserID, SchoolID: &f.school, Username: "admin", IsActive: true})
	err := f.svc.Delete(context.Background(), actor, actor.UserID)
	requireCode(t, err, apperror.CodeBadRequest)
}

func TestLastSuperAdminProtected(t *testing.T) {
	f := newFixture()
	rootEmail := "root@example.com"
	target := f.repo.add(&User{Username: "root", Email: &rootEmail, IsActive: true}, UserRole{RoleID: f.superAdmin.ID, IsDefault: true})
	actor := f.superAdminActor() // aktor lain (mis. sesi lama) — target adalah super_admin aktif terakhir

	err := f.svc.Delete(context.Background(), actor, target.ID)
	requireCode(t, err, apperror.CodeBadRequest)

	inactive := false
	_, err = f.svc.Update(context.Background(), actor, target.ID, UpdateUserRequest{
		Name: "Root", Username: "root", Email: rootEmail, IsActive: &inactive, RoleIDs: []uuid.UUID{f.superAdmin.ID},
	})
	requireCode(t, err, apperror.CodeBadRequest)

	// Dengan super_admin aktif lain, penghapusan diizinkan.
	f.repo.add(&User{Username: "root2", IsActive: true}, UserRole{RoleID: f.superAdmin.ID, IsDefault: true})
	require.NoError(t, f.svc.Delete(context.Background(), actor, target.ID))
}

func TestSchoolIsolation(t *testing.T) {
	f := newFixture()
	other := f.repo.add(&User{SchoolID: &f.otherSchool, Username: "x", IsActive: true}, UserRole{RoleID: f.student.ID, IsDefault: true})
	platform := f.repo.add(&User{Username: "root", IsActive: true}, UserRole{RoleID: f.superAdmin.ID, IsDefault: true})

	_, err := f.svc.GetByID(context.Background(), f.schoolAdminActor(), other.ID)
	requireCode(t, err, apperror.CodeNotFound)
	_, err = f.svc.GetByID(context.Background(), f.schoolAdminActor(), platform.ID)
	requireCode(t, err, apperror.CodeNotFound)
}

func TestHasRole_UsesCacheAndIgnoresInactiveUsers(t *testing.T) {
	f := newFixture()
	u := f.repo.add(&User{SchoolID: &f.school, Username: "siswa", IsActive: true}, UserRole{RoleID: f.student.ID, IsDefault: true})
	ctx := context.Background()

	ok, err := f.svc.HasRole(ctx, u.ID, f.student.ID)
	require.NoError(t, err)
	assert.True(t, ok)

	// Perubahan langsung di repo tidak terlihat sampai cache dihapus lewat service.
	f.repo.users[u.ID].IsActive = false
	ok, _ = f.svc.HasRole(ctx, u.ID, f.student.ID)
	assert.True(t, ok, "masih dari cache")

	f.svc.memberships.Delete(u.ID)
	ok, _ = f.svc.HasRole(ctx, u.ID, f.student.ID)
	assert.False(t, ok, "user nonaktif tidak punya role aktif")
}

func TestRegisterSchoolAdmin(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	newSchool := uuid.New()

	res, err := f.svc.RegisterSchoolAdmin(ctx, newSchool, RegisterAdminInput{
		Name: "Admin Baru", Username: "admin.baru", Email: "Admin@Baru.sch.id", Password: "rahasia123",
	})
	require.NoError(t, err)
	assert.Equal(t, newSchool, *res.SchoolID)
	assert.Equal(t, "admin@baru.sch.id", *res.Email)
	assert.False(t, res.MustChangePassword, "password dipilih sendiri saat registrasi")
	require.Len(t, res.Roles, 1)
	assert.Equal(t, f.schoolAdmin.ID, res.Roles[0].ID)
	assert.True(t, res.Roles[0].IsDefault)

	// Username dan email tetap unik global.
	_, err = f.svc.RegisterSchoolAdmin(ctx, uuid.New(), RegisterAdminInput{
		Name: "Admin Lain", Username: "admin.baru", Email: "lain@sekolah.id", Password: "rahasia123",
	})
	requireCode(t, err, apperror.CodeConflict)

	// Admin wajib punya email.
	_, err = f.svc.RegisterSchoolAdmin(ctx, uuid.New(), RegisterAdminInput{
		Name: "Admin Tanpa Email", Username: "admin.tanpa", Password: "rahasia123",
	})
	requireCode(t, err, apperror.CodeValidation)
}

func TestStudentAccountLifecycle(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	id, err := f.svc.CreateStudentAccount(ctx, f.school, StudentAccountInput{Name: "Siti", NISN: "0012345678", Password: "rahasia123"})
	require.NoError(t, err)
	u := f.repo.users[id]
	assert.Equal(t, "0012345678", u.Username)
	assert.True(t, u.MustChangePassword)
	assert.Equal(t, f.school, *u.SchoolID)
	require.Len(t, f.repo.roles[id], 1)
	assert.Equal(t, f.student.ID, f.repo.roles[id][0].RoleID)

	_, err = f.svc.CreateStudentAccount(ctx, f.otherSchool, StudentAccountInput{Name: "Lain", NISN: "0012345678", Password: "rahasia123"})
	requireCode(t, err, apperror.CodeConflict) // NISN unik global

	require.NoError(t, f.svc.UpdateStudentAccount(ctx, id, StudentAccountInput{Name: "Siti A", NISN: "0012345679"}))
	assert.Equal(t, "0012345679", f.repo.users[id].Username)
	assert.Equal(t, "Siti A", f.repo.users[id].Name)

	require.NoError(t, f.svc.SetAccountActive(ctx, id, false))
	ok, _ := f.svc.HasRole(ctx, id, f.student.ID)
	assert.False(t, ok, "akun nonaktif tidak punya role aktif")

	require.NoError(t, f.svc.DeleteAccount(ctx, id))
	assert.NotContains(t, f.repo.users, id)
}

func TestTeacherOptions(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	add := func(name string, school uuid.UUID, active bool, role RoleRef) {
		f.repo.add(&User{Name: name, Username: name, SchoolID: &school, IsActive: active}, UserRole{RoleID: role.ID})
	}
	add("guru", f.school, true, f.teacher)
	add("nonaktif", f.school, false, f.teacher)
	add("staf", f.school, true, f.customRole)
	add("guru-lain", f.otherSchool, true, f.teacher)

	got, err := f.svc.TeacherOptions(ctx, f.schoolAdminActor(), nil)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "guru", got[0].Name)

	_, err = f.svc.TeacherOptions(ctx, f.schoolAdminActor(), &f.otherSchool)
	requireCode(t, err, apperror.CodeNotFound)
	_, err = f.svc.TeacherOptions(ctx, f.superAdminActor(), nil)
	requireCode(t, err, apperror.CodeValidation)
	got, err = f.svc.TeacherOptions(ctx, f.superAdminActor(), &f.otherSchool)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "guru-lain", got[0].Name)
}
