package menu

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// ---- fakes (tanpa database) ----

type fakeRepo struct {
	menus map[uuid.UUID]*Menu
}

func (r *fakeRepo) add(m Menu) *Menu {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	r.menus[m.ID] = &m
	return &m
}

func (r *fakeRepo) Create(_ context.Context, m *Menu) error { r.add(*m); return nil }

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (*Menu, error) {
	m, ok := r.menus[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (r *fakeRepo) FindAll(context.Context) ([]Menu, error) {
	out := make([]Menu, 0, len(r.menus))
	for _, m := range r.menus {
		out = append(out, *m)
	}
	return out, nil
}

func (r *fakeRepo) CodeExists(_ context.Context, code string, excludeID uuid.UUID) (bool, error) {
	for _, m := range r.menus {
		if m.Code == code && m.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) CountChildren(_ context.Context, id uuid.UUID) (int64, error) {
	var n int64
	for _, m := range r.menus {
		if m.ParentID != nil && *m.ParentID == id {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) Update(_ context.Context, m *Menu) error { r.add(*m); return nil }

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if n, _ := r.CountChildren(context.Background(), id); n > 0 {
		return ErrHasChildren
	}
	delete(r.menus, id)
	return nil
}

func (r *fakeRepo) Reorder(_ context.Context, items []ReorderItem) error {
	for _, it := range items {
		r.menus[it.ID].ParentID = it.ParentID
		r.menus[it.ID].SortOrder = it.SortOrder
	}
	return nil
}

type fakeAccess struct {
	roleMenus   map[uuid.UUID]int64
	granted     []uuid.UUID
	invalidated int
}

func (a *fakeAccess) CountRoleMenus(_ context.Context, id uuid.UUID) (int64, error) {
	return a.roleMenus[id], nil
}

func (a *fakeAccess) GrantSuperAdmin(_ context.Context, id uuid.UUID) error {
	a.granted = append(a.granted, id)
	return nil
}

func (a *fakeAccess) InvalidateAll() { a.invalidated++ }

// ---- fixture ----

type fixture struct {
	svc    *Service
	repo   *fakeRepo
	access *fakeAccess
	master *Menu // group sistem
	users  *Menu // page di bawah master
}

var platform = identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}

func newFixture() *fixture {
	f := &fixture{repo: &fakeRepo{menus: map[uuid.UUID]*Menu{}}, access: &fakeAccess{roleMenus: map[uuid.UUID]int64{}}}
	f.master = f.repo.add(Menu{Code: "master", Name: "Manajemen", Type: TypeGroup, IsActive: true, IsSystem: true})
	path := "/users"
	f.users = f.repo.add(Menu{ParentID: &f.master.ID, Code: "users", Name: "Pengguna", Type: TypePage, Path: &path, IsActive: true, IsSystem: true})
	f.svc = NewService(f.repo, f.access)
	return f
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

// ---- tests ----

func TestCreate_PageGrantsSuperAdminAndInvalidatesCache(t *testing.T) {
	f := newFixture()
	res, err := f.svc.Create(context.Background(), platform, MenuRequest{
		ParentID: &f.master.ID, Code: "Question_Bank", Name: "Bank Soal", Type: TypePage, Path: "/question-bank",
	})
	require.NoError(t, err)
	assert.Equal(t, "question_bank", res.Code)
	assert.Equal(t, []uuid.UUID{res.ID}, f.access.granted)
	assert.Equal(t, 1, f.access.invalidated)
}

func TestCreate_StructureRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	_, err := f.svc.Create(ctx, platform, MenuRequest{Code: "nopath", Name: "Tanpa Path", Type: TypePage})
	requireCode(t, err, apperror.CodeValidation)

	_, err = f.svc.Create(ctx, platform, MenuRequest{ParentID: &f.users.ID, Code: "child", Name: "Anak", Type: TypePage, Path: "/c"})
	requireCode(t, err, apperror.CodeValidation) // induk harus group

	_, err = f.svc.Create(ctx, platform, MenuRequest{ParentID: &f.master.ID, Code: "sub", Name: "Sub Grup", Type: TypeGroup})
	require.NoError(t, err) // grup di bawah grup (kedalaman 2) masih boleh

	sub, _ := f.repo.CodeExists(ctx, "sub", uuid.Nil)
	require.True(t, sub)
	var subID uuid.UUID
	for _, m := range f.repo.menus {
		if m.Code == "sub" {
			subID = m.ID
		}
	}
	_, err = f.svc.Create(ctx, platform, MenuRequest{ParentID: &subID, Code: "deep", Name: "Terlalu Dalam", Type: TypePage, Path: "/d"})
	requireCode(t, err, apperror.CodeValidation) // kedalaman 3

	_, err = f.svc.Create(ctx, identity.Identity{SchoolID: &subID}, MenuRequest{Code: "x1", Name: "X1", Type: TypeGroup})
	requireCode(t, err, apperror.CodeForbidden) // hanya user platform
}

func TestUpdate_CycleRejected(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	a := f.repo.add(Menu{Code: "a", Name: "A", Type: TypeGroup, IsActive: true})
	b := f.repo.add(Menu{ParentID: &a.ID, Code: "b", Name: "B", Type: TypeGroup, IsActive: true})

	// a → induk b, padahal b adalah anak a.
	_, err := f.svc.Update(ctx, platform, a.ID, MenuRequest{ParentID: &b.ID, Code: "a", Name: "A", Type: TypeGroup})
	requireCode(t, err, apperror.CodeValidation)

	_, err = f.svc.Update(ctx, platform, a.ID, MenuRequest{ParentID: &a.ID, Code: "a", Name: "A", Type: TypeGroup})
	requireCode(t, err, apperror.CodeValidation)
}

func TestSystemMenuProtection(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	_, err := f.svc.Update(ctx, platform, f.master.ID, MenuRequest{Code: "mgmt", Name: "Manajemen", Type: TypeGroup})
	requireCode(t, err, apperror.CodeBadRequest)

	err = f.svc.Delete(ctx, platform, f.master.ID)
	requireCode(t, err, apperror.CodeBadRequest)
}

func TestUpdate_PageToGroupWithAccessRejected(t *testing.T) {
	f := newFixture()
	f.access.roleMenus[f.users.ID] = 3
	_, err := f.svc.Update(context.Background(), platform, f.users.ID, MenuRequest{
		ParentID: &f.master.ID, Code: "users", Name: "Pengguna", Type: TypeGroup,
	})
	requireCode(t, err, apperror.CodeConflict)
}

func TestReorder(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	other := f.repo.add(Menu{Code: "exam", Name: "Ujian", Type: TypeGroup, IsActive: true})

	require.NoError(t, f.svc.Reorder(ctx, platform, ReorderRequest{Items: []ReorderItem{
		{ID: f.users.ID, ParentID: &other.ID, SortOrder: 5},
	}}))
	assert.Equal(t, other.ID, *f.repo.menus[f.users.ID].ParentID)

	// Memindahkan grup yang punya anak ke bawah grup lain → kedalaman 3.
	err := f.svc.Reorder(ctx, platform, ReorderRequest{Items: []ReorderItem{
		{ID: other.ID, ParentID: &f.master.ID, SortOrder: 1},
	}})
	requireCode(t, err, apperror.CodeValidation)
}

func TestBuildTree(t *testing.T) {
	f := newFixture()
	menus, _ := f.repo.FindAll(context.Background())
	tree := buildTree(menus)
	require.Len(t, tree, 1)
	assert.Equal(t, "master", tree[0].Code)
	require.Len(t, tree[0].Children, 1)
	assert.Equal(t, "users", tree[0].Children[0].Code)
}

func TestProduct_DefaultKeepAndValidate(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	res, err := f.svc.Create(ctx, platform, MenuRequest{Code: "grp", Name: "Grup", Type: TypeGroup})
	require.NoError(t, err)
	assert.Equal(t, product.Core, res.Product) // kosong → core

	res, err = f.svc.Update(ctx, platform, res.ID, MenuRequest{Code: "grp", Name: "Grup", Type: TypeGroup, Product: product.Exam})
	require.NoError(t, err)
	assert.Equal(t, product.Exam, res.Product)

	res, err = f.svc.Update(ctx, platform, res.ID, MenuRequest{Code: "grp", Name: "Grup Baru", Type: TypeGroup})
	require.NoError(t, err)
	assert.Equal(t, product.Exam, res.Product) // kosong saat update → tidak berubah

	_, err = f.svc.Create(ctx, platform, MenuRequest{Code: "bad", Name: "Salah", Type: TypeGroup, Product: "billing"})
	requireCode(t, err, apperror.CodeValidation)
}
