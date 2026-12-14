package academic

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- fake repository (tanpa database) ----

type fakeRepo struct {
	years map[uuid.UUID]*AcademicYear
	sems  map[uuid.UUID]*Semester
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{years: map[uuid.UUID]*AcademicYear{}, sems: map[uuid.UUID]*Semester{}}
}

func (r *fakeRepo) CreateYear(_ context.Context, y *AcademicYear, sems []Semester) error {
	y.ID = uuid.New()
	cp := *y
	r.years[y.ID] = &cp
	for i := range sems {
		sems[i].ID, sems[i].SchoolID, sems[i].AcademicYearID = uuid.New(), y.SchoolID, y.ID
		s := sems[i]
		r.sems[s.ID] = &s
	}
	return nil
}

func (r *fakeRepo) FindYear(_ context.Context, schoolID, id uuid.UUID) (*AcademicYear, error) {
	y, ok := r.years[id]
	if !ok || y.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *y
	return &cp, nil
}

func (r *fakeRepo) ListYears(context.Context, uuid.UUID, int, int) ([]AcademicYear, int64, error) {
	return nil, 0, nil
}

func (r *fakeRepo) UpdateYear(_ context.Context, y *AcademicYear) error {
	cp := *y
	r.years[y.ID] = &cp
	return nil
}

func (r *fakeRepo) DeleteYear(_ context.Context, _, id uuid.UUID) error {
	delete(r.years, id)
	return nil
}

func (r *fakeRepo) YearNameExists(_ context.Context, schoolID uuid.UUID, name string, excludeID uuid.UUID) (bool, error) {
	for _, y := range r.years {
		if y.SchoolID == schoolID && y.Name == name && y.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) SemestersOf(_ context.Context, yearIDs []uuid.UUID) ([]Semester, error) {
	var out []Semester
	for _, s := range r.sems {
		for _, id := range yearIDs {
			if s.AcademicYearID == id {
				out = append(out, *s)
			}
		}
	}
	return out, nil
}

func (r *fakeRepo) FindSemester(_ context.Context, schoolID, id uuid.UUID) (*Semester, error) {
	s, ok := r.sems[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (r *fakeRepo) ListSemesters(context.Context, uuid.UUID, *uuid.UUID) ([]Semester, error) {
	return nil, nil
}

func (r *fakeRepo) ActiveSemester(_ context.Context, schoolID uuid.UUID) (*Semester, error) {
	for _, s := range r.sems {
		if s.SchoolID == schoolID && s.IsActive {
			return s, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) UpdateSemesterDates(_ context.Context, s *Semester) error {
	r.sems[s.ID].StartDate, r.sems[s.ID].EndDate = s.StartDate, s.EndDate
	return nil
}

func (r *fakeRepo) ActivateSemester(_ context.Context, schoolID, id uuid.UUID) error {
	for _, s := range r.sems {
		if s.SchoolID == schoolID {
			s.IsActive = s.ID == id
		}
	}
	return nil
}

// ---- helper ----

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

func validYear() CreateYearRequest {
	return CreateYearRequest{
		Name: "2026/2027", StartDate: "2026-07-13", EndDate: "2027-06-30",
		Semesters: []SemesterInput{
			{Term: 1, StartDate: "2026-07-13", EndDate: "2026-12-19"},
			{Term: 2, StartDate: "2027-01-04", EndDate: "2027-06-30"},
		},
	}
}

func schoolActor() identity.Identity {
	school := uuid.New()
	return identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}
}

// ---- tests ----

func TestCreateYear_WithTwoSemesters(t *testing.T) {
	svc := NewService(newFakeRepo())
	actor := schoolActor()

	res, err := svc.CreateYear(context.Background(), actor, validYear())
	require.NoError(t, err)
	assert.Equal(t, *actor.SchoolID, res.SchoolID)
	require.Len(t, res.Semesters, 2)
	assert.Equal(t, "Ganjil", res.Semesters[0].TermName)
	assert.Equal(t, "2027-01-04", res.Semesters[1].StartDate.String())
	assert.False(t, res.IsActive)

	_, err = svc.CreateYear(context.Background(), actor, validYear())
	requireCode(t, err, apperror.CodeConflict) // nama sudah ada
}

func TestCreateYear_Validation(t *testing.T) {
	svc := NewService(newFakeRepo())
	ctx := context.Background()
	cases := map[string]func(*CreateYearRequest){
		"nama bukan tahun berurutan": func(r *CreateYearRequest) { r.Name = "2026/2028" },
		"nama format salah":          func(r *CreateYearRequest) { r.Name = "2026-2027" },
		"akhir sebelum awal":         func(r *CreateYearRequest) { r.EndDate = "2026-01-01" },
		"semester di luar rentang":   func(r *CreateYearRequest) { r.Semesters[1].EndDate = "2027-07-31" },
		"term ganda":                 func(r *CreateYearRequest) { r.Semesters[1].Term = 1 },
		"genap sebelum ganjil usai":  func(r *CreateYearRequest) { r.Semesters[1].StartDate = "2026-12-01" },
		"tanggal tidak valid":        func(r *CreateYearRequest) { r.Semesters[0].StartDate = "13-07-2026" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			req := validYear()
			mutate(&req)
			_, err := svc.CreateYear(ctx, schoolActor(), req)
			requireCode(t, err, apperror.CodeValidation)
		})
	}
}

func TestPlatformMustChooseSchool(t *testing.T) {
	svc := NewService(newFakeRepo())
	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	_, err := svc.CreateYear(context.Background(), platform, validYear())
	requireCode(t, err, apperror.CodeValidation)

	school := uuid.New()
	req := validYear()
	req.SchoolID = &school
	res, err := svc.CreateYear(context.Background(), platform, req)
	require.NoError(t, err)
	assert.Equal(t, school, res.SchoolID)
}

func TestActivateSemester_SwitchesActive(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	ctx := context.Background()
	actor := schoolActor()
	year, err := svc.CreateYear(ctx, actor, validYear())
	require.NoError(t, err)
	ganjil, genap := year.Semesters[0].ID, year.Semesters[1].ID

	_, err = svc.ActivateSemester(ctx, actor, nil, ganjil)
	require.NoError(t, err)
	active, err := svc.GetActiveSemester(ctx, actor, nil)
	require.NoError(t, err)
	assert.Equal(t, ganjil, active.ID)
	assert.Equal(t, "2026/2027", active.AcademicYearName)

	_, err = svc.ActivateSemester(ctx, actor, nil, genap)
	require.NoError(t, err)
	assert.False(t, repo.sems[ganjil].IsActive)
	assert.True(t, repo.sems[genap].IsActive)

	// Tahun yang semesternya aktif tidak dapat dihapus.
	err = svc.DeleteYear(ctx, actor, nil, year.ID)
	requireCode(t, err, apperror.CodeBadRequest)

	// Sekolah lain tidak dapat mengaktifkan semester ini.
	_, err = svc.ActivateSemester(ctx, schoolActor(), nil, ganjil)
	requireCode(t, err, apperror.CodeNotFound)
}

func TestUpdateYear_MustContainSemesters(t *testing.T) {
	svc := NewService(newFakeRepo())
	ctx := context.Background()
	actor := schoolActor()
	year, err := svc.CreateYear(ctx, actor, validYear())
	require.NoError(t, err)

	_, err = svc.UpdateYear(ctx, actor, nil, year.ID, UpdateYearRequest{Name: "2026/2027", StartDate: "2026-08-01", EndDate: "2027-06-30"})
	requireCode(t, err, apperror.CodeValidation)

	res, err := svc.UpdateYear(ctx, actor, nil, year.ID, UpdateYearRequest{Name: "2026/2027", StartDate: "2026-07-01", EndDate: "2027-07-15"})
	require.NoError(t, err)
	assert.Equal(t, "2027-07-15", res.EndDate.String())
}
