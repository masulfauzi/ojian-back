package attempt

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/examtoken"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/ratelimit"
)

const (
	// answerTolerance: jawaban yang sedang dikirim saat waktu habis masih diterima (aturan 7).
	answerTolerance = 10 * time.Second
	maxAnswerBytes  = 100 * 1024
)

// StudentRef adalah identitas siswa dari akun yang login (modul student).
type StudentRef struct {
	ID       uuid.UUID
	SchoolID uuid.UUID
}

// StudentResolver memetakan akun ke data siswa; apperror NotFound bila akun bukan siswa.
type StudentResolver interface {
	StudentByUser(ctx context.Context, userID uuid.UUID) (*StudentRef, error)
}

// ScheduleInfo adalah pengaturan jadwal yang dibutuhkan pengerjaan (modul schedule).
type ScheduleInfo struct {
	ID                 uuid.UUID
	SchoolID           uuid.UUID
	ExamID             uuid.UUID
	Title              string
	Status             string
	StartsAt           time.Time
	EndsAt             time.Time
	ShuffleOptions     bool
	TokenEnabled       bool
	TokenLength        int16
	TokenRotateMinutes *int16
	TokenSecret        []byte
	MaxAttempts        int16
	ShuffleQuestions   bool
	PassingScore       *float64
	ResultVisibility   string
	ReviewVisibility   string
	ResultsPublishedAt *time.Time
	Timezone           string
	// EventStatus: status event ujian induk; pengerjaan baru hanya bila active.
	EventStatus string
}

type Schedules interface {
	// Info mengembalikan jadwal atau apperror NotFound.
	Info(ctx context.Context, schoolID, scheduleID uuid.UUID) (*ScheduleInfo, error)
	// AdjustParticipant menambah waktu/kesempatan peserta (ikut transaksi pemanggil).
	AdjustParticipant(ctx context.Context, schoolID, scheduleID, studentID uuid.UUID, addMinutes, addAttempts int16) error
}

type Exams interface {
	Sections(ctx context.Context, schoolID, examID uuid.UUID) ([]SectionView, error)
	ReplaceVersion(ctx context.Context, schoolID, examQuestionID, versionID uuid.UUID) error
}

// PresentedQuestion adalah soal tanpa kunci untuk siswa.
type PresentedQuestion struct {
	Type     string
	Content  json.RawMessage
	Stimulus *StimulusView
}

// KeyedVersion adalah versi soal beserta kunci (hanya untuk server dan pembahasan).
type KeyedVersion struct {
	ID          uuid.UUID
	QuestionID  uuid.UUID
	Type        string
	Content     json.RawMessage
	AnswerKey   json.RawMessage
	Scoring     json.RawMessage
	Explanation *string
}

type QuestionBank interface {
	Present(ctx context.Context, versionID uuid.UUID, seed int32, shuffleOptions bool) (*PresentedQuestion, error)
	Keyed(ctx context.Context, versionID uuid.UUID) (*KeyedVersion, error)
	Lock(ctx context.Context, versionIDs []uuid.UUID) error
}

// GradeResult adalah hasil grader satu jawaban.
type GradeResult struct {
	Ratio       float64
	Detail      json.RawMessage
	NeedsReview bool
	Manual      bool
}

type Grader interface {
	// ValidateAnswer mengembalikan apperror Validation bila bentuk jawaban salah.
	ValidateAnswer(typeCode string, content, answer json.RawMessage) error
	Grade(typeCode string, content, key, scoring, answer json.RawMessage) (*GradeResult, error)
}

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Queue menerima pengerjaan yang perlu dinilai (Worker).
type Queue interface {
	Enqueue(attemptID uuid.UUID)
}

// Service berisi logika pengerjaan (siswa), tindakan pengawas, dan penilaian.
type Service struct {
	repo      Repository
	students  StudentResolver
	schedules Schedules
	exams     Exams
	bank      QuestionBank
	grader    Grader
	tx        Transactor
	queue     Queue
	// limiter: token salah per siswa per jadwal (5/menit). ipLimiter lebih longgar karena satu
	// laboratorium sekolah biasanya keluar lewat satu IP (NAT).
	limiter   *ratelimit.Limiter
	ipLimiter *ratelimit.Limiter
	now       func() time.Time
	audit     audit.Recorder
}

// UseAudit memasang pencatat audit untuk perubahan nilai (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

func NewService(repo Repository, students StudentResolver, schedules Schedules, exams Exams, bank QuestionBank,
	grader Grader, tx Transactor) *Service {
	return &Service{repo: repo, students: students, schedules: schedules, exams: exams, bank: bank, grader: grader,
		tx: tx, limiter: ratelimit.New(5, time.Minute), ipLimiter: ratelimit.New(100, time.Minute), now: time.Now,
		audit: audit.Nop{}}
}

// ---- siswa ----

func (s *Service) student(ctx context.Context, actor identity.Identity) (*StudentRef, error) {
	st, err := s.students.StudentByUser(ctx, actor.UserID)
	if apperror.HasCode(err, apperror.CodeNotFound) {
		return nil, apperror.Forbidden("Akun ini bukan akun siswa")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return st, nil
}

// MyExams mengembalikan jadwal ujian milik siswa (query 9.1).
func (s *Service) MyExams(ctx context.Context, actor identity.Identity) ([]MyExamResponse, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.MyExams(ctx, st.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	now := s.now()
	out := make([]MyExamResponse, 0, len(rows))
	for _, r := range rows {
		loc := location(r.Timezone)
		left := int(r.MaxAttempts) + int(r.ExtraAttempts) - r.Attempts
		if left < 0 {
			left = 0
		}
		out = append(out, MyExamResponse{ScheduleID: r.ScheduleID, Title: r.Title, ExamTitle: r.ExamTitle,
			SubjectName: r.SubjectName, Timezone: loc.String(), StartsAt: r.StartsAt.In(loc), EndsAt: r.EndsAt.In(loc),
			DurationMinutes: r.DurationMinutes, TokenEnabled: r.TokenEnabled, TimeState: timeState(r.StartsAt, r.EndsAt, now),
			AttemptsLeft: left, AttemptID: r.AttemptID, AttemptStatus: r.AttemptStatus})
	}
	return out, nil
}

// Start memulai pengerjaan, atau mengembalikan pengerjaan yang sedang berjalan (lanjutkan tanpa token).
func (s *Service) Start(ctx context.Context, actor identity.Identity, scheduleID uuid.UUID, req StartRequest, ip, userAgent string) (*AttemptView, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, err
	}
	info, err := s.schedules.Info(ctx, st.SchoolID, scheduleID)
	if err != nil {
		return nil, err
	}
	notFound := apperror.NotFound("Jadwal ujian tidak ditemukan")
	if info.Status != "published" {
		return nil, notFound
	}
	if a, err := s.repo.ActiveAttempt(ctx, scheduleID, st.ID); err == nil {
		return s.view(ctx, a, info)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, apperror.Internal(err)
	}

	// Event yang belum aktif atau sudah ditutup: hasil tetap bisa dilihat, tetapi tidak bisa mulai.
	if info.EventStatus != "active" {
		return nil, apperror.Coded(apperror.CodeExamEventNotActive, http.StatusConflict,
			"Event ujian tidak aktif; pengerjaan tidak dapat dimulai")
	}

	p, err := s.repo.Participant(ctx, scheduleID, st.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	now := s.now()
	switch {
	case p.Status != "eligible":
		return nil, apperror.Forbidden("Anda tidak terdaftar sebagai peserta ujian ini")
	case now.Before(info.StartsAt):
		return nil, apperror.BadRequest("Ujian belum dimulai")
	case !now.Before(info.EndsAt):
		return nil, apperror.BadRequest("Ujian sudah berakhir")
	case p.Attempts >= int(info.MaxAttempts)+int(p.ExtraAttempts):
		return nil, apperror.BadRequest("Kesempatan mengerjakan sudah habis")
	}
	if info.TokenEnabled {
		if err := s.checkToken(info, st.ID, ip, req.Token, now); err != nil {
			return nil, err
		}
	}

	ipPtr, uaPtr := optional(ip), optional(truncate(userAgent, 300))
	var a *Attempt
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockParticipant(ctx, scheduleID, st.ID); err != nil {
			return err
		}
		var err error
		a, err = s.repo.Start(ctx, scheduleID, st.ID, ipPtr, uaPtr)
		if err != nil {
			return err
		}
		return s.repo.CreateAnswers(ctx, a.ID, info.ExamID, info.ShuffleQuestions)
	})
	switch {
	case errors.Is(err, ErrActiveExists):
		if a, err = s.repo.ActiveAttempt(ctx, scheduleID, st.ID); err != nil {
			return nil, apperror.Internal(err)
		}
	case errors.Is(err, ErrNotFound):
		return nil, apperror.BadRequest("Pengerjaan tidak dapat dimulai (di luar waktu atau kesempatan habis)")
	case err != nil:
		return nil, apperror.Internal(err)
	}
	return s.view(ctx, a, info)
}

// checkToken memverifikasi token dengan pembatas percobaan salah per siswa per jadwal dan per IP.
// Token tidak pernah dicatat di log.
func (s *Service) checkToken(info *ScheduleInfo, studentID uuid.UUID, ip, token string, now time.Time) error {
	key := info.ID.String() + ":" + studentID.String()
	if s.limiter.Exceeded(key) || (ip != "" && s.ipLimiter.Exceeded(ip)) {
		return apperror.TooManyRequests("Terlalu banyak percobaan token salah; coba lagi dalam satu menit")
	}
	if strings.TrimSpace(token) == "" {
		return apperror.Validation([]apperror.FieldError{{Field: "token", Message: "token wajib diisi"}})
	}
	if !examtoken.Verify(info.TokenSecret, int(info.TokenLength), rotate(info.TokenRotateMinutes), token, now) {
		s.limiter.Hit(key)
		if ip != "" {
			s.ipLimiter.Hit(ip)
		}
		return apperror.Validation([]apperror.FieldError{{Field: "token", Message: "token salah"}})
	}
	return nil
}

// View mengembalikan keadaan pengerjaan milik siswa beserta soal (tanpa kunci).
func (s *Service) View(ctx context.Context, actor identity.Identity, attemptID uuid.UUID) (*AttemptView, error) {
	a, info, err := s.ownAttempt(ctx, actor, attemptID)
	if err != nil {
		return nil, err
	}
	return s.view(ctx, a, info)
}

func (s *Service) view(ctx context.Context, a *Attempt, info *ScheduleInfo) (*AttemptView, error) {
	now := s.now()
	loc := location(info.Timezone)
	v := &AttemptView{ID: a.ID, ScheduleID: a.ScheduleID, Title: info.Title, AttemptNo: a.AttemptNo, Status: a.Status,
		StartedAt: a.StartedAt.In(loc), DeadlineAt: a.DeadlineAt.In(loc), SubmittedAt: inLoc(a.SubmittedAt, loc),
		ServerTime: now.In(loc), Sections: []SectionView{}, Questions: []QuestionView{}}
	if a.Status != StatusInProgress {
		return v, nil
	}
	v.RemainingSeconds = remaining(a.DeadlineAt, now)
	sections, err := s.exams.Sections(ctx, a.SchoolID, info.ExamID)
	if err != nil {
		return nil, err
	}
	v.Sections = sections
	rows, err := s.repo.Answers(ctx, a.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, r := range rows {
		q, err := s.bank.Present(ctx, r.QuestionVersionID, versionSeed(r.ShuffleSeed, r.QuestionVersionID), info.ShuffleOptions)
		if err != nil {
			return nil, err
		}
		if r.Answer.Answer != nil {
			v.Answered++
		}
		v.Questions = append(v.Questions, QuestionView{ExamQuestionID: r.ExamQuestionID, Number: r.Position,
			SectionNo: r.SectionNo, Points: r.MaxScore, Type: q.Type, Content: q.Content, Stimulus: q.Stimulus,
			Answer: rawOrNil(r.Answer.Answer), IsFlagged: r.IsFlagged})
	}
	return v, nil
}

// SaveAnswer menyimpan jawaban (autosave). Ditolak setelah deadline + toleransi 10 detik.
func (s *Service) SaveAnswer(ctx context.Context, actor identity.Identity, attemptID, examQuestionID uuid.UUID, req SaveAnswerRequest) (*SaveAnswerResponse, error) {
	a, _, err := s.ownAttempt(ctx, actor, attemptID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if a.Status != StatusInProgress {
		return nil, apperror.Conflict("Pengerjaan sudah dikumpulkan")
	}
	if now.After(a.DeadlineAt.Add(answerTolerance)) {
		return nil, apperror.Conflict("Waktu pengerjaan sudah habis")
	}
	if len(req.Answer) > maxAnswerBytes {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "answer", Message: "jawaban terlalu besar (maks 100 KB)"}})
	}
	row, err := s.repo.FindAnswer(ctx, attemptID, examQuestionID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Soal tidak ditemukan pada pengerjaan ini")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	var answer database.JSON
	if trimmed := strings.TrimSpace(string(req.Answer)); trimmed != "" && trimmed != "null" {
		v, err := s.bank.Keyed(ctx, row.QuestionVersionID)
		if err != nil {
			return nil, err
		}
		if err := s.grader.ValidateAnswer(row.TypeCode, v.Content, req.Answer); err != nil {
			return nil, err
		}
		answer = database.JSON(req.Answer)
	}
	ok, err := s.repo.SaveAnswer(ctx, attemptID, examQuestionID, answer, req.IsFlagged, answerTolerance)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, apperror.Conflict("Pengerjaan sudah selesai atau waktu habis")
	}
	flagged := row.IsFlagged
	if req.IsFlagged != nil {
		flagged = *req.IsFlagged
	}
	return &SaveAnswerResponse{ExamQuestionID: examQuestionID, IsFlagged: flagged, SavedAt: now,
		RemainingSeconds: remaining(a.DeadlineAt, now)}, nil
}

// Submit mengumpulkan pengerjaan lalu mengantrikan penilaian.
func (s *Service) Submit(ctx context.Context, actor identity.Identity, attemptID uuid.UUID) (*AttemptSummary, error) {
	a, _, err := s.ownAttempt(ctx, actor, attemptID)
	if err != nil {
		return nil, err
	}
	return s.submit(ctx, a, ReasonManual)
}

func (s *Service) submit(ctx context.Context, a *Attempt, reason string) (*AttemptSummary, error) {
	if a.Status != StatusInProgress {
		return nil, apperror.Conflict("Pengerjaan sudah dikumpulkan atau dibatalkan")
	}
	ok, err := s.repo.Submit(ctx, a.ID, reason)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, apperror.Conflict("Pengerjaan sudah dikumpulkan atau dibatalkan")
	}
	s.enqueue(a.ID)
	return s.summary(ctx, a.ID)
}

// Result menampilkan hasil sesuai result_visibility dan pembahasan sesuai review_visibility.
func (s *Service) Result(ctx context.Context, actor identity.Identity, attemptID uuid.UUID) (*ResultView, error) {
	a, info, err := s.ownAttempt(ctx, actor, attemptID)
	if err != nil {
		return nil, err
	}
	loc := location(info.Timezone)
	res := &ResultView{AttemptID: a.ID, Status: a.Status, SubmittedAt: inLoc(a.SubmittedAt, loc), GradingStatus: a.GradingStatus}
	switch a.Status {
	case StatusInProgress:
		res.Message = "Pengerjaan belum dikumpulkan"
		return res, nil
	case StatusVoided:
		res.Message = "Pengerjaan dibatalkan oleh pengawas"
		return res, nil
	}
	now := s.now()
	switch {
	case !scoreVisible(info, now):
		res.Message = "Nilai belum dapat ditampilkan"
	case a.GradingStatus != GradingComplete:
		res.Message = "Menunggu penilaian"
	default:
		res.ScoreVisible = true
		max := a.MaxScore
		res.TotalScore, res.MaxScore, res.ScorePercent = a.TotalScore, &max, a.ScorePercent
		if info.PassingScore != nil && a.ScorePercent != nil {
			passed := *a.ScorePercent >= *info.PassingScore
			res.Passed = &passed
		}
	}
	if !reviewVisible(info, now) {
		return res, nil
	}
	rows, err := s.repo.Answers(ctx, a.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res.Review = make([]ReviewItem, 0, len(rows))
	for _, r := range rows {
		q, err := s.bank.Present(ctx, r.QuestionVersionID, versionSeed(r.ShuffleSeed, r.QuestionVersionID), info.ShuffleOptions)
		if err != nil {
			return nil, err
		}
		k, err := s.bank.Keyed(ctx, r.QuestionVersionID)
		if err != nil {
			return nil, err
		}
		item := ReviewItem{ExamQuestionID: r.ExamQuestionID, Number: r.Position, Type: q.Type, Content: q.Content,
			Stimulus: q.Stimulus, Answer: rawOrNil(r.Answer.Answer), AnswerKey: k.AnswerKey, Explanation: k.Explanation,
			MaxScore: r.MaxScore, GradingStatus: r.GradingStatus, Feedback: r.Feedback}
		if res.ScoreVisible {
			item.Score = r.FinalScore
		}
		res.Review = append(res.Review, item)
	}
	return res, nil
}

func scoreVisible(info *ScheduleInfo, now time.Time) bool {
	switch info.ResultVisibility {
	case "after_submit":
		return true
	case "after_end":
		return !now.Before(info.EndsAt)
	case "manual":
		return info.ResultsPublishedAt != nil
	}
	return false
}

func reviewVisible(info *ScheduleInfo, now time.Time) bool {
	switch info.ReviewVisibility {
	case "after_end":
		return !now.Before(info.EndsAt)
	case "manual":
		return info.ResultsPublishedAt != nil
	}
	return false
}

// ownAttempt memuat pengerjaan milik siswa yang login; milik siswa lain dijawab 404.
func (s *Service) ownAttempt(ctx context.Context, actor identity.Identity, attemptID uuid.UUID) (*Attempt, *ScheduleInfo, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, nil, err
	}
	a, err := s.repo.Find(ctx, attemptID)
	if errors.Is(err, ErrNotFound) || (err == nil && a.StudentID != st.ID) {
		return nil, nil, apperror.NotFound("Pengerjaan tidak ditemukan")
	}
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	info, err := s.schedules.Info(ctx, a.SchoolID, a.ScheduleID)
	if err != nil {
		return nil, nil, err
	}
	return a, info, nil
}

// ---- pengawas ----

// ForceSubmit mengumpulkan paksa pengerjaan yang berjalan (submit_reason = forced).
func (s *Service) ForceSubmit(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, attemptID uuid.UUID) (*AttemptSummary, error) {
	a, err := s.schoolAttempt(ctx, actor, schoolParam, attemptID)
	if err != nil {
		return nil, err
	}
	return s.submit(ctx, a, ReasonForced)
}

// Void membatalkan pengerjaan (jawaban tetap tersimpan untuk audit) dan memberi satu kesempatan
// tambahan agar siswa dapat mulai lagi (aturan 9).
func (s *Service) Void(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, attemptID uuid.UUID, req VoidRequest) (*AttemptSummary, error) {
	a, err := s.schoolAttempt(ctx, actor, schoolParam, attemptID)
	if err != nil {
		return nil, err
	}
	if a.Status == StatusVoided {
		return nil, apperror.Conflict("Pengerjaan sudah dibatalkan")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		ok, err := s.repo.Void(ctx, a.ID, actor.UserID, strings.TrimSpace(req.Reason))
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("Pengerjaan sudah dibatalkan")
		}
		if err := s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(a.SchoolID), Action: "attempt.void",
			EntityType: "attempt", EntityID: audit.ID(a.ID), Changes: map[string]any{"schedule_id": a.ScheduleID,
				"student_id": a.StudentID, "status_before": a.Status, "reason": strings.TrimSpace(req.Reason)}}); err != nil {
			return err
		}
		return s.schedules.AdjustParticipant(ctx, a.SchoolID, a.ScheduleID, a.StudentID, 0, 1)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return s.summary(ctx, a.ID)
}

// ExtraTime menambah waktu peserta; deadline pengerjaan berjalan diperbarui dalam transaksi yang sama.
func (s *Service) ExtraTime(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, attemptID uuid.UUID, req ExtraTimeRequest) (*AttemptSummary, error) {
	a, err := s.schoolAttempt(ctx, actor, schoolParam, attemptID)
	if err != nil {
		return nil, err
	}
	if a.Status != StatusInProgress {
		return nil, apperror.Conflict("Tambahan waktu hanya untuk pengerjaan yang sedang berjalan")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		return s.schedules.AdjustParticipant(ctx, a.SchoolID, a.ScheduleID, a.StudentID, req.Minutes, 0)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return s.summary(ctx, a.ID)
}

// RecalcDeadlines dipakai modul schedule saat tambahan waktu atau ends_at berubah.
func (s *Service) RecalcDeadlines(ctx context.Context, scheduleID uuid.UUID, studentID *uuid.UUID) error {
	return s.repo.RecalcDeadlines(ctx, scheduleID, studentID)
}

func (s *Service) schoolAttempt(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, attemptID uuid.UUID) (*Attempt, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	a, err := s.repo.Find(ctx, attemptID)
	if errors.Is(err, ErrNotFound) || (err == nil && a.SchoolID != schoolID) {
		return nil, apperror.NotFound("Pengerjaan tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return a, nil
}

func (s *Service) summary(ctx context.Context, id uuid.UUID) (*AttemptSummary, error) {
	a, err := s.repo.Find(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &AttemptSummary{ID: a.ID, ScheduleID: a.ScheduleID, StudentID: a.StudentID, AttemptNo: a.AttemptNo,
		Status: a.Status, SubmitReason: a.SubmitReason, StartedAt: a.StartedAt, DeadlineAt: a.DeadlineAt,
		SubmittedAt: a.SubmittedAt, GradingStatus: a.GradingStatus, TotalScore: a.TotalScore, MaxScore: a.MaxScore,
		ScorePercent: a.ScorePercent, VoidedAt: a.VoidedAt, VoidReason: a.VoidReason}, nil
}

func (s *Service) enqueue(id uuid.UUID) {
	if s.queue != nil {
		s.queue.Enqueue(id)
	}
}

// ---- helper ----

// versionSeed menggabungkan shuffle_seed jawaban dengan ID versi (FNV) agar tiap soal punya
// urutan opsi sendiri yang tetap saat dimuat ulang.
func versionSeed(seed int32, versionID uuid.UUID) int32 {
	h := fnv.New32a()
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(seed))
	_, _ = h.Write(b[:])
	_, _ = h.Write(versionID[:])
	return int32(h.Sum32())
}

func timeState(starts, ends, now time.Time) string {
	switch {
	case now.Before(starts):
		return "upcoming"
	case !now.Before(ends):
		return "finished"
	default:
		return "open"
	}
}

func remaining(deadline, now time.Time) int {
	if d := int(deadline.Sub(now).Seconds()); d > 0 {
		return d
	}
	return 0
}

func rotate(v *int16) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func rawOrNil(j database.JSON) json.RawMessage {
	if len(j) == 0 {
		return nil
	}
	return json.RawMessage(j)
}

func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

var locations sync.Map

func location(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc = time.UTC
	}
	locations.Store(name, loc)
	return loc
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

// wrap meneruskan apperror apa adanya dan membungkus error lain sebagai Internal.
func wrap(err error) error {
	if err == nil {
		return nil
	}
	if ae, ok := apperror.As(err); ok {
		return ae
	}
	return apperror.Internal(err)
}
