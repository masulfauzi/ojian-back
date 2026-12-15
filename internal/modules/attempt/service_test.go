package attempt

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/examtoken"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
)

// ---- fake ----

type fakeRepo struct {
	attempts    map[uuid.UUID]*Attempt
	answers     map[uuid.UUID][]AnswerRow
	participant *ParticipantState
	questions   []AnswerRow // template jawaban yang dibuat saat mulai
	saved       int
}

func (r *fakeRepo) MyExams(context.Context, uuid.UUID) ([]MyExamRow, error) { return nil, nil }

func (r *fakeRepo) Participant(context.Context, uuid.UUID, uuid.UUID) (*ParticipantState, error) {
	if r.participant == nil {
		return nil, ErrNotFound
	}
	cp := *r.participant
	return &cp, nil
}

func (r *fakeRepo) LockParticipant(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (r *fakeRepo) ActiveAttempt(_ context.Context, scheduleID, studentID uuid.UUID) (*Attempt, error) {
	for _, a := range r.attempts {
		if a.ScheduleID == scheduleID && a.StudentID == studentID && a.Status == StatusInProgress {
			return a, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) Start(_ context.Context, scheduleID, studentID uuid.UUID, _, _ *string) (*Attempt, error) {
	now := time.Now()
	a := &Attempt{ID: uuid.New(), ScheduleID: scheduleID, StudentID: studentID, AttemptNo: 1, Status: StatusInProgress,
		StartedAt: now, DeadlineAt: now.Add(time.Hour), GradingStatus: GradingPending, MaxScore: 10}
	r.attempts[a.ID] = a
	r.participant.Attempts++
	return a, nil
}

func (r *fakeRepo) CreateAnswers(_ context.Context, attemptID, _ uuid.UUID, _ bool) error {
	for _, q := range r.questions {
		q.AttemptID = attemptID
		r.answers[attemptID] = append(r.answers[attemptID], q)
	}
	return nil
}

func (r *fakeRepo) Find(_ context.Context, id uuid.UUID) (*Attempt, error) {
	a, ok := r.attempts[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *a
	return &cp, nil
}

func (r *fakeRepo) Answers(_ context.Context, id uuid.UUID) ([]AnswerRow, error) {
	return append([]AnswerRow(nil), r.answers[id]...), nil
}

func (r *fakeRepo) FindAnswer(_ context.Context, id, eq uuid.UUID) (*AnswerRow, error) {
	for _, a := range r.answers[id] {
		if a.ExamQuestionID == eq {
			cp := a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) SaveAnswer(_ context.Context, id, eq uuid.UUID, answer database.JSON, flagged *bool, _ time.Duration) (bool, error) {
	if r.attempts[id].Status != StatusInProgress {
		return false, nil
	}
	for i := range r.answers[id] {
		if r.answers[id][i].ExamQuestionID == eq {
			r.answers[id][i].Answer.Answer = answer
			if flagged != nil {
				r.answers[id][i].IsFlagged = *flagged
			}
		}
	}
	r.saved++
	return true, nil
}

func (r *fakeRepo) Submit(_ context.Context, id uuid.UUID, reason string) (bool, error) {
	a := r.attempts[id]
	if a.Status != StatusInProgress {
		return false, nil
	}
	now := time.Now()
	a.Status, a.SubmitReason, a.SubmittedAt = StatusSubmitted, &reason, &now
	return true, nil
}

func (r *fakeRepo) SweepTimeouts(context.Context, time.Duration, int) ([]uuid.UUID, error) {
	return nil, nil
}
func (r *fakeRepo) PendingGrading(context.Context, time.Duration, int) ([]uuid.UUID, error) {
	return nil, nil
}

func (r *fakeRepo) SaveGrades(_ context.Context, id uuid.UUID, updates []GradeUpdate) error {
	for _, u := range updates {
		for i := range r.answers[id] {
			a := &r.answers[id][i]
			if a.ExamQuestionID != u.ExamQuestionID {
				continue
			}
			if a.GradingStatus != AnswerGraded {
				a.GradingStatus = u.Status
			}
			a.AutoScore = u.AutoScore
		}
	}
	return nil
}

// RefreshTotals meniru SQL: final = COALESCE(manual, auto); status partial bila ada pending/needs_review.
func (r *fakeRepo) RefreshTotals(_ context.Context, id uuid.UUID) error {
	total, status := 0.0, GradingComplete
	for i := range r.answers[id] {
		a := &r.answers[id][i]
		a.FinalScore = a.AutoScore
		if a.ManualScore != nil {
			a.FinalScore = a.ManualScore
		}
		if a.FinalScore != nil {
			total += *a.FinalScore
		}
		if a.GradingStatus == AnswerPending || a.GradingStatus == AnswerNeedsReview {
			status = GradingPartial
		}
	}
	at := r.attempts[id]
	at.TotalScore, at.GradingStatus = &total, status
	pct := total * 100 / at.MaxScore
	at.ScorePercent = &pct
	return nil
}

func (r *fakeRepo) Void(_ context.Context, id, by uuid.UUID, reason string) (bool, error) {
	a := r.attempts[id]
	if a.Status == StatusVoided {
		return false, nil
	}
	now := time.Now()
	a.Status, a.VoidedBy, a.VoidedAt, a.VoidReason = StatusVoided, &by, &now, &reason
	return true, nil
}

func (r *fakeRepo) RecalcDeadlines(context.Context, uuid.UUID, *uuid.UUID) error { return nil }
func (r *fakeRepo) ExamQuestion(context.Context, uuid.UUID, uuid.UUID) (*ExamQuestionRef, error) {
	return nil, ErrNotFound
}
func (r *fakeRepo) Queue(context.Context, QueueFilter) ([]QueueRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) SetManualScore(_ context.Context, id, eq uuid.UUID, score float64, _ database.JSON, feedback *string, by uuid.UUID) error {
	for i := range r.answers[id] {
		a := &r.answers[id][i]
		if a.ExamQuestionID == eq {
			a.ManualScore, a.GradingStatus, a.Feedback, a.GradedBy = &score, AnswerGraded, feedback, &by
		}
	}
	return nil
}

func (r *fakeRepo) RegradeTargets(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, nil }
func (r *fakeRepo) OptionDistribution(context.Context, uuid.UUID, bool) ([]OptionCount, error) {
	return nil, nil
}
func (r *fakeRepo) ItemStats(context.Context, uuid.UUID) (*ItemStats, error) {
	return &ItemStats{}, nil
}

type fakeStudents map[uuid.UUID]*StudentRef

func (f fakeStudents) StudentByUser(_ context.Context, userID uuid.UUID) (*StudentRef, error) {
	if s, ok := f[userID]; ok {
		return s, nil
	}
	return nil, apperror.NotFound("Siswa tidak ditemukan")
}

type fakeSchedules struct {
	info     *ScheduleInfo
	adjusted []int16
}

func (f *fakeSchedules) Info(context.Context, uuid.UUID, uuid.UUID) (*ScheduleInfo, error) {
	cp := *f.info
	return &cp, nil
}

func (f *fakeSchedules) AdjustParticipant(_ context.Context, _, _, _ uuid.UUID, m, a int16) error {
	f.adjusted = append(f.adjusted, m, a)
	return nil
}

type fakeExams struct{}

func (fakeExams) Sections(context.Context, uuid.UUID, uuid.UUID) ([]SectionView, error) {
	return []SectionView{{No: 1, Title: "PG"}}, nil
}
func (fakeExams) ReplaceVersion(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error { return nil }

// fakeBank: kunci hanya ada di Keyed; Present tidak pernah memuatnya.
type fakeBank struct{ versions map[uuid.UUID]*KeyedVersion }

func (f fakeBank) Present(_ context.Context, id uuid.UUID, _ int32, _ bool) (*PresentedQuestion, error) {
	v := f.versions[id]
	return &PresentedQuestion{Type: v.Type, Content: v.Content}, nil
}

func (f fakeBank) Keyed(_ context.Context, id uuid.UUID) (*KeyedVersion, error) {
	return f.versions[id], nil
}
func (f fakeBank) Lock(context.Context, []uuid.UUID) error { return nil }

// fakeGrader: single_choice cocok dengan kunci {"correct":"x"}; essay manual; short_answer
// hibrida (tidak cocok → needs_review).
type fakeGrader struct{}

func (fakeGrader) ValidateAnswer(_ string, _, answer json.RawMessage) error {
	var a map[string]any
	if json.Unmarshal(answer, &a) != nil || a["selected"] == "zzz" {
		return apperror.Validation([]apperror.FieldError{{Field: "answer.selected", Message: "opsi tidak dikenal"}})
	}
	return nil
}

func (fakeGrader) Grade(typeCode string, _, key, _, answer json.RawMessage) (*GradeResult, error) {
	if len(answer) == 0 {
		return &GradeResult{Ratio: 0}, nil
	}
	switch typeCode {
	case "essay":
		return &GradeResult{Manual: true}, nil
	case "short_answer":
		return &GradeResult{NeedsReview: true}, nil
	}
	var k struct{ Correct string }
	var a struct{ Selected string }
	_ = json.Unmarshal(key, &k)
	_ = json.Unmarshal(answer, &a)
	if k.Correct == a.Selected {
		return &GradeResult{Ratio: 1}, nil
	}
	return &GradeResult{Ratio: 0}, nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fakeQueue struct{ ids []uuid.UUID }

func (q *fakeQueue) Enqueue(id uuid.UUID) { q.ids = append(q.ids, id) }

// ---- fixture ----

type fixture struct {
	svc       *Service
	repo      *fakeRepo
	schedules *fakeSchedules
	queue     *fakeQueue
	actor     identity.Identity
	student   *StudentRef
	eqChoice  uuid.UUID
	eqEssay   uuid.UUID
	eqShort   uuid.UUID
	now       time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{now: time.Now(), eqChoice: uuid.New(), eqEssay: uuid.New(), eqShort: uuid.New(), queue: &fakeQueue{}}
	school := uuid.New()
	f.student = &StudentRef{ID: uuid.New(), SchoolID: school}
	f.actor = identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleStudent}
	secret, err := examtoken.NewSecret()
	require.NoError(t, err)
	f.schedules = &fakeSchedules{info: &ScheduleInfo{ID: uuid.New(), SchoolID: school, ExamID: uuid.New(), Title: "PTS",
		Status: "published", StartsAt: f.now.Add(-time.Hour), EndsAt: f.now.Add(2 * time.Hour), MaxAttempts: 1,
		TokenEnabled: true, TokenLength: 6, TokenSecret: secret, ResultVisibility: "after_submit",
		ReviewVisibility: "hidden", Timezone: "Asia/Jayapura", EventStatus: "active"}}

	vChoice, vEssay, vShort := uuid.New(), uuid.New(), uuid.New()
	bank := fakeBank{versions: map[uuid.UUID]*KeyedVersion{
		vChoice: {ID: vChoice, Type: "single_choice", Content: json.RawMessage(`{"prompt":"p"}`), AnswerKey: json.RawMessage(`{"correct":"a"}`)},
		vEssay:  {ID: vEssay, Type: "essay", Content: json.RawMessage(`{"prompt":"e"}`), AnswerKey: json.RawMessage(`{"rubric":[{"id":"k1","max_points":3},{"id":"k2","max_points":3}]}`)},
		vShort:  {ID: vShort, Type: "short_answer", Content: json.RawMessage(`{"prompt":"s"}`), AnswerKey: json.RawMessage(`{}`)},
	}}
	row := func(eq, v uuid.UUID, typ string, pos int16, max float64) AnswerRow {
		return AnswerRow{Answer: Answer{ExamQuestionID: eq, Position: pos, ShuffleSeed: 42, MaxScore: max, GradingStatus: AnswerPending},
			QuestionVersionID: v, SectionNo: 1, TypeCode: typ}
	}
	f.repo = &fakeRepo{attempts: map[uuid.UUID]*Attempt{}, answers: map[uuid.UUID][]AnswerRow{},
		participant: &ParticipantState{Status: "eligible"},
		questions: []AnswerRow{row(f.eqChoice, vChoice, "single_choice", 1, 2), row(f.eqEssay, vEssay, "essay", 2, 4),
			row(f.eqShort, vShort, "short_answer", 3, 4)}}
	f.svc = NewService(f.repo, fakeStudents{f.actor.UserID: f.student}, f.schedules, fakeExams{}, bank, fakeGrader{}, noTx{})
	f.svc.queue = f.queue
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *fixture) token() string {
	return examtoken.TokenAt(f.schedules.info.TokenSecret, 6, nil, f.now)
}

// ---- test ----

func TestStartTokenAndResume(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sched := f.schedules.info.ID

	_, err := f.svc.Start(ctx, f.actor, sched, StartRequest{}, "10.0.0.1", "ua")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "token wajib")

	for i := 0; i < 5; i++ {
		_, err = f.svc.Start(ctx, f.actor, sched, StartRequest{Token: "AAAAAA"}, "10.0.0.1", "ua")
		require.True(t, apperror.HasCode(err, apperror.CodeValidation), "token salah ke-%d", i+1)
	}
	_, err = f.svc.Start(ctx, f.actor, sched, StartRequest{Token: f.token()}, "10.0.0.1", "ua")
	assert.True(t, apperror.HasCode(err, apperror.CodeTooManyRequests), "dibatasi setelah 5 kali salah")

	// Siswa lain dari IP yang sama (NAT laboratorium) tidak ikut terblokir.
	school := *f.actor.SchoolID
	other := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleStudent}
	f.svc.students = fakeStudents{f.actor.UserID: f.student, other.UserID: {ID: uuid.New(), SchoolID: school}}
	_, err = f.svc.Start(ctx, other, sched, StartRequest{Token: "AAAAAA"}, "10.0.0.1", "ua")
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "IP sama tidak langsung diblokir")

	f.svc.limiter = newLimiter()
	view, err := f.svc.Start(ctx, f.actor, sched, StartRequest{Token: f.token()}, "10.0.0.1", "ua")
	require.NoError(t, err)
	assert.Equal(t, StatusInProgress, view.Status)
	require.Len(t, view.Questions, 3)
	assert.Equal(t, "Asia/Jayapura", view.ServerTime.Location().String())
	assert.Positive(t, view.RemainingSeconds)

	// DTO siswa tidak memuat kunci.
	raw, _ := json.Marshal(view)
	assert.NotContains(t, string(raw), "correct")
	assert.NotContains(t, string(raw), "rubric")

	// Mulai lagi (mis. login ulang) → pengerjaan yang sama, tanpa token.
	again, err := f.svc.Start(ctx, f.actor, sched, StartRequest{}, "10.0.0.2", "ua")
	require.NoError(t, err)
	assert.Equal(t, view.ID, again.ID)
	assert.Len(t, f.repo.attempts, 1)
}

func TestStartRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.schedules.info.TokenEnabled = false
	sched := f.schedules.info.ID

	// Event ujian ditutup atau belum aktif: tidak bisa mulai.
	for _, st := range []string{"closed", "awaiting_payment"} {
		f.schedules.info.EventStatus = st
		_, err := f.svc.Start(ctx, f.actor, sched, StartRequest{}, "", "")
		ae, ok := apperror.As(err)
		require.True(t, ok, "event %s", st)
		assert.Equal(t, apperror.CodeExamEventNotActive, ae.Code, "event %s", st)
		assert.Equal(t, 409, ae.HTTPStatus())
		assert.Equal(t, "EXAM_EVENT_NOT_ACTIVE", ae.PublicCode(), "kode dikirim ke klien")
	}
	f.schedules.info.EventStatus = "active"

	f.schedules.info.StartsAt = f.now.Add(time.Minute)
	_, err := f.svc.Start(ctx, f.actor, sched, StartRequest{}, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "belum dimulai")
	f.schedules.info.StartsAt = f.now.Add(-time.Hour)

	f.repo.participant.Attempts = 1
	_, err = f.svc.Start(ctx, f.actor, sched, StartRequest{}, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "kesempatan habis")
	f.repo.participant.Attempts = 0

	f.repo.participant.Status = "excluded"
	_, err = f.svc.Start(ctx, f.actor, sched, StartRequest{}, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))

	f.repo.participant = nil
	_, err = f.svc.Start(ctx, f.actor, sched, StartRequest{}, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound), "bukan peserta")

	teacher := identity.Identity{UserID: uuid.New(), SchoolID: f.actor.SchoolID, RoleCode: identity.RoleTeacher}
	_, err = f.svc.Start(ctx, teacher, sched, StartRequest{}, "", "")
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "bukan akun siswa")
}

func (f *fixture) started(t *testing.T) *AttemptView {
	t.Helper()
	f.schedules.info.TokenEnabled = false
	v, err := f.svc.Start(context.Background(), f.actor, f.schedules.info.ID, StartRequest{}, "", "")
	require.NoError(t, err)
	return v
}

func TestSaveAnswerRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	v := f.started(t)

	flag := true
	res, err := f.svc.SaveAnswer(ctx, f.actor, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`{"selected":"a"}`), IsFlagged: &flag})
	require.NoError(t, err)
	assert.True(t, res.IsFlagged)

	_, err = f.svc.SaveAnswer(ctx, f.actor, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`{"selected":"zzz"}`)})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "divalidasi grader")

	_, err = f.svc.SaveAnswer(ctx, f.actor, v.ID, uuid.New(), SaveAnswerRequest{Answer: json.RawMessage(`{"selected":"a"}`)})
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	// Siswa lain → 404.
	school := *f.actor.SchoolID
	other := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleStudent}
	f.svc.students = fakeStudents{f.actor.UserID: f.student, other.UserID: {ID: uuid.New(), SchoolID: school}}
	_, err = f.svc.SaveAnswer(ctx, other, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`null`)})
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	// Lewat deadline + toleransi 10 detik → ditolak; dalam toleransi masih diterima.
	deadline := f.repo.attempts[v.ID].DeadlineAt
	f.now = deadline.Add(5 * time.Second)
	_, err = f.svc.SaveAnswer(ctx, f.actor, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`null`)})
	require.NoError(t, err)
	f.now = deadline.Add(11 * time.Second)
	_, err = f.svc.SaveAnswer(ctx, f.actor, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`null`)})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
}

func TestSubmitGradeScoreAndResult(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	v := f.started(t)

	for eq, ans := range map[uuid.UUID]string{f.eqChoice: `{"selected":"a"}`, f.eqEssay: `{"html":"<p>x</p>"}`, f.eqShort: `{"text":"y"}`} {
		_, err := f.svc.SaveAnswer(ctx, f.actor, v.ID, eq, SaveAnswerRequest{Answer: json.RawMessage(ans)})
		require.NoError(t, err)
	}
	sum, err := f.svc.Submit(ctx, f.actor, v.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusSubmitted, sum.Status)
	assert.Equal(t, []uuid.UUID{v.ID}, f.queue.ids, "penilaian diantrikan")
	_, err = f.svc.Submit(ctx, f.actor, v.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
	_, err = f.svc.SaveAnswer(ctx, f.actor, v.ID, f.eqChoice, SaveAnswerRequest{Answer: json.RawMessage(`null`)})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))

	require.NoError(t, f.svc.GradeAttempt(ctx, v.ID))
	byEq := map[uuid.UUID]AnswerRow{}
	for _, a := range f.repo.answers[v.ID] {
		byEq[a.ExamQuestionID] = a
	}
	assert.Equal(t, AnswerAutoGraded, byEq[f.eqChoice].GradingStatus)
	assert.Equal(t, 2.0, *byEq[f.eqChoice].AutoScore)
	assert.Equal(t, AnswerPending, byEq[f.eqEssay].GradingStatus, "uraian menunggu guru")
	assert.Nil(t, byEq[f.eqEssay].AutoScore)
	assert.Equal(t, AnswerNeedsReview, byEq[f.eqShort].GradingStatus)
	assert.Equal(t, GradingPartial, f.repo.attempts[v.ID].GradingStatus)

	// Hasil: after_submit, tetapi penilaian belum selesai → menunggu penilaian.
	res, err := f.svc.Result(ctx, f.actor, v.ID)
	require.NoError(t, err)
	assert.False(t, res.ScoreVisible)
	assert.Equal(t, "Menunggu penilaian", res.Message)

	teacher := identity.Identity{UserID: uuid.New(), SchoolID: f.actor.SchoolID, RoleCode: identity.RoleTeacher}
	f.repo.attempts[v.ID].SchoolID = *f.actor.SchoolID
	_, err = f.svc.Score(ctx, teacher, nil, v.ID, f.eqEssay, ScoreRequest{Criteria: map[string]float64{"k1": 4, "k2": 1}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "nilai kriteria melebihi maksimal")
	_, err = f.svc.Score(ctx, teacher, nil, v.ID, f.eqEssay, ScoreRequest{Criteria: map[string]float64{"k1": 3}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "semua kriteria wajib")
	// Rubrik total 6, bobot di paket 4 → diskalakan: (3+1.5)/6×4 = 3.
	sc, err := f.svc.Score(ctx, teacher, nil, v.ID, f.eqEssay, ScoreRequest{Criteria: map[string]float64{"k1": 3, "k2": 1.5}, Feedback: "baik"})
	require.NoError(t, err)
	assert.Equal(t, 3.0, sc.ManualScore)
	assert.Equal(t, GradingPartial, sc.AttemptGradingStatus, "isian singkat masih perlu diperiksa")

	_, err = f.svc.Score(ctx, teacher, nil, v.ID, f.eqShort, ScoreRequest{Score: ptr(5)})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "melebihi bobot")
	sc, err = f.svc.Score(ctx, teacher, nil, v.ID, f.eqShort, ScoreRequest{Score: ptr(4)})
	require.NoError(t, err)
	assert.Equal(t, GradingComplete, sc.AttemptGradingStatus)
	assert.Equal(t, 9.0, *sc.AttemptTotalScore)

	// Penilaian ulang tidak menimpa skor guru.
	require.NoError(t, f.svc.GradeAttempt(ctx, v.ID))
	assert.Equal(t, 9.0, *f.repo.attempts[v.ID].TotalScore)
	assert.Equal(t, GradingComplete, f.repo.attempts[v.ID].GradingStatus)

	res, err = f.svc.Result(ctx, f.actor, v.ID)
	require.NoError(t, err)
	assert.True(t, res.ScoreVisible)
	assert.Equal(t, 9.0, *res.TotalScore)
	assert.Empty(t, res.Review, "review_visibility hidden")

	// Visibilitas manual: skor disembunyikan sampai hasil dipublikasikan; pembahasan ikut.
	f.schedules.info.ResultVisibility, f.schedules.info.ReviewVisibility = "manual", "manual"
	res, err = f.svc.Result(ctx, f.actor, v.ID)
	require.NoError(t, err)
	assert.False(t, res.ScoreVisible)
	published := f.now
	f.schedules.info.ResultsPublishedAt = &published
	res, err = f.svc.Result(ctx, f.actor, v.ID)
	require.NoError(t, err)
	assert.True(t, res.ScoreVisible)
	require.Len(t, res.Review, 3)
	assert.JSONEq(t, `{"correct":"a"}`, string(res.Review[0].AnswerKey))
}

func TestProctorActions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	v := f.started(t)
	f.repo.attempts[v.ID].SchoolID = *f.actor.SchoolID
	proctor := identity.Identity{UserID: uuid.New(), SchoolID: f.actor.SchoolID, RoleCode: identity.RoleTeacher}

	_, err := f.svc.ExtraTime(ctx, proctor, nil, v.ID, ExtraTimeRequest{Minutes: 10})
	require.NoError(t, err)
	assert.Equal(t, []int16{10, 0}, f.schedules.adjusted)

	otherSchool := uuid.New()
	outsider := identity.Identity{UserID: uuid.New(), SchoolID: &otherSchool, RoleCode: identity.RoleSchoolAdmin}
	_, err = f.svc.ForceSubmit(ctx, outsider, nil, v.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	sum, err := f.svc.ForceSubmit(ctx, proctor, nil, v.ID)
	require.NoError(t, err)
	assert.Equal(t, ReasonForced, *sum.SubmitReason)

	sum, err = f.svc.Void(ctx, proctor, nil, v.ID, VoidRequest{Reason: "Listrik padam"})
	require.NoError(t, err)
	assert.Equal(t, StatusVoided, sum.Status)
	assert.Equal(t, "Listrik padam", *sum.VoidReason)
	assert.Equal(t, []int16{10, 0, 0, 1}, f.schedules.adjusted, "kesempatan tambahan")
	_, err = f.svc.Void(ctx, proctor, nil, v.ID, VoidRequest{Reason: "lagi"})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
}

func TestVersionSeedDeterministic(t *testing.T) {
	v1, v2 := uuid.New(), uuid.New()
	assert.Equal(t, versionSeed(42, v1), versionSeed(42, v1))
	assert.NotEqual(t, versionSeed(42, v1), versionSeed(42, v2))
	assert.NotEqual(t, versionSeed(42, v1), versionSeed(43, v1))
}

func ptr(v float64) *float64 { return &v }

func newLimiter() *ratelimit.Limiter { return ratelimit.New(5, time.Minute) }
