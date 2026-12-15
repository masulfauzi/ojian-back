package role

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// ---- fake repository (tanpa database) ----

type fakeRepo struct {
	roles      map[uuid.UUID]*Role
	pages      []MatrixRow // semua halaman aktif (tanpa hak)
	perms      map[uuid.UUID]map[uuid.UUID]RoleMenu
	permsCalls int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{roles: map[uuid.UUID]*Role{}, perms: map[uuid.UUID]map[uuid.UUID]RoleMenu{}}
}

func (r *fakeRepo) Create(_ context.Context, role *Role) error {
	if role.ID == uuid.Nil {
		role.ID = uuid.New()
	}
	cp := *role
	r.roles[role.ID] = &cp
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (*Role, error) {
	role, ok := r.roles[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *role
	return &cp, nil
}

func (r *fakeRepo) FindByIDs(context.Context, []uuid.UUID) ([]Role, error) { return nil, nil }

func (r *fakeRepo) FindSystemByCode(_ context.Context, code string) (*Role, error) {
	for _, role := range r.roles {
		if role.Code == code && role.SchoolID == nil {
			return role, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) CodeExists(_ context.Context, schoolID *uuid.UUID, code string, excludeID uuid.UUID) (bool, error) {
	for _, role := range r.roles {
		same := (role.SchoolID == nil && schoolID == nil) || (role.SchoolID != nil && schoolID != nil && *role.SchoolID == *schoolID)
		if same && role.Code == code && role.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]Role, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Update(_ context.Context, role *Role) error {
	cp := *role
	r.roles[role.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.roles, id)
	return nil
}

func (r *fakeRepo) Matrix(_ context.Context, roleID uuid.UUID) ([]MatrixRow, error) {
	out := make([]MatrixRow, 0, len(r.pages))
	for _, p := range r.pages {
		row := p
		if rm, ok := r.perms[roleID][p.MenuID]; ok {
			row.CanView, row.CanCreate, row.CanUpdate, row.CanDelete = rm.CanView, rm.CanCreate, rm.CanUpdate, rm.CanDelete
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *fakeRepo) ReplaceMatrix(_ context.Context, roleID uuid.UUID, rows []RoleMenu) error {
	r.perms[roleID] = map[uuid.UUID]RoleMenu{}
	for _, row := range rows {
		r.perms[roleID][row.MenuID] = row
	}
	return nil
}

func (r *fakeRepo) Permissions(_ context.Context, roleID uuid.UUID) ([]PermissionRow, error) {
	r.permsCalls++
	var out []PermissionRow
	if role, ok := r.roles[roleID]; !ok || !role.IsActive {
		return out, nil
	}
	for _, p := range r.pages {
		if rm, ok := r.perms[roleID][p.MenuID]; ok {
			out = append(out, PermissionRow{Code: p.Code, CanView: rm.CanView, CanCreate: rm.CanCreate, CanUpdate: rm.CanUpdate, CanDelete: rm.CanDelete})
		}
	}
	return out, nil
}

func (r *fakeRepo) Sidebar(context.Context, uuid.UUID) ([]SidebarRow, error) { return nil, nil }

func (r *fakeRepo) CountRoleMenusByMenu(context.Context, uuid.UUID) (int64, error) { return 0, nil }

func (r *fakeRepo) GrantFull(context.Context, string, uuid.UUID) error { return nil }

type fakeSchools struct{}

func (fakeSchools) SchoolExists(context.Context, uuid.UUID) (bool, error) { return true, nil }

// ---- fixture ----

type fixture struct {
	svc         *Service
	access      *AccessService
	repo        *fakeRepo
	school      uuid.UUID
	superAdmin  *Role
	schoolAdmin *Role
	teacher     *Role
	pageUsers   uuid.UUID
	pageSchools uuid.UUID
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), school: uuid.New(), pageUsers: uuid.New(), pageSchools: uuid.New()}
	add := func(code string) *Role {
		r := &Role{ID: uuid.New(), Code: code, Name: code, IsSystem: true, IsActive: true}
		f.repo.roles[r.ID] = r
		return r
	}
	f.superAdmin = add(identity.RoleSuperAdmin)
	f.schoolAdmin = add(identity.RoleSchoolAdmin)
	f.teacher = add(identity.RoleTeacher)
	f.repo.pages = []MatrixRow{{MenuID: f.pageUsers, Code: "users"}, {MenuID: f.pageSchools, Code: "schools"}}
	full := RoleMenu{CanView: true, CanCreate: true, CanUpdate: true, CanDelete: true}
	f.repo.perms[f.superAdmin.ID] = map[uuid.UUID]RoleMenu{f.pageUsers: full, f.pageSchools: full}
	f.repo.perms[f.schoolAdmin.ID] = map[uuid.UUID]RoleMenu{f.pageUsers: full}
	f.access = NewAccessService(f.repo)
	f.svc = NewService(f.repo, f.access, fakeSchools{})
	return f
}

func (f *fixture) schoolAdminActor() identity.Identity {
	return identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleID: f.schoolAdmin.ID, RoleCode: identity.RoleSchoolAdmin}
}

func (f *fixture) superAdminActor() identity.Identity {
	return identity.Identity{UserID: uuid.New(), RoleID: f.superAdmin.ID, RoleCode: identity.RoleSuperAdmin}
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

// ---- tests ----

func TestCreate_CustomRoleBelongsToActorSchool(t *testing.T) {
	f := newFixture()
	res, err := f.svc.Create(context.Background(), f.schoolAdminActor(), RoleRequest{Code: " Wali_Kelas ", Name: "Wali Kelas"})
	require.NoError(t, err)
	assert.Equal(t, "wali_kelas", res.Code)
	assert.Equal(t, f.school, *res.SchoolID)
	assert.False(t, res.IsSystem)
}

func TestCreate_CodeCannotEqualSystemRole(t *testing.T) {
	f := newFixture()
	_, err := f.svc.Create(context.Background(), f.schoolAdminActor(), RoleRequest{Code: "teacher", Name: "Guru"})
	requireCode(t, err, apperror.CodeConflict)
}

func TestCreate_PlatformMustChooseSchool(t *testing.T) {
	f := newFixture()
	_, err := f.svc.Create(context.Background(), f.superAdminActor(), RoleRequest{Code: "operator", Name: "Operator"})
	requireCode(t, err, apperror.CodeValidation)
}

func TestSystemRoleProtection(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	_, err := f.svc.Update(ctx, f.schoolAdminActor(), f.teacher.ID, RoleRequest{Code: "teacher", Name: "Guru X"})
	requireCode(t, err, apperror.CodeForbidden)

	_, err = f.svc.Update(ctx, f.superAdminActor(), f.teacher.ID, RoleRequest{Code: "guru", Name: "Guru"})
	requireCode(t, err, apperror.CodeBadRequest)

	err = f.svc.Delete(ctx, f.superAdminActor(), f.teacher.ID)
	requireCode(t, err, apperror.CodeBadRequest)

	inactive := false
	_, err = f.svc.Update(ctx, f.superAdminActor(), f.superAdmin.ID, RoleRequest{Code: "super_admin", Name: "SA", IsActive: &inactive})
	requireCode(t, err, apperror.CodeBadRequest)

	_, err = f.svc.GetByID(ctx, f.schoolAdminActor(), f.superAdmin.ID)
	requireCode(t, err, apperror.CodeNotFound)
}

func TestUpdateMatrix_CannotGrantMoreThanGranter(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	custom, err := f.svc.Create(ctx, f.schoolAdminActor(), RoleRequest{Code: "wali_kelas", Name: "Wali Kelas"})
	require.NoError(t, err)

	// Admin sekolah tidak punya hak "schools" sehingga tidak dapat memberikannya.
	_, err = f.svc.UpdateMatrix(ctx, f.schoolAdminActor(), custom.ID, UpdateMatrixRequest{Items: []MatrixItemRequest{
		{MenuID: f.pageSchools, Permission: Permission{CanView: true}},
	}})
	requireCode(t, err, apperror.CodeForbidden)

	// can_create tanpa can_view ditolak.
	_, err = f.svc.UpdateMatrix(ctx, f.schoolAdminActor(), custom.ID, UpdateMatrixRequest{Items: []MatrixItemRequest{
		{MenuID: f.pageUsers, Permission: Permission{CanCreate: true}},
	}})
	requireCode(t, err, apperror.CodeValidation)

	items, err := f.svc.UpdateMatrix(ctx, f.schoolAdminActor(), custom.ID, UpdateMatrixRequest{Items: []MatrixItemRequest{
		{MenuID: f.pageUsers, Permission: Permission{CanView: true, CanUpdate: true}},
	}})
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.True(t, items[0].CanView && items[0].CanUpdate && !items[0].CanDelete)
	assert.False(t, items[1].CanView)
}

func TestUpdateMatrix_SuperAdminLocked(t *testing.T) {
	f := newFixture()
	_, err := f.svc.UpdateMatrix(context.Background(), f.superAdminActor(), f.superAdmin.ID, UpdateMatrixRequest{})
	requireCode(t, err, apperror.CodeBadRequest)
}

func TestAccess_CachedAndInvalidatedPerRole(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	ok, err := f.access.HasPermission(ctx, f.schoolAdmin.ID, "users", middleware.ActionDelete)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, _ = f.access.HasPermission(ctx, f.schoolAdmin.ID, "schools", middleware.ActionView)
	assert.False(t, ok)
	assert.Equal(t, 1, f.repo.permsCalls, "panggilan kedua memakai cache")

	// Nonaktifkan role lewat service → cache role dihapus → tidak punya hak apa pun.
	inactive := false
	_, err = f.svc.Update(ctx, f.superAdminActor(), f.schoolAdmin.ID, RoleRequest{Code: "school_admin", Name: "Admin", IsActive: &inactive})
	require.NoError(t, err)
	ok, _ = f.access.HasPermission(ctx, f.schoolAdmin.ID, "users", middleware.ActionView)
	assert.False(t, ok)
	assert.Equal(t, 2, f.repo.permsCalls)
}

func TestCreate_LeadershipCodesReserved(t *testing.T) {
	f := newFixture()
	for _, code := range []string{identity.RolePrincipal, identity.RoleVicePrincipalCurriculum} {
		_, err := f.svc.Create(context.Background(), f.schoolAdminActor(), RoleRequest{Code: code, Name: "Pimpinan"})
		requireCode(t, err, apperror.CodeConflict)
	}
}
