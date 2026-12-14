package question

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- fake repository (tanpa database) ----

type fakeRepo struct {
	types     map[string]*QuestionType
	questions map[uuid.UUID]*Question
	versions  map[uuid.UUID]*QuestionVersion
	media     map[uuid.UUID][]uuid.UUID
	stimuli   map[uuid.UUID]*Stimulus
}

func newFakeRepo() *fakeRepo {
	r := &fakeRepo{types: map[string]*QuestionType{}, questions: map[uuid.UUID]*Question{},
		versions: map[uuid.UUID]*QuestionVersion{}, media: map[uuid.UUID][]uuid.UUID{}, stimuli: map[uuid.UUID]*Stimulus{}}
	for _, c := range []string{"single_choice", "essay", "matching"} {
		r.types[c] = &QuestionType{Code: c, Name: c, Grading: "auto", IsActive: true}
	}
	r.types["hotspot"] = &QuestionType{Code: "hotspot", IsActive: false}
	return r
}

func (r *fakeRepo) ListTypes(context.Context) ([]QuestionType, error) {
	var out []QuestionType
	for _, t := range r.types {
		if t.IsActive {
			out = append(out, *t)
		}
	}
	return out, nil
}

func (r *fakeRepo) FindType(_ context.Context, code string) (*QuestionType, error) {
	if t, ok := r.types[code]; ok {
		return t, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) CreateQuestion(_ context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	q.ID, v.ID, v.QuestionID = uuid.New(), uuid.New(), q.ID
	v.QuestionID = q.ID
	q.CurrentVersionID = &v.ID
	cq, cv := *q, *v
	r.questions[q.ID], r.versions[v.ID], r.media[v.ID] = &cq, &cv, media
	return nil
}

func (r *fakeRepo) FindQuestion(_ context.Context, schoolID, id uuid.UUID) (*Question, error) {
	q, ok := r.questions[id]
	if !ok || q.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *q
	return &cp, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]ListRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) FindMany(_ context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]ListRow, error) {
	var out []ListRow
	for _, id := range ids {
		if q, ok := r.questions[id]; ok && q.SchoolID == schoolID {
			v := r.versions[*q.CurrentVersionID]
			out = append(out, ListRow{Question: *q, VersionNo: v.VersionNo, DefaultPoints: v.DefaultPoints})
		}
	}
	return out, nil
}

func (r *fakeRepo) UpdateInPlace(_ context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	if r.versions[v.ID].IsLocked {
		return ErrLocked
	}
	cq, cv := *q, *v
	r.questions[q.ID], r.versions[v.ID], r.media[v.ID] = &cq, &cv, media
	return nil
}

func (r *fakeRepo) AddVersion(_ context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	if v.QuestionID != q.ID {
		return ErrInvalid // sama seperti FK di database
	}
	v.ID = uuid.New()
	q.CurrentVersionID = &v.ID
	cq, cv := *q, *v
	r.questions[q.ID], r.versions[v.ID], r.media[v.ID] = &cq, &cv, media
	return nil
}

func (r *fakeRepo) NextVersionNo(_ context.Context, questionID uuid.UUID) (int, error) {
	max := 0
	for _, v := range r.versions {
		if v.QuestionID == questionID && v.VersionNo > max {
			max = v.VersionNo
		}
	}
	return max + 1, nil
}

func (r *fakeRepo) SetStatus(_ context.Context, _, id uuid.UUID, status string) error {
	r.questions[id].Status = status
	return nil
}

func (r *fakeRepo) SoftDelete(_ context.Context, _, id uuid.UUID) error {
	delete(r.questions, id)
	return nil
}

func (r *fakeRepo) FindVersion(_ context.Context, id uuid.UUID) (*QuestionVersion, error) {
	v, ok := r.versions[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (r *fakeRepo) FindVersionByNo(_ context.Context, questionID uuid.UUID, no int) (*QuestionVersion, error) {
	for _, v := range r.versions {
		if v.QuestionID == questionID && v.VersionNo == no {
			return v, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) ListVersions(_ context.Context, questionID uuid.UUID) ([]QuestionVersion, error) {
	var out []QuestionVersion
	for _, v := range r.versions {
		if v.QuestionID == questionID {
			out = append(out, *v)
		}
	}
	return out, nil
}

func (r *fakeRepo) VersionMedia(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	return r.media[id], nil
}

func (r *fakeRepo) StudentVersion(_ context.Context, id uuid.UUID) (*StudentVersion, error) {
	v, ok := r.versions[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &StudentVersion{ID: v.ID, QuestionType: v.QuestionType, Content: v.Content}, nil
}

func (r *fakeRepo) LockVersions(_ context.Context, ids []uuid.UUID) error {
	for _, id := range ids {
		r.versions[id].IsLocked = true
	}
	return nil
}

func (r *fakeRepo) MediaInUse(context.Context, uuid.UUID) (bool, error) { return false, nil }

func (r *fakeRepo) CreateStimulus(_ context.Context, s *Stimulus) error {
	s.ID = uuid.New()
	cp := *s
	r.stimuli[s.ID] = &cp
	return nil
}

func (r *fakeRepo) FindStimulus(_ context.Context, schoolID, id uuid.UUID) (*Stimulus, error) {
	s, ok := r.stimuli[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return s, nil
}

func (r *fakeRepo) ListStimuli(context.Context, StimulusFilter) ([]Stimulus, int64, error) {
	return nil, 0, nil
}

func (r *fakeRepo) UpdateStimulus(_ context.Context, s *Stimulus) error {
	r.stimuli[s.ID] = s
	return nil
}

func (r *fakeRepo) DeleteStimulus(_ context.Context, _, id uuid.UUID) error {
	delete(r.stimuli, id)
	return nil
}

func (r *fakeRepo) StimulusLocked(_ context.Context, id uuid.UUID) (bool, error) {
	for _, v := range r.versions {
		if v.StimulusID != nil && *v.StimulusID == id && v.IsLocked {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) StimulusInUse(_ context.Context, id uuid.UUID) (bool, error) {
	for _, q := range r.questions {
		if v := r.versions[*q.CurrentVersionID]; v.StimulusID != nil && *v.StimulusID == id {
			return true, nil
		}
	}
	return false, nil
}

type fakeSubjects map[uuid.UUID]bool

func (f fakeSubjects) IsUsable(_ context.Context, _, id uuid.UUID) (bool, error) { return f[id], nil }

type fakeMedia map[uuid.UUID]bool

func (f fakeMedia) ExistingIDs(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if f[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// ---- fixture ----

type fixture struct {
	svc                 *Service
	repo                *fakeRepo
	school, subject     uuid.UUID
	teacherA, teacherB  identity.Identity
	admin               identity.Identity
	media, inactiveSubj uuid.UUID
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), school: uuid.New(), subject: uuid.New(), media: uuid.New(), inactiveSubj: uuid.New()}
	teacher := func() identity.Identity {
		return identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleTeacher}
	}
	f.teacherA, f.teacherB = teacher(), teacher()
	f.admin = identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleSchoolAdmin}
	f.svc = NewService(f.repo, fakeSubjects{f.subject: true}, fakeMedia{f.media: true})
	return f
}

func (f *fixture) input(content, key string) QuestionInput {
	return QuestionInput{SubjectID: f.subject, Content: json.RawMessage(content), AnswerKey: json.RawMessage(key)}
}

const pgContent = `{"prompt":"<p>Perangkat keluaran?</p><script>alert(1)</script>","options":[{"id":"o1","text":"<b>Papan ketik</b>"},{"id":"o2","text":"Monitor","onclick":"x"}],"shuffle_options":true}`

func (f *fixture) create(t *testing.T, actor identity.Identity, visibility string) *QuestionResponse {
	t.Helper()
	in := f.input(pgContent, `{"correct":"o2"}`)
	in.Visibility = visibility
	in.Tags = []string{" Hardware ", "hardware", "Kelas10"}
	res, err := f.svc.Create(context.Background(), actor, CreateQuestionRequest{TypeCode: "single_choice", QuestionInput: in})
	require.NoError(t, err)
	return res
}

func requireCode(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	appErr, ok := apperror.As(err)
	require.True(t, ok, "error harus *apperror.Error, didapat %T (%v)", err, err)
	assert.Equal(t, code, appErr.Code, appErr.Message)
}

// ---- tests ----

func TestCreate_SanitizesAndNormalizes(t *testing.T) {
	f := newFixture()
	res := f.create(t, f.teacherA, "")
	assert.Equal(t, StatusDraft, res.Status)
	assert.Equal(t, VisibilityPrivate, res.Visibility)
	assert.Equal(t, []string{"hardware", "kelas10"}, res.Tags)
	require.NotNil(t, res.CurrentVersion)
	assert.Equal(t, 1, res.CurrentVersion.VersionNo)
	content := string(res.CurrentVersion.Content)
	assert.NotContains(t, content, "<script>")
	assert.Contains(t, content, "<b>Papan ketik</b>")
	assert.JSONEq(t, `{"mode":"all_or_nothing"}`, string(res.CurrentVersion.Scoring))
	assert.Contains(t, f.repo.questions[res.ID].SearchText, "Perangkat keluaran")
}

func TestCreate_Rejections(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	create := func(actor identity.Identity, typeCode string, in QuestionInput) error {
		_, err := f.svc.Create(ctx, actor, CreateQuestionRequest{TypeCode: typeCode, QuestionInput: in})
		return err
	}

	requireCode(t, create(f.teacherA, "hotspot", f.input(`{"prompt":"p"}`, `{}`)), apperror.CodeValidation) // jenis nonaktif
	requireCode(t, create(f.teacherA, "single_choice", f.input(pgContent, `{"correct":"o9"}`)), apperror.CodeValidation)

	in := f.input(pgContent, `{"correct":"o2"}`)
	in.SubjectID = f.inactiveSubj
	requireCode(t, create(f.teacherA, "single_choice", in), apperror.CodeValidation)

	foreign := uuid.New()
	withMedia := f.input(`{"prompt":"<p><img data-media-id=\"`+foreign.String()+`\"></p>","options":[{"id":"o1","text":"a"},{"id":"o2","text":"b"}]}`, `{"correct":"o1"}`)
	requireCode(t, create(f.teacherA, "single_choice", withMedia), apperror.CodeValidation) // media asing

	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	in2 := f.input(pgContent, `{"correct":"o2"}`)
	_, err := f.svc.Create(ctx, platform, CreateQuestionRequest{SchoolID: &f.school, TypeCode: "single_choice", QuestionInput: in2})
	requireCode(t, err, apperror.CodeForbidden)

	big := f.input(`{"prompt":"`+strings.Repeat("x", 300*1024)+`","options":[]}`, `{}`)
	requireCode(t, create(f.teacherA, "single_choice", big), apperror.CodeValidation)

	// Media milik sekolah dicatat.
	ok := f.input(`{"prompt":"<p><img data-media-id=\"`+f.media.String()+`\"></p>","options":[{"id":"o1","text":"a","media_id":"`+f.media.String()+`"},{"id":"o2","text":"b"}]}`, `{"correct":"o1"}`)
	res, err := f.svc.Create(ctx, f.teacherA, CreateQuestionRequest{TypeCode: "single_choice", QuestionInput: ok})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{f.media}, res.CurrentVersion.MediaIDs)
}

func TestAccessRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	private := f.create(t, f.teacherA, VisibilityPrivate)
	shared := f.create(t, f.teacherA, VisibilitySchool)

	_, err := f.svc.Get(ctx, f.teacherB, nil, private.ID)
	requireCode(t, err, apperror.CodeNotFound) // soal private guru lain tidak terlihat

	got, err := f.svc.Get(ctx, f.teacherB, nil, shared.ID)
	require.NoError(t, err)
	assert.False(t, got.CanEdit)

	_, err = f.svc.Update(ctx, f.teacherB, nil, shared.ID, UpdateQuestionRequest{QuestionInput: f.input(pgContent, `{"correct":"o1"}`)})
	requireCode(t, err, apperror.CodeForbidden) // harus disalin dulu

	copied, err := f.svc.Copy(ctx, f.teacherB, nil, shared.ID)
	require.NoError(t, err)
	assert.Equal(t, f.teacherB.UserID, copied.CreatedBy)
	assert.Equal(t, VisibilityPrivate, copied.Visibility)
	assert.Equal(t, shared.ID, *copied.CopiedFromID)
	assert.True(t, copied.CanEdit)

	// Admin sekolah mengelola semua soal di sekolahnya.
	_, err = f.svc.SetStatus(ctx, f.admin, nil, private.ID, StatusRequest{Status: StatusActive})
	require.NoError(t, err)
	assert.Equal(t, StatusActive, f.repo.questions[private.ID].Status)
}

func TestUpdate_InPlaceThenNewVersionWhenLocked(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	q := f.create(t, f.teacherA, "")
	v1 := q.CurrentVersion.ID

	res, err := f.svc.Update(ctx, f.teacherA, nil, q.ID, UpdateQuestionRequest{QuestionInput: f.input(pgContent, `{"correct":"o1"}`)})
	require.NoError(t, err)
	assert.Equal(t, v1, res.CurrentVersion.ID, "belum terkunci → diubah di tempat")
	assert.JSONEq(t, `{"correct":"o1"}`, string(res.CurrentVersion.AnswerKey))

	require.NoError(t, f.svc.LockVersions(ctx, []uuid.UUID{v1}))
	res, err = f.svc.Update(ctx, f.teacherA, nil, q.ID, UpdateQuestionRequest{QuestionInput: f.input(pgContent, `{"correct":"o2"}`)})
	require.NoError(t, err)
	assert.NotEqual(t, v1, res.CurrentVersion.ID, "terkunci → versi baru")
	assert.Equal(t, 2, res.CurrentVersion.VersionNo)
	assert.JSONEq(t, `{"correct":"o1"}`, string(f.repo.versions[v1].AnswerKey), "versi terkunci tidak berubah")

	versions, err := f.svc.Versions(ctx, f.teacherA, nil, q.ID)
	require.NoError(t, err)
	assert.Len(t, versions, 2)
}

func TestStudentViewHasNoSecrets(t *testing.T) {
	f := newFixture()
	in := f.input(pgContent, `{"correct":"o2"}`)
	in.Explanation = "<p>Monitor adalah perangkat keluaran.</p>"
	in.Scoring = json.RawMessage(`{"mode":"all_or_nothing","wrong_penalty":0.25}`)
	q, err := f.svc.Create(context.Background(), f.teacherA, CreateQuestionRequest{TypeCode: "single_choice", QuestionInput: in})
	require.NoError(t, err)

	view, err := f.svc.Preview(context.Background(), f.teacherA, nil, q.ID, 3)
	require.NoError(t, err)
	b, err := json.Marshal(view)
	require.NoError(t, err)
	for _, secret := range []string{"answer_key", "scoring", "explanation", "correct", "wrong_penalty", "Monitor adalah"} {
		assert.NotContains(t, string(b), secret)
	}
	assert.Contains(t, string(b), `"o2"`, "opsi tetap ada")
}

func TestEssayRubricMustMatchPoints(t *testing.T) {
	f := newFixture()
	points := 5.0
	in := f.input(`{"prompt":"<p>Jelaskan</p>"}`, `{"rubric":[{"id":"k1","criterion":"Konsep","max_points":3}]}`)
	in.DefaultPoints = &points
	_, err := f.svc.Create(context.Background(), f.teacherA, CreateQuestionRequest{TypeCode: "essay", QuestionInput: in})
	requireCode(t, err, apperror.CodeValidation)

	points = 3
	_, err = f.svc.Create(context.Background(), f.teacherA, CreateQuestionRequest{TypeCode: "essay", QuestionInput: in})
	require.NoError(t, err)
}

func TestStimulusRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	st, err := f.svc.CreateStimulus(ctx, f.teacherA, StimulusRequest{Title: "Mangrove", Body: "<p>Teks</p><script>x</script>"})
	require.NoError(t, err)
	assert.NotContains(t, st.Body, "script")

	in := f.input(pgContent, `{"correct":"o2"}`)
	in.StimulusID = &st.ID
	q, err := f.svc.Create(ctx, f.teacherA, CreateQuestionRequest{TypeCode: "single_choice", QuestionInput: in})
	require.NoError(t, err)

	err = f.svc.DeleteStimulus(ctx, f.teacherA, nil, st.ID)
	requireCode(t, err, apperror.CodeConflict) // masih dipakai

	_, err = f.svc.UpdateStimulus(ctx, f.teacherB, nil, st.ID, StimulusRequest{Title: "X", Body: "<p>Y</p>"})
	requireCode(t, err, apperror.CodeForbidden) // bukan pembuat

	require.NoError(t, f.svc.LockVersions(ctx, []uuid.UUID{q.CurrentVersion.ID}))
	_, err = f.svc.UpdateStimulus(ctx, f.teacherA, nil, st.ID, StimulusRequest{Title: "X", Body: "<p>Y</p>"})
	requireCode(t, err, apperror.CodeConflict) // dipakai versi terkunci
}
