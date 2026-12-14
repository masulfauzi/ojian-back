package teachingschedule

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

type fakeRepo struct {
	sem      *semesterctx.Semester
	entries  []Entry
	slots    map[uuid.UUID]*Schedule
	teachers map[uuid.UUID]bool
}

func (r *fakeRepo) SemesterByID(_ context.Context, _, id uuid.UUID) (*semesterctx.Semester, error) {
	if id == r.sem.ID {
		return r.sem, nil
	}
	return nil, nil
}
func (r *fakeRepo) ActiveSemester(context.Context, uuid.UUID) (*semesterctx.Semester, error) { return r.sem, nil }
func (r *fakeRepo) MinOccurrences(context.Context, uuid.UUID) (int, error)                  { return 2, nil }
func (r *fakeRepo) Entries(_ context.Context, _, _ uuid.UUID, ids []uuid.UUID) ([]Entry, error) {
	out := []Entry{}
	for _, e := range r.entries {
		for _, id := range ids {
			if e.TeacherID == id {
				out = append(out, e)
			}
		}
	}
	return out, nil
}
func (r *fakeRepo) GenerationTeachers(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, e := range r.entries {
		if !seen[e.TeacherID] {
			seen[e.TeacherID] = true
			out = append(out, e.TeacherID)
		}
	}
	return out, nil
}
func (r *fakeRepo) IsTeacher(_ context.Context, _, id uuid.UUID) (bool, error) { return r.teachers[id], nil }
func (r *fakeRepo) Names(context.Context, []uuid.UUID, []uuid.UUID, []uuid.UUID) (*Names, error) {
	return &Names{Teachers: map[uuid.UUID]string{}, Classes: map[uuid.UUID]string{}, Subjects: map[uuid.UUID]string{}}, nil
}
func (r *fakeRepo) LockTeacherSemester(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (r *fakeRepo) Retained(_ context.Context, teacher, _ uuid.UUID) ([]Slot, error) {
	out := []Slot{}
	for _, s := range r.slots {
		if s.TeacherID == teacher && (s.Source == SourceManual || s.IsLocked) {
			out = append(out, Slot{ID: s.ID, TeacherID: s.TeacherID, DayOfWeek: s.DayOfWeek, PeriodFrom: s.PeriodFrom, PeriodTo: s.PeriodTo})
		}
	}
	return out, nil
}
func (r *fakeRepo) DeleteGenerated(_ context.Context, teacher, _ uuid.UUID) (int, error) {
	n := 0
	for id, s := range r.slots {
		if s.TeacherID == teacher && s.Source == SourceGenerated && !s.IsLocked {
			delete(r.slots, id)
			n++
		}
	}
	return n, nil
}
func (r *fakeRepo) overlap(s *Schedule) bool {
	for _, x := range r.slots {
		if x.ID != s.ID && x.TeacherID == s.TeacherID && x.DayOfWeek == s.DayOfWeek && overlaps(x.PeriodFrom, x.PeriodTo, s.PeriodFrom, s.PeriodTo) {
			return true
		}
	}
	return false
}
func (r *fakeRepo) InsertGenerated(_ context.Context, rows []Schedule) error {
	for i := range rows {
		if err := r.Create(context.Background(), &rows[i]); err != nil {
			return err
		}
	}
	return nil
}
func (r *fakeRepo) List(_ context.Context, f ListFilter) ([]Row, error) {
	out := []Row{}
	for _, s := range r.slots {
		if f.TeacherID == nil || s.TeacherID == *f.TeacherID {
			out = append(out, Row{Schedule: *s})
		}
	}
	return out, nil
}
func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Row, error) {
	s, ok := r.slots[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return &Row{Schedule: *s}, nil
}
func (r *fakeRepo) Create(_ context.Context, s *Schedule) error {
	s.ID = uuid.New()
	if r.overlap(s) {
		return ErrOverlap
	}
	cp := *s
	r.slots[s.ID] = &cp
	return nil
}
func (r *fakeRepo) Update(_ context.Context, s *Schedule) error {
	if r.overlap(s) {
		return ErrOverlap
	}
	cp := *s
	r.slots[s.ID] = &cp
	return nil
}
func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error { delete(r.slots, id); return nil }

type okSubjects struct{}

func (okSubjects) IsUsable(context.Context, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

func TestGenerateKeepsManualAndIsIdempotent(t *testing.T) {
	school := uuid.New()
	teacher := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	c1, c2, s := uuid.New(), uuid.New(), uuid.New()
	repo := &fakeRepo{sem: &semesterctx.Semester{ID: uuid.New(), AcademicYear: "2026/2027", Term: 1}, slots: map[uuid.UUID]*Schedule{}}
	for _, d := range []string{"2026-09-28", "2026-10-05", "2026-10-12"} {
		repo.entries = append(repo.entries, entry(teacher.UserID, c1, s, d, 1, 1), entry(teacher.UserID, c1, s, d, 2, 2))
	}
	repo.entries = append(repo.entries, entry(teacher.UserID, c2, s, "2026-10-07", 3, 4)) // sekali → below_threshold
	for _, d := range []string{"2026-10-06", "2026-10-13"} {
		repo.entries = append(repo.entries, entry(teacher.UserID, c2, s, d, 5, 6))
	}
	svc := NewService(repo, okSubjects{}, noTx{}, clock.NewFake(time.Date(2026, 10, 19, 3, 0, 0, 0, time.UTC)))
	ctx := context.Background()

	pv, err := svc.Preview(ctx, teacher, GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	require.Len(t, pv.Accepted, 2)
	assert.Equal(t, int16(1), pv.Accepted[0].PeriodFrom)
	assert.Equal(t, int16(2), pv.Accepted[0].PeriodTo, "jam 1 dan 2 digabung")
	assert.Equal(t, 3, pv.Accepted[0].Occurrences)
	require.Len(t, pv.Rejected, 1)
	assert.Equal(t, ReasonBelowThreshold, pv.Rejected[0].Reason)
	assert.Empty(t, repo.slots, "pratinjau tidak menyimpan")

	g, err := svc.Generate(ctx, teacher, GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, 2, g.Created)
	assert.Equal(t, 1, g.RejectedBelowThreshold)

	// Ubah slot Senin menjadi manual (jam 1-3) lalu generate ulang: slot manual tetap.
	var monday *Schedule
	for _, sl := range repo.slots {
		if sl.DayOfWeek == 1 {
			monday = sl
		}
	}
	three := int16(3)
	upd, err := svc.Update(ctx, teacher, nil, monday.ID, UpdateSlotRequest{PeriodTo: &three}, true)
	require.NoError(t, err)
	assert.Equal(t, SourceManual, upd.Source)
	g, err = svc.Generate(ctx, teacher, GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, 1, g.Removed, "hanya slot generated yang dihapus")
	assert.Equal(t, 1, g.Created)
	assert.Equal(t, 1, g.RejectedConflict, "pola Senin 1-2 bentrok dengan slot manual")
	assert.Equal(t, SourceManual, repo.slots[monday.ID].Source)
	assert.Equal(t, int16(3), repo.slots[monday.ID].PeriodTo)

	before := len(repo.slots)
	_, err = svc.Generate(ctx, teacher, GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, before, len(repo.slots), "idempoten")

	// Hanya mengunci mempertahankan sumber generated.
	var tuesday *Schedule
	for _, sl := range repo.slots {
		if sl.DayOfWeek == 2 {
			tuesday = sl
		}
	}
	lock := true
	locked, err := svc.Update(ctx, teacher, nil, tuesday.ID, UpdateSlotRequest{IsLocked: &lock}, true)
	require.NoError(t, err)
	assert.Equal(t, SourceGenerated, locked.Source)
	assert.True(t, locked.IsLocked)
	g, err = svc.Generate(ctx, teacher, GenerateRequest{}, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, 0, g.Removed, "slot terkunci tidak dihapus")
}

func TestManualSlotRules(t *testing.T) {
	school := uuid.New()
	teacher := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	other := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	admin := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}
	repo := &fakeRepo{sem: &semesterctx.Semester{ID: uuid.New()}, slots: map[uuid.UUID]*Schedule{},
		teachers: map[uuid.UUID]bool{teacher.UserID: true}}
	svc := NewService(repo, okSubjects{}, noTx{}, clock.NewFake(time.Now()))
	ctx := context.Background()
	req := SlotRequest{ClassID: uuid.New(), SubjectID: uuid.New(), DayOfWeek: 1, PeriodFrom: 1, PeriodTo: 2}

	slot, err := svc.Create(ctx, teacher, nil, req, true, "", "")
	require.NoError(t, err)
	assert.Equal(t, SourceManual, slot.Source)
	req.PeriodFrom, req.PeriodTo = 2, 3
	_, err = svc.Create(ctx, teacher, nil, req, true, "", "")
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, "SCHEDULE_OVERLAP", string(ae.Code))
	assert.Equal(t, 409, ae.HTTPStatus())

	lock := true
	_, err = svc.Update(ctx, other, nil, slot.ID, UpdateSlotRequest{IsLocked: &lock}, true)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "jadwal guru lain 404")
	assert.True(t, apperror.HasCode(svc.Delete(ctx, other, nil, slot.ID, true), apperror.CodeNotFound))

	req.PeriodFrom, req.PeriodTo = 5, 5
	_, err = svc.Create(ctx, admin, nil, req, false, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "teacher_id wajib untuk admin")
	req.TeacherID = &other.UserID
	_, err = svc.Create(ctx, admin, nil, req, false, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "pengguna bukan guru")
	req.TeacherID = &teacher.UserID
	_, err = svc.Create(ctx, admin, nil, req, false, "", "")
	require.NoError(t, err, "admin mengelola jadwal guru")
	require.NoError(t, svc.Delete(ctx, admin, nil, slot.ID, false))

	bad := SlotRequest{ClassID: uuid.New(), SubjectID: uuid.New(), DayOfWeek: 2, PeriodFrom: 4, PeriodTo: 3}
	_, err = svc.Create(ctx, teacher, nil, bad, true, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
}
