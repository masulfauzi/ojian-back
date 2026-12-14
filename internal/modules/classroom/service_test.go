package classroom

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- fakes (tanpa database) ----

type memberKey struct{ student, semester uuid.UUID }

type fakeRepo struct {
	classes map[uuid.UUID]*Class
	members map[memberKey]ClassStudent
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{classes: map[uuid.UUID]*Class{}, members: map[memberKey]ClassStudent{}}
}

func (r *fakeRepo) Create(_ context.Context, c *Class) error {
	c.ID = uuid.New()
	cp := *c
	r.classes[c.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Class, error) {
	c, ok := r.classes[id]
	if !ok || c.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (r *fakeRepo) FindRow(ctx context.Context, schoolID, id uuid.UUID, _ *uuid.UUID) (*ClassRow, error) {
	c, err := r.Find(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return &ClassRow{Class: *c}, nil
}

func (r *fakeRepo) FindByName(_ context.Context, schoolID, yearID uuid.UUID, name string) (*Class, error) {
	for _, c := range r.classes {
		if c.SchoolID == schoolID && c.AcademicYearID == yearID && strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) FindMany(_ context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]Class, error) {
	var out []Class
	for _, id := range ids {
		if c, ok := r.classes[id]; ok && c.SchoolID == schoolID {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (r *fakeRepo) NameExists(ctx context.Context, schoolID, yearID uuid.UUID, name string, excludeID uuid.UUID) (bool, error) {
	c, err := r.FindByName(ctx, schoolID, yearID, name)
	return err == nil && c.ID != excludeID, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]ClassRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Update(_ context.Context, c *Class) error {
	cp := *c
	r.classes[c.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.classes, id)
	return nil
}

func (r *fakeRepo) CopyClasses(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (int64, error) {
	return 0, nil
}

func (r *fakeRepo) Members(_ context.Context, _, classID, semesterID uuid.UUID) ([]MemberRow, error) {
	var out []MemberRow
	for k, m := range r.members {
		if m.ClassID == classID && k.semester == semesterID {
			out = append(out, MemberRow{StudentID: k.student, Status: studentActive})
		}
	}
	return out, nil
}

func (r *fakeRepo) UpsertMemberships(_ context.Context, rows []ClassStudent) error {
	for _, row := range rows {
		r.members[memberKey{row.StudentID, row.SemesterID}] = row
	}
	return nil
}

func (r *fakeRepo) RemoveMembership(_ context.Context, _, _, studentID, semesterID uuid.UUID) error {
	delete(r.members, memberKey{studentID, semesterID})
	return nil
}

func (r *fakeRepo) MembershipsOf(_ context.Context, _, semesterID uuid.UUID, classIDs []uuid.UUID) ([]ClassStudent, error) {
	var out []ClassStudent
	for k, m := range r.members {
		for _, id := range classIDs {
			if k.semester == semesterID && m.ClassID == id {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func (r *fakeRepo) CopyMemberships(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (int64, error) {
	return 0, nil
}

type fakeCalendar struct {
	semesters map[uuid.UUID]*SemesterInfo
	years     map[uuid.UUID]bool
	active    *SemesterInfo
	activated *uuid.UUID
}

func (c *fakeCalendar) Semester(_ context.Context, _, id uuid.UUID) (*SemesterInfo, error) {
	if s, ok := c.semesters[id]; ok {
		return s, nil
	}
	return nil, apperror.NotFound("Semester tidak ditemukan")
}

func (c *fakeCalendar) ActiveSemester(context.Context, uuid.UUID) (*SemesterInfo, error) {
	return c.active, nil
}

func (c *fakeCalendar) YearExists(_ context.Context, _, id uuid.UUID) (bool, error) {
	return c.years[id], nil
}

func (c *fakeCalendar) Activate(_ context.Context, _, id uuid.UUID) error {
	c.activated = &id
	return nil
}

type fakeSchool string

func (f fakeSchool) EducationLevel(context.Context, uuid.UUID) (string, error) { return string(f), nil }

type fakeTeachers map[uuid.UUID]bool

func (f fakeTeachers) IsTeacher(_ context.Context, _, id uuid.UUID) (bool, error) { return f[id], nil }

type fakeStudents struct {
	status map[uuid.UUID]string
}

func (f *fakeStudents) Statuses(_ context.Context, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if s, ok := f.status[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func (f *fakeStudents) SetStatuses(_ context.Context, _ uuid.UUID, ids []uuid.UUID, status string) error {
	for _, id := range ids {
		f.status[id] = status
	}
	return nil
}

type passTx struct{}

func (passTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

// ---- fixture: dua tahun pelajaran, masing-masing dengan satu semester ----

type fixture struct {
	svc                 *Service
	repo                *fakeRepo
	cal                 *fakeCalendar
	students            *fakeStudents
	actor               identity.Identity
	school              uuid.UUID
	year1, year2        uuid.UUID
	genap1, ganjil2     uuid.UUID
	teacher, nonTeacher uuid.UUID
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), students: &fakeStudents{status: map[uuid.UUID]string{}},
		school: uuid.New(), year1: uuid.New(), year2: uuid.New(), genap1: uuid.New(), ganjil2: uuid.New(),
		teacher: uuid.New(), nonTeacher: uuid.New()}
	f.cal = &fakeCalendar{
		semesters: map[uuid.UUID]*SemesterInfo{
			f.genap1:  {ID: f.genap1, AcademicYearID: f.year1, IsActive: true},
			f.ganjil2: {ID: f.ganjil2, AcademicYearID: f.year2},
		},
		years: map[uuid.UUID]bool{f.year1: true, f.year2: true},
	}
	f.cal.active = f.cal.semesters[f.genap1]
	f.actor = identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleSchoolAdmin}
	f.svc = NewService(f.repo, f.cal, fakeSchool("SMA"), fakeTeachers{f.teacher: true}, f.students, passTx{})
	return f
}

func (f *fixture) class(t *testing.T, year uuid.UUID, name string, grade int16) uuid.UUID {
	t.Helper()
	res, err := f.svc.Create(context.Background(), f.actor, CreateClassRequest{AcademicYearID: year, Name: name, GradeLevel: grade})
	require.NoError(t, err)
	return res.ID
}

func (f *fixture) student(status string) uuid.UUID {
	id := uuid.New()
	f.students.status[id] = status
	return id
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

// ---- tests ----

func TestCreate_ValidatesGradeHomeroomAndName(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	_, err := f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: f.year1, Name: "VII-1", GradeLevel: 7})
	requireCode(t, err, apperror.CodeValidation) // SMA hanya 10-12

	_, err = f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: f.year1, Name: "X-1", GradeLevel: 10, HomeroomUserID: &f.nonTeacher})
	requireCode(t, err, apperror.CodeValidation) // wali kelas bukan guru

	_, err = f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: uuid.New(), Name: "X-1", GradeLevel: 10})
	requireCode(t, err, apperror.CodeValidation) // tahun tidak ada

	res, err := f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: f.year1, Name: "X-1", GradeLevel: 10, HomeroomUserID: &f.teacher})
	require.NoError(t, err)
	assert.Equal(t, f.teacher, *res.HomeroomUserID)

	_, err = f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: f.year1, Name: "x-1", GradeLevel: 10})
	requireCode(t, err, apperror.CodeConflict) // nama sama (tanpa membedakan huruf besar/kecil)

	// Nama sama di tahun lain boleh.
	_, err = f.svc.Create(ctx, f.actor, CreateClassRequest{AcademicYearID: f.year2, Name: "X-1", GradeLevel: 10})
	require.NoError(t, err)
}

func TestPlace_RulesAndMove(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	x1, x2 := f.class(t, f.year1, "X-1", 10), f.class(t, f.year1, "X-2", 10)
	active, graduated := f.student("active"), f.student("graduated")

	_, err := f.svc.SetMembers(ctx, f.actor, nil, x1, SetMembersRequest{SemesterID: f.genap1, StudentIDs: []uuid.UUID{graduated}})
	requireCode(t, err, apperror.CodeValidation) // siswa tidak aktif

	_, err = f.svc.SetMembers(ctx, f.actor, nil, x1, SetMembersRequest{SemesterID: f.ganjil2, StudentIDs: []uuid.UUID{active}})
	requireCode(t, err, apperror.CodeValidation) // semester beda tahun dengan kelas

	_, err = f.svc.SetMembers(ctx, f.actor, nil, x1, SetMembersRequest{SemesterID: f.genap1, StudentIDs: []uuid.UUID{uuid.New()}})
	requireCode(t, err, apperror.CodeNotFound)

	_, err = f.svc.SetMembers(ctx, f.actor, nil, x1, SetMembersRequest{SemesterID: f.genap1, StudentIDs: []uuid.UUID{active}})
	require.NoError(t, err)
	// Pindah kelas = ubah class_id pada baris semester yang sama.
	_, err = f.svc.SetMembers(ctx, f.actor, nil, x2, SetMembersRequest{SemesterID: f.genap1, StudentIDs: []uuid.UUID{active}})
	require.NoError(t, err)
	assert.Len(t, f.repo.members, 1)
	assert.Equal(t, x2, f.repo.members[memberKey{active, f.genap1}].ClassID)
}

func TestPromote(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	x1, xii := f.class(t, f.year1, "X-1", 10), f.class(t, f.year1, "XII-1", 12)
	xi, x1New := f.class(t, f.year2, "XI-1", 11), f.class(t, f.year2, "X-1", 10)

	naik, tinggal, keluar := f.student("active"), f.student("active"), f.student("dropped_out")
	lulus := f.student("active")
	for id, class := range map[uuid.UUID]uuid.UUID{naik: x1, tinggal: x1, keluar: x1, lulus: xii} {
		f.repo.members[memberKey{id, f.genap1}] = ClassStudent{StudentID: id, SemesterID: f.genap1, ClassID: class}
	}

	res, err := f.svc.Promote(ctx, f.actor, PromotionRequest{
		FromSemesterID: f.genap1, ToSemesterID: f.ganjil2,
		Mappings:  []ClassMapping{{FromClassID: x1, ToClassID: &xi}, {FromClassID: xii}},
		Overrides: []StudentOverride{{StudentID: tinggal, ToClassID: x1New}},
		Activate:  true,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, res.Promoted)  // naik + tinggal (override)
	assert.Equal(t, 1, res.Graduated) // lulus
	assert.Equal(t, 1, res.Skipped)   // keluar (tidak aktif)

	assert.Equal(t, xi, f.repo.members[memberKey{naik, f.ganjil2}].ClassID)
	assert.Equal(t, x1New, f.repo.members[memberKey{tinggal, f.ganjil2}].ClassID)
	assert.Equal(t, f.year2, f.repo.members[memberKey{naik, f.ganjil2}].AcademicYearID)
	assert.Equal(t, "graduated", f.students.status[lulus])
	assert.Equal(t, f.ganjil2, *f.cal.activated)

	// Kelas tujuan harus pada tahun semester tujuan.
	_, err = f.svc.Promote(ctx, f.actor, PromotionRequest{
		FromSemesterID: f.genap1, ToSemesterID: f.ganjil2,
		Mappings: []ClassMapping{{FromClassID: x1, ToClassID: &xii}},
	})
	requireCode(t, err, apperror.CodeValidation)
}

func TestPromote_StudentIDsLimitMapping(t *testing.T) {
	f := newFixture()
	x1, xi := f.class(t, f.year1, "X-1", 10), f.class(t, f.year2, "XI-1", 11)
	a, b := f.student("active"), f.student("active")
	for _, id := range []uuid.UUID{a, b} {
		f.repo.members[memberKey{id, f.genap1}] = ClassStudent{StudentID: id, SemesterID: f.genap1, ClassID: x1}
	}
	res, err := f.svc.Promote(context.Background(), f.actor, PromotionRequest{
		FromSemesterID: f.genap1, ToSemesterID: f.ganjil2,
		Mappings: []ClassMapping{{FromClassID: x1, ToClassID: &xi}}, StudentIDs: []uuid.UUID{a},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Promoted)
	assert.Equal(t, 1, res.Skipped)
	assert.Contains(t, f.repo.members, memberKey{a, f.ganjil2})
	assert.NotContains(t, f.repo.members, memberKey{b, f.ganjil2})
	assert.Nil(t, f.cal.activated, "semester tidak diaktifkan tanpa activate")
}

func TestCopyMemberships_SameYearOnly(t *testing.T) {
	f := newFixture()
	_, err := f.svc.CopyMemberships(context.Background(), f.actor, nil, f.ganjil2, CopyMembershipsRequest{FromSemesterID: f.genap1})
	requireCode(t, err, apperror.CodeBadRequest)
}

func TestClassIDByName_UsesActiveSemesterYear(t *testing.T) {
	f := newFixture()
	x1 := f.class(t, f.year1, "X-1", 10)
	f.class(t, f.year2, "XI-1", 11)

	id, err := f.svc.ClassIDByName(context.Background(), f.school, "x-1")
	require.NoError(t, err)
	assert.Equal(t, x1, id)

	_, err = f.svc.ClassIDByName(context.Background(), f.school, "XI-1") // ada, tapi bukan tahun aktif
	requireCode(t, err, apperror.CodeNotFound)

	f.cal.active = nil
	_, err = f.svc.ClassIDByName(context.Background(), f.school, "X-1")
	requireCode(t, err, apperror.CodeBadRequest)
}
