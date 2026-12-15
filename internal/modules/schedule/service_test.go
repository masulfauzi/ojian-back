package schedule

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/examtoken"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct {
	schedules    map[uuid.UUID]*Schedule
	participants map[uuid.UUID][]Participant
	classes      map[uuid.UUID][]uuid.UUID
	attempts     map[uuid.UUID]int64
	classMembers []uuid.UUID // siswa di kelas target (untuk sync)
	remedial     []Participant
	registered   map[uuid.UUID]bool // peserta event (exam_event_students)
	unregistered int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{schedules: map[uuid.UUID]*Schedule{}, participants: map[uuid.UUID][]Participant{},
		classes: map[uuid.UUID][]uuid.UUID{}, attempts: map[uuid.UUID]int64{}, registered: map[uuid.UUID]bool{}}
}

func (r *fakeRepo) Create(_ context.Context, s *Schedule) error {
	s.ID = uuid.New()
	cp := *s
	r.schedules[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error) {
	s, ok := r.schedules[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return &ScheduleRow{Schedule: *s, Timezone: "Asia/Makassar"}, nil
}

func (r *fakeRepo) FindForUpdate(ctx context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error) {
	return r.Find(ctx, schoolID, id)
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]ScheduleRow, int64, error) {
	return nil, 0, nil
}

func (r *fakeRepo) Update(_ context.Context, s *Schedule) error {
	cp := *s
	r.schedules[s.ID] = &cp
	return nil
}

func (r *fakeRepo) UpdateFields(_ context.Context, _, id uuid.UUID, f map[string]any) error {
	s := r.schedules[id]
	for k, v := range f {
		switch k {
		case "status":
			s.Status = v.(string)
		case "ends_at":
			s.EndsAt = v.(time.Time)
		case "token_secret":
			s.TokenSecret = v.([]byte)
		case "results_published_at":
			t := v.(time.Time)
			s.ResultsPublishedAt = &t
		}
	}
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.schedules, id)
	return nil
}

func (r *fakeRepo) AttemptCount(_ context.Context, id uuid.UUID) (int64, error) {
	return r.attempts[id], nil
}
func (r *fakeRepo) QuestionCount(context.Context, uuid.UUID) (int, error) { return 10, nil }

func (r *fakeRepo) Classes(_ context.Context, id uuid.UUID) ([]ClassRef, error) {
	out := []ClassRef{}
	for _, c := range r.classes[id] {
		out = append(out, ClassRef{ID: c, Name: "X-1"})
	}
	return out, nil
}

func (r *fakeRepo) ReplaceClasses(_ context.Context, id uuid.UUID, items []ScheduleClass) error {
	r.classes[id] = nil
	for _, c := range items {
		r.classes[id] = append(r.classes[id], c.ClassID)
	}
	return nil
}

func (r *fakeRepo) Conflicts(context.Context, []uuid.UUID, uuid.UUID, time.Time, time.Time) ([]Conflict, error) {
	return []Conflict{{ID: uuid.New(), Title: "PTS Matematika"}}, nil
}

func (r *fakeRepo) Participants(_ context.Context, id uuid.UUID) ([]ParticipantRow, error) {
	out := []ParticipantRow{}
	for _, p := range r.participants[id] {
		out = append(out, ParticipantRow{Participant: p})
	}
	return out, nil
}

func (r *fakeRepo) PreviewParticipants(context.Context, uuid.UUID) ([]ParticipantRow, error) {
	return []ParticipantRow{}, nil
}

func (r *fakeRepo) FindParticipant(_ context.Context, id, studentID uuid.UUID) (*Participant, error) {
	for _, p := range r.participants[id] {
		if p.StudentID == studentID {
			cp := p
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) CreateParticipants(_ context.Context, items []Participant) error {
	for _, p := range items {
		r.participants[p.ScheduleID] = append(r.participants[p.ScheduleID], p)
	}
	return nil
}

func (r *fakeRepo) UpdateParticipant(_ context.Context, p *Participant) error {
	for i, x := range r.participants[p.ScheduleID] {
		if x.StudentID == p.StudentID {
			r.participants[p.ScheduleID][i] = *p
		}
	}
	return nil
}

func (r *fakeRepo) SyncParticipants(_ context.Context, id uuid.UUID) (int64, error) {
	if len(r.classes[id]) == 0 {
		return 0, nil
	}
	var n int64
	for _, st := range r.classMembers {
		if _, err := r.FindParticipant(context.Background(), id, st); err == nil {
			continue
		}
		r.participants[id] = append(r.participants[id], Participant{ScheduleID: id, StudentID: st, Source: SourceClass, Status: ParticipantEligible})
		n++
	}
	return n, nil
}

func (r *fakeRepo) UnregisteredCount(context.Context, uuid.UUID) (int64, error) {
	return r.unregistered, nil
}

func (r *fakeRepo) EventStudent(_ context.Context, _, studentID uuid.UUID) (bool, error) {
	return r.registered[studentID], nil
}

func (r *fakeRepo) EligibleCount(_ context.Context, id uuid.UUID) (int64, error) {
	var n int64
	for _, p := range r.participants[id] {
		if p.Status == ParticipantEligible {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) StudentActive(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, *uuid.UUID, error) {
	return true, nil, nil
}

func (r *fakeRepo) RemedialCandidates(context.Context, uuid.UUID, *float64) ([]Participant, error) {
	return append([]Participant(nil), r.remedial...), nil
}

func (r *fakeRepo) Monitor(context.Context, uuid.UUID) ([]MonitorRow, error) { return nil, nil }

func (r *fakeRepo) Results(context.Context, uuid.UUID, string) ([]ResultRow, error) {
	p1, p2 := 80.0, 60.0
	return []ResultRow{{ScorePercent: &p1, GradingStatus: "complete"}, {ScorePercent: &p2, GradingStatus: "partial"}}, nil
}

type fakeExams map[uuid.UUID]string

func (f fakeExams) ExamStatus(_ context.Context, _, id uuid.UUID) (string, error) {
	st, ok := f[id]
	if !ok {
		return "", apperror.NotFound("Paket ujian tidak ditemukan")
	}
	return st, nil
}

type fakeEvents map[uuid.UUID]*EventInfo

func (f fakeEvents) Event(_ context.Context, _, id uuid.UUID) (*EventInfo, error) {
	ev, ok := f[id]
	if !ok {
		return nil, apperror.NotFound("Event ujian tidak ditemukan")
	}
	cp := *ev
	return &cp, nil
}

type fakeDeadlines struct{ calls []*uuid.UUID }

func (f *fakeDeadlines) RecalcDeadlines(_ context.Context, _ uuid.UUID, studentID *uuid.UUID) error {
	f.calls = append(f.calls, studentID)
	return nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fixture struct {
	svc       *Service
	repo      *fakeRepo
	deadlines *fakeDeadlines
	school    uuid.UUID
	teacher   identity.Identity
	exam      uuid.UUID
	semester  uuid.UUID
	event     *EventInfo
	class     uuid.UUID // kelas sasaran event
	now       time.Time
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), deadlines: &fakeDeadlines{}, school: uuid.New(), exam: uuid.New(),
		semester: uuid.New(), now: time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC)}
	f.teacher = identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleTeacher}
	f.class = uuid.New()
	// now = 10 Mar 2025 08:00 WITA; event 10–20 Mar (zona Asia/Makassar).
	f.event = &EventInfo{ID: uuid.New(), SemesterID: f.semester, AcademicYearID: uuid.New(), Name: "PTS Genap",
		Status: "active", StartsOn: date.MustParse("2025-03-10"), EndsOn: date.MustParse("2025-03-20"),
		Timezone: "Asia/Makassar", ClassIDs: []uuid.UUID{f.class}}
	f.svc = NewService(f.repo, fakeExams{f.exam: "published"}, fakeEvents{f.event.ID: f.event}, f.deadlines, noTx{})
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *fixture) request() ScheduleRequest {
	return ScheduleRequest{ExamID: f.exam, ExamEventID: f.event.ID, Title: "PTS Informatika",
		StartsAt: f.now.Add(time.Hour), EndsAt: f.now.Add(3 * time.Hour), DurationMinutes: 90}
}

func TestScheduleCreateDefaultsAndValidation(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	res, err := f.svc.Create(ctx, f.teacher, f.request())
	require.NoError(t, err)
	assert.Equal(t, StatusDraft, res.Status)
	assert.Equal(t, CategoryMain, res.Category)
	assert.Equal(t, f.event.ID, res.ExamEventID)
	assert.Equal(t, f.semester, res.SemesterID, "semester diambil dari event")
	assert.Equal(t, f.event.AcademicYearID, res.AcademicYearID)
	assert.True(t, res.HardDeadline)
	assert.Equal(t, int16(1), res.MaxAttempts)
	assert.Equal(t, "best", res.ScorePolicy)
	assert.Equal(t, "hidden", res.ResultVisibility)
	assert.Equal(t, "upcoming", res.TimeState)
	assert.Equal(t, "Asia/Makassar", res.Timezone)
	_, offset := res.StartsAt.Zone()
	assert.Equal(t, 8*3600, offset, "waktu ditampilkan menurut zona waktu sekolah (WITA)")

	req := f.request()
	req.DurationMinutes = 200 // > rentang 2 jam dengan hard_deadline
	_, err = f.svc.Create(ctx, f.teacher, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	req = f.request()
	req.ExamID = uuid.New()
	_, err = f.svc.Create(ctx, f.teacher, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "paket tidak ditemukan")

	draftExam := uuid.New()
	f.svc.exams = fakeExams{draftExam: "draft"}
	req = f.request()
	req.ExamID = draftExam
	_, err = f.svc.Create(ctx, f.teacher, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "paket belum dipublikasikan")
}

func TestScheduleTokenToggle(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	req := f.request()
	req.TokenEnabled = true
	rot := int16(5)
	req.TokenRotateMinutes = &rot
	res, err := f.svc.Create(ctx, f.teacher, req)
	require.NoError(t, err)
	secret := f.repo.schedules[res.ID].TokenSecret
	require.Len(t, secret, 32)

	tok, err := f.svc.Token(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Len(t, tok.Token, 6)
	require.NotNil(t, tok.SecondsLeft)
	five := 5
	assert.True(t, examtoken.Verify(secret, 6, &five, tok.Token, f.now))

	// Simpan ulang dengan token tetap aktif: rahasia tidak berubah.
	_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, req)
	require.NoError(t, err)
	assert.Equal(t, secret, f.repo.schedules[res.ID].TokenSecret)

	regen, err := f.svc.RegenerateToken(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.NotEqual(t, secret, f.repo.schedules[res.ID].TokenSecret)
	assert.NotEmpty(t, regen.Token)

	req.TokenEnabled = false
	_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, req)
	require.NoError(t, err)
	assert.Nil(t, f.repo.schedules[res.ID].TokenSecret)
	assert.Nil(t, f.repo.schedules[res.ID].TokenRotateMinutes)
	_, err = f.svc.Token(ctx, f.teacher, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest))
}

func TestSchedulePublishAndChangeRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	req := f.request()
	res, err := f.svc.Create(ctx, f.teacher, req)
	require.NoError(t, err)

	// Tanpa peserta → ditolak.
	_, err = f.svc.Publish(ctx, f.teacher, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest))
	f.repo.schedules[res.ID].Status = StatusDraft // transaksi dibatalkan

	classes, err := f.svc.SetClasses(ctx, f.teacher, nil, res.ID, ClassesRequest{ClassIDs: []uuid.UUID{f.class}})
	require.NoError(t, err)
	assert.Len(t, classes.Warnings, 1, "peringatan bentrok dikembalikan")
	f.repo.classMembers = []uuid.UUID{uuid.New(), uuid.New()}

	// Guru lain tidak boleh mempublikasikan.
	other := identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleTeacher}
	_, err = f.svc.Publish(ctx, other, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))

	pub, err := f.svc.Publish(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusPublished, pub.Status)
	assert.Len(t, f.repo.participants[res.ID], 2)
	assert.True(t, apperror.HasCode(f.svc.Delete(ctx, f.teacher, nil, res.ID), apperror.CodeConflict))

	// Sebelum ada pengerjaan: starts_at masih boleh diubah.
	req.StartsAt = req.StartsAt.Add(10 * time.Minute)
	_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, req)
	require.NoError(t, err)

	// Paket tidak dapat diganti setelah publikasi.
	changed := req
	changed.ExamID = uuid.New()
	_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, changed)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))

	// Setelah ada pengerjaan: aturan 4.
	f.repo.attempts[res.ID] = 1
	cases := map[string]func(r *ScheduleRequest){
		"starts_at":         func(r *ScheduleRequest) { r.StartsAt = r.StartsAt.Add(time.Minute) },
		"ends_at":           func(r *ScheduleRequest) { r.EndsAt = r.EndsAt.Add(-time.Minute) },
		"duration_minutes":  func(r *ScheduleRequest) { r.DurationMinutes = 60 },
		"shuffle_questions": func(r *ScheduleRequest) { r.ShuffleQuestions = true },
		"token_enabled":     func(r *ScheduleRequest) { r.TokenEnabled = true },
		"max_attempts":      func(r *ScheduleRequest) { r.MaxAttempts = 2; r.ScorePolicy = "best" },
	}
	for field, mutate := range cases {
		r := req
		mutate(&r)
		if field == "max_attempts" {
			// naik boleh
			_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, r)
			require.NoError(t, err, field)
			r.MaxAttempts = 1 // turun ditolak
			req.MaxAttempts = 2
		}
		_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, r)
		ae, ok := apperror.As(err)
		require.True(t, ok, field)
		require.Equal(t, apperror.CodeValidation, ae.Code, field)
		assert.Equal(t, field, ae.Fields[0].Field)
	}

	// ends_at diperpanjang dan visibilitas hasil tetap boleh; deadline dihitung ulang.
	ok := req
	ok.EndsAt = ok.EndsAt.Add(30 * time.Minute)
	ok.ResultVisibility = VisibilityAfterSubmit
	upd, err := f.svc.Update(ctx, f.teacher, nil, res.ID, ok)
	require.NoError(t, err)
	assert.Equal(t, VisibilityAfterSubmit, upd.ResultVisibility)
	require.Len(t, f.deadlines.calls, 1)
	assert.Nil(t, f.deadlines.calls[0], "semua peserta")

	_, err = f.svc.Extend(ctx, f.teacher, nil, res.ID, ExtendRequest{EndsAt: ok.EndsAt.Add(-time.Minute)})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "extend hanya memperpanjang")
	_, err = f.svc.Extend(ctx, f.teacher, nil, res.ID, ExtendRequest{EndsAt: ok.EndsAt.Add(time.Hour)})
	require.NoError(t, err)
	assert.Len(t, f.deadlines.calls, 2)

	// Tambahan waktu peserta memperbarui deadline peserta itu.
	st := f.repo.participants[res.ID][0].StudentID
	ten := int16(10)
	p, err := f.svc.UpdateParticipant(ctx, f.teacher, nil, res.ID, st, UpdateParticipantRequest{ExtraTimeMinutes: &ten})
	require.NoError(t, err)
	assert.Equal(t, int16(10), p.ExtraTimeMinutes)
	require.Len(t, f.deadlines.calls, 3)
	assert.Equal(t, st, *f.deadlines.calls[2])

	// Pengawas menambah kesempatan (void) lewat AdjustParticipant.
	f.repo.participants[res.ID][0].SchoolID = f.school
	require.NoError(t, f.svc.AdjustParticipant(ctx, f.school, res.ID, st, 0, 1))
	got, _ := f.repo.FindParticipant(ctx, res.ID, st)
	assert.Equal(t, int16(1), got.ExtraAttempts)
	assert.Len(t, f.deadlines.calls, 3, "tanpa tambahan waktu tidak menghitung ulang deadline")

	cancelled, err := f.svc.Cancel(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusCancelled, cancelled.Status)
	_, err = f.svc.Update(ctx, f.teacher, nil, res.ID, ok)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
}

func TestScheduleRemedialAndResults(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	res, err := f.svc.Create(ctx, f.teacher, f.request())
	require.NoError(t, err)

	remReq := RemedialRequest{StartsAt: f.now.Add(48 * time.Hour), EndsAt: f.now.Add(50 * time.Hour)}
	_, err = f.svc.Remedial(ctx, f.teacher, nil, res.ID, remReq)
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "jadwal asal belum dipublikasikan")

	f.repo.schedules[res.ID].Status = StatusPublished
	_, err = f.svc.Remedial(ctx, f.teacher, nil, res.ID, remReq)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "tanpa KKM, threshold wajib")

	kkm := 75.0
	remReq.Threshold = &kkm
	_, err = f.svc.Remedial(ctx, f.teacher, nil, res.ID, remReq)
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "tidak ada siswa remedial")

	st := uuid.New()
	f.repo.remedial = []Participant{{StudentID: st, SchoolID: f.school}}
	rem, err := f.svc.Remedial(ctx, f.teacher, nil, res.ID, remReq)
	require.NoError(t, err)
	assert.Equal(t, CategoryRemedial, rem.Category)
	assert.Equal(t, StatusDraft, rem.Status)
	require.NotNil(t, rem.RemedialOfScheduleID)
	assert.Equal(t, res.ID, *rem.RemedialOfScheduleID)
	assert.Equal(t, 75.0, *rem.PassingScore)
	require.Len(t, f.repo.participants[rem.ID], 1)
	assert.Equal(t, SourceManual, f.repo.participants[rem.ID][0].Source)

	f.repo.schedules[res.ID].PassingScore = &kkm
	results, err := f.svc.Results(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, results.Summary.Submitted)
	assert.Equal(t, 1, results.Summary.Passed)
	assert.Equal(t, 1, results.Summary.Pending)
	assert.Equal(t, 70.0, *results.Summary.Average)
	assert.True(t, *results.Items[0].Passed)
	assert.False(t, *results.Items[1].Passed)
}

func TestScheduleIsolation(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	res, err := f.svc.Create(ctx, f.teacher, f.request())
	require.NoError(t, err)

	otherSchool := uuid.New()
	outsider := identity.Identity{UserID: uuid.New(), SchoolID: &otherSchool, RoleCode: identity.RoleSchoolAdmin}
	_, err = f.svc.Get(ctx, outsider, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))
	_, err = f.svc.Token(ctx, outsider, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	admin := identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleSchoolAdmin}
	require.NoError(t, f.svc.Delete(ctx, admin, nil, res.ID), "admin sekolah mengelola jadwal guru")
}

func TestScheduleEventRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	// Event tidak ditemukan.
	req := f.request()
	req.ExamEventID = uuid.New()
	_, err := f.svc.Create(ctx, f.teacher, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	// Di luar rentang event (zona waktu sekolah): 9 Mar 23:30 WITA dan 21 Mar 00:30 WITA ditolak,
	// 20 Mar 22:00–24:00 WITA masih boleh.
	wita := time.FixedZone("WITA", 8*3600)
	for name, win := range map[string][2]time.Time{
		"sebelum mulai": {time.Date(2025, 3, 9, 23, 30, 0, 0, wita), time.Date(2025, 3, 10, 2, 0, 0, 0, wita)},
		"setelah akhir": {time.Date(2025, 3, 20, 23, 0, 0, 0, wita), time.Date(2025, 3, 21, 0, 30, 0, 0, wita)},
	} {
		r := f.request()
		r.StartsAt, r.EndsAt = win[0], win[1]
		_, err = f.svc.Create(ctx, f.teacher, r)
		ae, ok := apperror.As(err)
		require.True(t, ok, name)
		assert.Equal(t, apperror.CodeValidation, ae.Code, name)
		assert.Equal(t, "starts_at", ae.Fields[0].Field, name)
	}
	r := f.request()
	r.StartsAt, r.EndsAt = time.Date(2025, 3, 20, 22, 0, 0, 0, wita), time.Date(2025, 3, 21, 0, 0, 0, 0, wita)
	res, err := f.svc.Create(ctx, f.teacher, r)
	require.NoError(t, err, "batas akhir = awal hari setelah ends_on")

	// Perpanjangan melewati akhir event ditolak.
	_, err = f.svc.Extend(ctx, f.teacher, nil, res.ID, ExtendRequest{EndsAt: r.EndsAt.Add(time.Minute)})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	// Kelas di luar kelas sasaran event ditolak.
	_, err = f.svc.SetClasses(ctx, f.teacher, nil, res.ID, ClassesRequest{ClassIDs: []uuid.UUID{f.class, uuid.New()}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	_, err = f.svc.SetClasses(ctx, f.teacher, nil, res.ID, ClassesRequest{ClassIDs: []uuid.UUID{f.class}})
	require.NoError(t, err)

	// Peserta manual harus sudah terdaftar di event.
	st := uuid.New()
	_, err = f.svc.AddParticipant(ctx, f.teacher, nil, res.ID, AddParticipantRequest{StudentID: st})
	assert.True(t, apperror.HasCode(err, CodeParticipantNotRegistered))
	f.repo.registered[st] = true
	_, err = f.svc.AddParticipant(ctx, f.teacher, nil, res.ID, AddParticipantRequest{StudentID: st})
	require.NoError(t, err)

	// Event belum aktif / ditutup: membuat dan mempublikasikan ditolak.
	f.event.Status = "awaiting_payment"
	_, err = f.svc.Create(ctx, f.teacher, f.request())
	assert.True(t, apperror.HasCode(err, CodeEventNotActive))
	f.event.Status = "closed"
	_, err = f.svc.Publish(ctx, f.teacher, nil, res.ID)
	assert.True(t, apperror.HasCode(err, CodeEventNotActive))
	f.event.Status = "active"
	pub, err := f.svc.Publish(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusPublished, pub.Status)

	// Sync melaporkan siswa kelas target yang belum terdaftar di event.
	f.repo.unregistered = 2
	sync, err := f.svc.SyncParticipants(ctx, f.teacher, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(2), sync.Unregistered)
}

// Kepala Sekolah melihat semua jadwal, tetapi tidak dapat mengubah, termasuk jadwal buatannya sendiri
// saat berperan sebagai guru.
func TestSchedulePrincipalReadOnly(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	res, err := f.svc.Create(ctx, f.teacher, f.request())
	require.NoError(t, err)
	assert.True(t, res.CanEdit)

	same, other := f.teacher, f.teacher
	same.RoleCode, other.RoleCode, other.UserID = identity.RolePrincipal, identity.RolePrincipal, uuid.New()
	for _, p := range []identity.Identity{same, other} {
		got, err := f.svc.Get(ctx, p, nil, res.ID)
		require.NoError(t, err)
		assert.False(t, got.CanEdit)
		_, err = f.svc.Update(ctx, p, nil, res.ID, f.request())
		assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
		_, err = f.svc.Publish(ctx, p, nil, res.ID)
		assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
		assert.True(t, apperror.HasCode(f.svc.Delete(ctx, p, nil, res.ID), apperror.CodeForbidden))
	}
}
