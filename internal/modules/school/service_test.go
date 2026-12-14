package school

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- fakes (tanpa database) ----

type fakeRepo struct {
	schools map[uuid.UUID]*School
}

func (r *fakeRepo) Create(_ context.Context, s *School) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	cp := *s
	r.schools[s.ID] = &cp
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (*School, error) {
	s, ok := r.schools[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (r *fakeRepo) FindByCode(context.Context, string) (*School, error) { return nil, ErrNotFound }

func (r *fakeRepo) CodeExists(_ context.Context, code string, excludeID uuid.UUID) (bool, error) {
	for _, s := range r.schools {
		if s.Code == code && s.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) NPSNExists(_ context.Context, npsn string, excludeID uuid.UUID) (bool, error) {
	for _, s := range r.schools {
		if s.NPSN != nil && *s.NPSN == npsn && s.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) List(_ context.Context, f ListFilter) ([]School, int64, error) {
	var out []School
	for _, s := range r.schools {
		if f.OnlyID == nil || *f.OnlyID == s.ID {
			out = append(out, *s)
		}
	}
	return out, int64(len(out)), nil
}

func (r *fakeRepo) Update(_ context.Context, s *School) error {
	cp := *s
	r.schools[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.schools, id)
	return nil
}

type fakeUsers map[uuid.UUID]int64

func (f fakeUsers) CountUsersBySchool(_ context.Context, id uuid.UUID) (int64, error) {
	return f[id], nil
}

// ---- tests ----

var platform = identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}

func newService() (*Service, *fakeRepo, fakeUsers) {
	repo := &fakeRepo{schools: map[uuid.UUID]*School{}}
	users := fakeUsers{}
	return NewService(repo, users), repo, users
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

func TestCreate_NormalizesAndChecksUniqueness(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()

	res, err := svc.Create(ctx, platform, SchoolRequest{Code: " SMAN1-JKT ", NPSN: "20100001", Name: "SMAN 1", EducationLevel: "SMA", Email: "Info@Sekolah.id"})
	require.NoError(t, err)
	assert.Equal(t, "sman1-jkt", res.Code)
	assert.Equal(t, "info@sekolah.id", *res.Email)
	assert.Nil(t, res.City, "field kosong disimpan sebagai NULL")
	assert.True(t, res.IsActive)

	_, err = svc.Create(ctx, platform, SchoolRequest{Code: "sman1-jkt", Name: "Lain", EducationLevel: "SMA"})
	requireCode(t, err, apperror.CodeConflict)

	_, err = svc.Create(ctx, platform, SchoolRequest{Code: "sman2-jkt", NPSN: "20100001", Name: "Lain", EducationLevel: "SMA"})
	requireCode(t, err, apperror.CodeConflict)

	_, err = svc.Create(ctx, platform, SchoolRequest{Code: "ab cd", Name: "Lain", EducationLevel: "SMA"})
	requireCode(t, err, apperror.CodeValidation)
}

func TestSchoolUserRestrictions(t *testing.T) {
	svc, repo, _ := newService()
	ctx := context.Background()
	mine := &School{ID: uuid.New(), Code: "mine", Name: "Mine", EducationLevel: "SD", IsActive: true}
	other := &School{ID: uuid.New(), Code: "other", Name: "Other", EducationLevel: "SD", IsActive: true}
	repo.schools[mine.ID], repo.schools[other.ID] = mine, other
	actor := identity.Identity{UserID: uuid.New(), SchoolID: &mine.ID, RoleCode: identity.RoleSchoolAdmin}

	_, err := svc.Create(ctx, actor, SchoolRequest{Code: "baru", Name: "Baru", EducationLevel: "SD"})
	requireCode(t, err, apperror.CodeForbidden)

	_, err = svc.GetByID(ctx, actor, other.ID)
	requireCode(t, err, apperror.CodeNotFound)

	items, meta, err := svc.List(ctx, actor, ListQuery{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), meta.Total)
	assert.Equal(t, mine.ID, items[0].ID)

	inactive := false
	_, err = svc.Update(ctx, actor, mine.ID, SchoolRequest{Code: "mine", Name: "Mine", EducationLevel: "SD", IsActive: &inactive})
	requireCode(t, err, apperror.CodeForbidden)

	res, err := svc.Update(ctx, actor, mine.ID, SchoolRequest{Code: "mine", Name: "Mine Baru", EducationLevel: "SD"})
	require.NoError(t, err)
	assert.Equal(t, "Mine Baru", res.Name)
}

func TestDelete_RejectedWhenSchoolHasUsers(t *testing.T) {
	svc, repo, users := newService()
	s := &School{ID: uuid.New(), Code: "sch", Name: "Sch", EducationLevel: "SD", IsActive: true}
	repo.schools[s.ID] = s
	users[s.ID] = 2

	err := svc.Delete(context.Background(), platform, s.ID)
	requireCode(t, err, apperror.CodeConflict)

	users[s.ID] = 0
	require.NoError(t, svc.Delete(context.Background(), platform, s.ID))
}

func TestRegisterAndNPSNRegistered(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()

	registered, err := svc.NPSNRegistered(ctx, "20100001")
	require.NoError(t, err)
	assert.False(t, registered)

	res, err := svc.Register(ctx, SchoolRequest{Code: "20100001", NPSN: "20100001", Name: "SMAN 1", EducationLevel: "SMA"})
	require.NoError(t, err)
	assert.True(t, res.IsActive, "sekolah hasil registrasi langsung aktif")

	registered, err = svc.NPSNRegistered(ctx, " 20100001 ")
	require.NoError(t, err)
	assert.True(t, registered)

	_, err = svc.Register(ctx, SchoolRequest{Code: "lain-kode", NPSN: "20100001", Name: "Duplikat", EducationLevel: "SMA"})
	requireCode(t, err, apperror.CodeConflict)
}
