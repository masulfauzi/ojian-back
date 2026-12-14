package exam

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct {
	exams     map[uuid.UUID]*Exam
	questions map[uuid.UUID][]ExamQuestion
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{exams: map[uuid.UUID]*Exam{}, questions: map[uuid.UUID][]ExamQuestion{}}
}

func (r *fakeRepo) Create(_ context.Context, e *Exam) error {
	e.ID = uuid.New()
	cp := *e
	r.exams[e.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*ExamRow, error) {
	e, ok := r.exams[id]
	if !ok || e.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return &ExamRow{Exam: *e}, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]ExamRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Update(_ context.Context, e *Exam) error {
	cp := *e
	r.exams[e.ID] = &cp
	return nil
}

func (r *fakeRepo) SoftDelete(_ context.Context, _, id uuid.UUID) error {
	delete(r.exams, id)
	return nil
}

// SetStatus meniru trigger guard_exams_status.
func (r *fakeRepo) SetStatus(_ context.Context, _, id uuid.UUID, status string) error {
	e := r.exams[id]
	if e.Status == StatusDraft && status != StatusDraft {
		qs := r.questions[id]
		if len(qs) == 0 {
			return &GuardError{Message: "Paket ujian belum memiliki soal"}
		}
		e.QuestionCount = int16(len(qs))
		e.TotalPoints = 0
		for _, q := range qs {
			e.TotalPoints += q.Points
		}
	}
	e.Status = status
	return nil
}

func (r *fakeRepo) Questions(_ context.Context, examID uuid.UUID) ([]ExamQuestionRow, error) {
	out := []ExamQuestionRow{}
	for _, q := range r.questions[examID] {
		out = append(out, ExamQuestionRow{ExamQuestion: q})
	}
	return out, nil
}

func (r *fakeRepo) ReplaceQuestions(_ context.Context, examID uuid.UUID, items []ExamQuestion) error {
	r.questions[examID] = append([]ExamQuestion(nil), items...)
	return nil
}

func (r *fakeRepo) SetQuestionVersion(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

type fakeQuestions struct{ items map[uuid.UUID]Candidate }

func (f *fakeQuestions) ExamCandidates(_ context.Context, _ identity.Identity, _ uuid.UUID, ids []uuid.UUID) ([]Candidate, error) {
	out := []Candidate{}
	for _, id := range ids {
		if c, ok := f.items[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

type fakeSubjects struct{}

func (fakeSubjects) IsUsable(context.Context, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

func candidate(status string, visible, supported bool) Candidate {
	return Candidate{ID: uuid.New(), Status: status, CurrentVersionID: uuid.New(), DefaultPoints: 2,
		Visible: visible, Supported: supported}
}

func TestExamLifecycle(t *testing.T) {
	ctx := context.Background()
	school := uuid.New()
	teacher := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	other := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleTeacher}
	admin := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}

	active := candidate("active", true, true)
	draftQ := candidate("draft", true, true)
	hidden := candidate("active", false, true)
	unsupported := candidate("active", true, false)
	qs := &fakeQuestions{items: map[uuid.UUID]Candidate{
		active.ID: active, draftQ.ID: draftQ, hidden.ID: hidden, unsupported.ID: unsupported,
	}}
	repo := newFakeRepo()
	svc := NewService(repo, qs, fakeSubjects{}, noTx{})

	ex, err := svc.Create(ctx, teacher, ExamRequest{SubjectID: uuid.New(), Title: "PTS", Sections: []Section{{No: 1, Title: "PG"}}})
	require.NoError(t, err)
	assert.Equal(t, StatusDraft, ex.Status)
	assert.True(t, ex.CanEdit)

	// Publikasi tanpa soal ditolak trigger → 409.
	_, err = svc.Publish(ctx, teacher, nil, ex.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))

	for _, c := range []Candidate{draftQ, hidden, unsupported} {
		_, err = svc.SetQuestions(ctx, teacher, nil, ex.ID, SetQuestionsRequest{Items: []QuestionItem{{QuestionID: c.ID}}})
		assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "soal %s ditolak", c.Status)
	}
	_, err = svc.SetQuestions(ctx, teacher, nil, ex.ID, SetQuestionsRequest{Items: []QuestionItem{{QuestionID: active.ID, SectionNo: 2}}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "bagian tidak ada")
	_, err = svc.SetQuestions(ctx, teacher, nil, ex.ID, SetQuestionsRequest{Items: []QuestionItem{{QuestionID: active.ID}, {QuestionID: active.ID}}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "soal ganda")

	// Guru lain tidak boleh mengubah paket milik orang lain.
	_, err = svc.SetQuestions(ctx, other, nil, ex.ID, SetQuestionsRequest{Items: []QuestionItem{{QuestionID: active.ID}}})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))

	res, err := svc.SetQuestions(ctx, teacher, nil, ex.ID, SetQuestionsRequest{Items: []QuestionItem{{QuestionID: active.ID}}})
	require.NoError(t, err)
	require.Len(t, res.Questions, 1)
	assert.Equal(t, active.CurrentVersionID, res.Questions[0].QuestionVersionID)
	assert.Equal(t, 2.0, res.Questions[0].Points, "bobot default dari versi")
	assert.Equal(t, 2.0, res.TotalPoints)

	// Bagian yang masih dipakai soal tidak boleh dihapus.
	_, err = svc.Update(ctx, teacher, nil, ex.ID, ExamRequest{SubjectID: uuid.New(), Title: "PTS", Sections: []Section{{No: 2, Title: "Uraian"}}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	// Admin sekolah boleh mempublikasikan paket guru.
	pub, err := svc.Publish(ctx, admin, nil, ex.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusPublished, pub.Status)

	// Setelah publish: tidak dapat diubah, dihapus, maupun diubah soalnya.
	_, err = svc.Update(ctx, teacher, nil, ex.ID, ExamRequest{SubjectID: uuid.New(), Title: "PTS 2"})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
	assert.True(t, apperror.HasCode(svc.Delete(ctx, teacher, nil, ex.ID), apperror.CodeConflict))

	// Duplikat oleh guru lain → draft baru miliknya dengan versi aktif terbaru.
	newVersion := uuid.New()
	active.CurrentVersionID = newVersion
	qs.items[active.ID] = active
	dup, err := svc.Duplicate(ctx, other, nil, ex.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusDraft, dup.Status)
	assert.Equal(t, other.UserID, dup.CreatedBy)
	require.Len(t, dup.Questions, 1)
	assert.Equal(t, newVersion, dup.Questions[0].QuestionVersionID)

	arch, err := svc.Archive(ctx, teacher, nil, ex.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusArchived, arch.Status)
}

func TestExamIsolation(t *testing.T) {
	ctx := context.Background()
	schoolA, schoolB := uuid.New(), uuid.New()
	a := identity.Identity{UserID: uuid.New(), SchoolID: &schoolA, RoleCode: identity.RoleTeacher}
	b := identity.Identity{UserID: uuid.New(), SchoolID: &schoolB, RoleCode: identity.RoleSchoolAdmin}
	svc := NewService(newFakeRepo(), &fakeQuestions{}, fakeSubjects{}, noTx{})

	ex, err := svc.Create(ctx, a, ExamRequest{SubjectID: uuid.New(), Title: "PAS"})
	require.NoError(t, err)
	_, err = svc.Get(ctx, b, nil, ex.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	_, err = svc.Create(ctx, platform, ExamRequest{SchoolID: &schoolA, SubjectID: uuid.New(), Title: "PAS"})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
}
