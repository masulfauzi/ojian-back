package schedule

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/examtoken"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// ExamLookup memeriksa paket ujian (modul exam).
type ExamLookup interface {
	// ExamStatus mengembalikan status paket, atau apperror NotFound.
	ExamStatus(ctx context.Context, schoolID, examID uuid.UUID) (string, error)
}

// EventInfo adalah event ujian induk jadwal (modul examevent).
type EventInfo struct {
	ID             uuid.UUID
	SemesterID     uuid.UUID
	AcademicYearID uuid.UUID
	Name           string
	Status         string
	StartsOn       date.Date
	EndsOn         date.Date
	Timezone       string
	ClassIDs       []uuid.UUID
}

// Events memberi data event ujian (modul examevent).
type Events interface {
	// Event mengembalikan event sekolah, atau apperror NotFound.
	Event(ctx context.Context, schoolID, eventID uuid.UUID) (*EventInfo, error)
}

// Kode error domain untuk frontend.
const (
	// CodeEventNotActive: event induk belum aktif (belum dibayar) atau sudah ditutup.
	CodeEventNotActive = apperror.CodeExamEventNotActive
	// CodeParticipantNotRegistered: siswa belum termasuk peserta berbayar event; frontend
	// menawarkan "Tambah peserta" (tagihan tambahan).
	CodeParticipantNotRegistered apperror.Code = "PARTICIPANT_NOT_REGISTERED"
)

const eventActive = "active"

// DeadlineUpdater menghitung ulang deadline pengerjaan yang sedang berjalan (modul attempt),
// dipakai saat tambahan waktu peserta atau ends_at berubah. studentID nil = semua peserta.
type DeadlineUpdater interface {
	RecalcDeadlines(ctx context.Context, scheduleID uuid.UUID, studentID *uuid.UUID) error
}

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi logika bisnis jadwal ujian, peserta, token, pemantauan, dan rekap hasil.
type Service struct {
	repo      Repository
	exams     ExamLookup
	events    Events
	deadlines DeadlineUpdater
	tx        Transactor
	now       func() time.Time
	audit     audit.Recorder
}

func NewService(repo Repository, exams ExamLookup, events Events, deadlines DeadlineUpdater, tx Transactor) *Service {
	return &Service{repo: repo, exams: exams, events: events, deadlines: deadlines, tx: tx, now: time.Now,
		audit: audit.Nop{}}
}

// UseAudit memasang pencatat audit (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

func (s *Service) record(ctx context.Context, sc *Schedule, action string, changes map[string]any) error {
	changes["title"], changes["exam_event_id"] = sc.Title, sc.ExamEventID
	return s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(sc.SchoolID), Action: action,
		EntityType: "exam_schedule", EntityID: audit.ID(sc.ID), Changes: changes})
}

// Melihat dan mengelola dipisah: semua pemegang exam_schedules.view/exam_results.view (termasuk Kepala
// Sekolah) melihat seluruh jadwal dan hasil sekolahnya; aturan di bawah hanya untuk mengubah.

// manageAll: admin sekolah/platform mengelola semua jadwal; guru hanya jadwal buatannya.
func manageAll(actor identity.Identity) bool {
	return actor.RoleCode == identity.RoleSchoolAdmin || actor.RoleCode == identity.RoleSuperAdmin
}

// canEdit: Kepala Sekolah selalu baca saja, juga untuk jadwal yang dulu dibuatnya sebagai guru.
func canEdit(actor identity.Identity, s *Schedule) bool {
	if actor.IsPrincipal() {
		return false
	}
	return manageAll(actor) || s.CreatedBy == actor.UserID
}

// ---- jadwal ----

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]ScheduleResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	f := ListFilter{SchoolID: schoolID, ExamID: q.ExamID, ExamEventID: q.ExamEventID, SemesterID: q.SemesterID, Status: q.Status,
		Search: strings.TrimSpace(q.Search), Offset: p.Offset(), Limit: p.Limit}
	if q.Mine {
		f.CreatedBy = &actor.UserID
	}
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]ScheduleResponse, 0, len(rows))
	for i := range rows {
		out = append(out, s.toResponse(&rows[i], canEdit(actor, &rows[i].Schedule), false, nil))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, actor, row)
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req ScheduleRequest) (*ScheduleResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Jadwal ujian hanya dapat dibuat oleh pengguna sekolah")
	}
	sc := &Schedule{SchoolID: schoolID, Status: StatusDraft, CreatedBy: actor.UserID, Settings: []byte("{}")}
	if err := s.apply(ctx, sc, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, sc); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &schoolID, sc.ID)
}

// Update mengubah pengaturan jadwal mengikuti aturan perubahan setelah dipublikasikan (aturan 4).
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req ScheduleRequest) (*ScheduleResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	old := row.Schedule
	published := old.Status == StatusPublished
	if published && req.ExamID != old.ExamID {
		return nil, apperror.Conflict("Paket pada jadwal yang sudah dipublikasikan tidak dapat diganti")
	}
	if published && req.ExamEventID != old.ExamEventID {
		return nil, apperror.Conflict("Event pada jadwal yang sudah dipublikasikan tidak dapat diganti")
	}
	attempts, err := s.repo.AttemptCount(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	next := old
	if err := s.apply(ctx, &next, req); err != nil {
		return nil, err
	}
	if attempts > 0 {
		if fields := lockedChanges(&old, &next); len(fields) > 0 {
			return nil, apperror.Validation(fields)
		}
	}
	if next.AcademicYearID != old.AcademicYearID {
		classes, err := s.repo.Classes(ctx, id)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if len(classes) > 0 {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "exam_event_id",
				Message: "event berbeda tahun pelajaran dengan kelas target; kosongkan kelas target terlebih dahulu"}})
		}
	}

	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Update(ctx, &next); err != nil {
			return err
		}
		if published && !next.EndsAt.Equal(old.EndsAt) {
			return s.deadlines.RecalcDeadlines(ctx, id, nil)
		}
		return nil
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// lockedChanges memeriksa pengaturan yang dikunci setelah ada pengerjaan (aturan 4).
func lockedChanges(old, next *Schedule) []apperror.FieldError {
	const locked = "tidak dapat diubah karena sudah ada pengerjaan"
	var out []apperror.FieldError
	if !next.StartsAt.Equal(old.StartsAt) {
		out = append(out, apperror.FieldError{Field: "starts_at", Message: locked})
	}
	if next.EndsAt.Before(old.EndsAt) {
		out = append(out, apperror.FieldError{Field: "ends_at", Message: "hanya dapat diperpanjang karena sudah ada pengerjaan"})
	}
	if next.DurationMinutes != old.DurationMinutes {
		out = append(out, apperror.FieldError{Field: "duration_minutes", Message: locked + "; gunakan tambahan waktu per peserta"})
	}
	if next.HardDeadline != old.HardDeadline {
		out = append(out, apperror.FieldError{Field: "hard_deadline", Message: locked})
	}
	if next.ShuffleQuestions != old.ShuffleQuestions {
		out = append(out, apperror.FieldError{Field: "shuffle_questions", Message: locked})
	}
	if next.ShuffleOptions != old.ShuffleOptions {
		out = append(out, apperror.FieldError{Field: "shuffle_options", Message: locked})
	}
	if next.TokenEnabled != old.TokenEnabled {
		out = append(out, apperror.FieldError{Field: "token_enabled", Message: locked + " (mengganti token tetap boleh)"})
	}
	if next.MaxAttempts < old.MaxAttempts {
		out = append(out, apperror.FieldError{Field: "max_attempts", Message: "hanya dapat dinaikkan karena sudah ada pengerjaan"})
	}
	return out
}

// Delete menghapus permanen jadwal draft (belum pernah dipublikasikan).
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return err
	}
	if row.Status != StatusDraft {
		return apperror.Conflict("Hanya jadwal draft yang dapat dihapus; batalkan jadwal yang sudah dipublikasikan")
	}
	err = s.repo.Delete(ctx, row.SchoolID, id)
	if errors.Is(err, ErrInUse) {
		return apperror.Conflict("Jadwal masih menjadi acuan jadwal remedial")
	}
	return mapRepoError(err)
}

// Publish mempublikasikan jadwal dan membentuk peserta dari kelas target dalam satu transaksi.
func (s *Service) Publish(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		cur, err := s.repo.FindForUpdate(ctx, row.SchoolID, id)
		if err != nil {
			return err
		}
		if cur.Status != StatusDraft {
			return apperror.Conflict("Jadwal sudah dipublikasikan atau dibatalkan")
		}
		if !cur.EndsAt.After(s.now()) {
			return apperror.BadRequest("Waktu jadwal sudah lewat; ubah waktu terlebih dahulu")
		}
		ev, err := s.event(ctx, cur.SchoolID, cur.ExamEventID)
		if err != nil {
			return err
		}
		if err := requireActive(ev); err != nil {
			return err
		}
		if err := checkWindow(&cur.Schedule, ev); err != nil {
			return err
		}
		if err := s.repo.UpdateFields(ctx, row.SchoolID, id, map[string]any{"status": StatusPublished}); err != nil {
			return err
		}
		if _, err := s.repo.SyncParticipants(ctx, id); err != nil {
			return err
		}
		n, err := s.repo.EligibleCount(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperror.BadRequest("Jadwal belum memiliki peserta; pilih kelas target atau tambah peserta")
		}
		return s.record(ctx, &cur.Schedule, "exam_schedule.publish", map[string]any{"participants": n,
			"starts_at": cur.StartsAt, "ends_at": cur.EndsAt})
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Cancel membatalkan jadwal; siswa tidak dapat lagi memulai pengerjaan.
func (s *Service) Cancel(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdateFields(ctx, row.SchoolID, id, map[string]any{"status": StatusCancelled}); err != nil {
			return err
		}
		return s.record(ctx, &row.Schedule, "exam_schedule.cancel", map[string]any{"status_before": row.Status})
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Extend memperpanjang ends_at; deadline pengerjaan berjalan ikut dihitung ulang.
func (s *Service) Extend(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req ExtendRequest) (*ScheduleResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	if !req.EndsAt.After(row.EndsAt) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "ends_at", Message: "harus setelah waktu selesai saat ini"}})
	}
	ev, err := s.event(ctx, row.SchoolID, row.ExamEventID)
	if err != nil {
		return nil, err
	}
	if err := requireActive(ev); err != nil {
		return nil, err
	}
	extended := row.Schedule
	extended.EndsAt = req.EndsAt.UTC()
	if err := checkWindow(&extended, ev); err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdateFields(ctx, row.SchoolID, id, map[string]any{"ends_at": req.EndsAt.UTC()}); err != nil {
			return err
		}
		if row.Status == StatusPublished {
			return s.deadlines.RecalcDeadlines(ctx, id, nil)
		}
		return nil
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Remedial membuat jadwal draft kategori remedial dari jadwal asal, dengan peserta manual
// berupa siswa yang nilai terbaiknya di bawah batas atau belum mengerjakan (query 9.7).
func (s *Service) Remedial(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req RemedialRequest) (*ScheduleResponse, error) {
	src, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Jadwal ujian hanya dapat dibuat oleh pengguna sekolah")
	}
	if src.Status != StatusPublished {
		return nil, apperror.BadRequest("Remedial hanya dapat dibuat dari jadwal yang sudah dipublikasikan")
	}
	threshold := req.Threshold
	if threshold == nil {
		threshold = src.PassingScore
	}
	if threshold == nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "threshold", Message: "wajib diisi karena jadwal asal tidak memiliki KKM"}})
	}

	sc := src.Schedule
	sc.ID = uuid.Nil
	sc.RemedialOfScheduleID = &src.ID
	sc.Category = CategoryRemedial
	sc.Status = StatusDraft
	sc.PublishedAt, sc.ResultsPublishedAt = nil, nil
	sc.CreatedBy = actor.UserID
	sc.CreatedAt, sc.UpdatedAt = time.Time{}, time.Time{}
	sc.StartsAt, sc.EndsAt = req.StartsAt.UTC(), req.EndsAt.UTC()
	sc.PassingScore = threshold
	sc.Title = strings.TrimSpace(req.Title)
	if sc.Title == "" {
		sc.Title = truncate("Remedial "+src.Title, 200)
	}
	if req.DurationMinutes > 0 {
		sc.DurationMinutes = req.DurationMinutes
	}
	if err := validateWindow(&sc); err != nil {
		return nil, err
	}
	ev, err := s.event(ctx, sc.SchoolID, sc.ExamEventID)
	if err != nil {
		return nil, err
	}
	if err := requireActive(ev); err != nil {
		return nil, err
	}
	if err := checkWindow(&sc, ev); err != nil {
		return nil, err
	}
	if sc.TokenEnabled {
		if sc.TokenSecret, err = examtoken.NewSecret(); err != nil {
			return nil, apperror.Internal(err)
		}
	}

	err = s.tx.Do(ctx, func(ctx context.Context) error {
		cands, err := s.repo.RemedialCandidates(ctx, src.ID, threshold)
		if err != nil {
			return err
		}
		if len(cands) == 0 {
			return apperror.BadRequest("Tidak ada siswa yang perlu remedial")
		}
		if err := s.repo.Create(ctx, &sc); err != nil {
			return err
		}
		for i := range cands {
			cands[i].ScheduleID, cands[i].Source, cands[i].Status = sc.ID, SourceManual, ParticipantEligible
		}
		return s.repo.CreateParticipants(ctx, cands)
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &sc.SchoolID, sc.ID)
}

// ---- kelas target ----

// SetClasses mengganti kelas target; balasan menyertakan peringatan jadwal yang bentrok.
func (s *Service) SetClasses(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req ClassesRequest) (*ClassesResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	ev, err := s.event(ctx, row.SchoolID, row.ExamEventID)
	if err != nil {
		return nil, err
	}
	for _, c := range req.ClassIDs {
		if !slices.Contains(ev.ClassIDs, c) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "class_ids",
				Message: "kelas harus termasuk kelas sasaran event " + ev.Name}})
		}
	}
	seen := map[uuid.UUID]bool{}
	items := make([]ScheduleClass, 0, len(req.ClassIDs))
	ids := make([]uuid.UUID, 0, len(req.ClassIDs))
	for _, c := range req.ClassIDs {
		if seen[c] {
			continue
		}
		seen[c] = true
		ids = append(ids, c)
		items = append(items, ScheduleClass{ScheduleID: id, ClassID: c, SchoolID: row.SchoolID, AcademicYearID: row.AcademicYearID})
	}
	if err := s.repo.ReplaceClasses(ctx, id, items); err != nil {
		if errors.Is(err, ErrInvalid) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "class_ids",
				Message: "kelas tidak ditemukan atau berbeda tahun pelajaran dengan semester jadwal"}})
		}
		return nil, mapRepoError(err)
	}
	classes, err := s.repo.Classes(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	conflicts, err := s.repo.Conflicts(ctx, ids, id, row.StartsAt, row.EndsAt)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loc := location(row.Timezone)
	res := &ClassesResponse{Classes: toClasses(classes), Warnings: make([]ConflictResponse, 0, len(conflicts))}
	for _, c := range conflicts {
		res.Warnings = append(res.Warnings, ConflictResponse{ID: c.ID, Title: c.Title, StartsAt: c.StartsAt.In(loc), EndsAt: c.EndsAt.In(loc)})
	}
	return res, nil
}

// ---- peserta ----

// Participants: jadwal draft menampilkan pratinjau dari kelas target ditambah peserta manual.
func (s *Service) Participants(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) ([]ParticipantResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Participants(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if row.Status == StatusDraft {
		preview, err := s.repo.PreviewParticipants(ctx, id)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		rows = append(rows, preview...)
	}
	out := make([]ParticipantResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toParticipant(&rows[i]))
	}
	return out, nil
}

// AddParticipant menambah peserta manual (susulan, siswa pindahan). Peserta yang dikecualikan
// diaktifkan kembali.
func (s *Service) AddParticipant(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req AddParticipantRequest) (*ParticipantResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	active, classID, err := s.repo.StudentActive(ctx, row.SchoolID, req.StudentID, row.SemesterID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !active {
		return nil, apperror.NotFound("Siswa tidak ditemukan atau tidak aktif")
	}
	registered, err := s.repo.EventStudent(ctx, row.ExamEventID, req.StudentID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !registered {
		return nil, apperror.Coded(CodeParticipantNotRegistered, http.StatusUnprocessableEntity,
			"Siswa belum terdaftar sebagai peserta event ujian; tambahkan peserta ke event terlebih dahulu")
	}
	var note *string
	if n := strings.TrimSpace(req.Note); n != "" {
		note = &n
	}
	existing, err := s.repo.FindParticipant(ctx, id, req.StudentID)
	switch {
	case err == nil:
		if existing.Status == ParticipantEligible {
			return nil, apperror.Conflict("Siswa sudah menjadi peserta")
		}
		existing.Status = ParticipantEligible
		if note != nil {
			existing.Note = note
		}
		err = s.repo.UpdateParticipant(ctx, existing)
	case errors.Is(err, ErrNotFound):
		err = s.repo.CreateParticipants(ctx, []Participant{{ScheduleID: id, StudentID: req.StudentID,
			SchoolID: row.SchoolID, ClassID: classID, Source: SourceManual, Status: ParticipantEligible, Note: note}})
	}
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.participant(ctx, id, req.StudentID)
}

// UpdateParticipant mengubah tambahan waktu, tambahan kesempatan, status, atau catatan. Tambahan
// waktu ikut memperbarui deadline pengerjaan yang sedang berjalan dalam transaksi yang sama.
func (s *Service) UpdateParticipant(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id, studentID uuid.UUID, req UpdateParticipantRequest) (*ParticipantResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	p, err := s.repo.FindParticipant(ctx, id, studentID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, apperror.NotFound("Peserta tidak ditemukan")
		}
		return nil, apperror.Internal(err)
	}
	timeChanged := req.ExtraTimeMinutes != nil && *req.ExtraTimeMinutes != p.ExtraTimeMinutes
	if req.ExtraTimeMinutes != nil {
		p.ExtraTimeMinutes = *req.ExtraTimeMinutes
	}
	if req.ExtraAttempts != nil {
		p.ExtraAttempts = *req.ExtraAttempts
	}
	if req.Status != nil {
		p.Status = *req.Status
	}
	if req.Note != nil {
		if n := strings.TrimSpace(*req.Note); n != "" {
			p.Note = &n
		} else {
			p.Note = nil
		}
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdateParticipant(ctx, p); err != nil {
			return err
		}
		if timeChanged {
			return s.deadlines.RecalcDeadlines(ctx, id, &studentID)
		}
		return nil
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.participant(ctx, id, studentID)
}

// SyncParticipants menambah siswa baru dari kelas target (query 9.2). Aman dijalankan ulang.
func (s *Service) SyncParticipants(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*SyncResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status != StatusPublished {
		return nil, apperror.BadRequest("Sinkronisasi hanya untuk jadwal yang sudah dipublikasikan; jadwal draft menampilkan pratinjau")
	}
	n, err := s.repo.SyncParticipants(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	unregistered, err := s.repo.UnregisteredCount(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &SyncResponse{Added: n, Unregistered: unregistered}, nil
}

// ---- untuk modul attempt ----

// Info mengembalikan pengaturan jadwal untuk modul pengerjaan.
func (s *Service) Info(ctx context.Context, schoolID, id uuid.UUID) (*Info, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return &Info{ID: row.ID, SchoolID: row.SchoolID, ExamID: row.ExamID, Title: row.Title, Status: row.Status,
		StartsAt: row.StartsAt, EndsAt: row.EndsAt, DurationMinutes: row.DurationMinutes,
		ShuffleQuestions: row.ShuffleQuestions, ShuffleOptions: row.ShuffleOptions, TokenEnabled: row.TokenEnabled,
		TokenLength: row.TokenLength, TokenRotateMinutes: row.TokenRotateMinutes, TokenSecret: row.TokenSecret,
		MaxAttempts: row.MaxAttempts, PassingScore: row.PassingScore, ResultVisibility: row.ResultVisibility,
		ReviewVisibility: row.ReviewVisibility, ResultsPublishedAt: row.ResultsPublishedAt, CreatedBy: row.CreatedBy,
		Timezone: row.Timezone, ExamEventID: row.ExamEventID, EventStatus: row.ExamEventStatus}, nil
}

// AdjustParticipant dipakai pengawas lewat modul attempt: menambah waktu (menit) dan/atau
// kesempatan peserta, lalu menghitung ulang deadline pengerjaan berjalan. Dipanggil di dalam
// transaksi pemanggil.
func (s *Service) AdjustParticipant(ctx context.Context, schoolID, scheduleID, studentID uuid.UUID, addMinutes, addAttempts int16) error {
	p, err := s.repo.FindParticipant(ctx, scheduleID, studentID)
	if err != nil {
		return mapRepoError(err)
	}
	if p.SchoolID != schoolID {
		return apperror.NotFound("Peserta tidak ditemukan")
	}
	if int(p.ExtraTimeMinutes)+int(addMinutes) > 600 {
		return apperror.Validation([]apperror.FieldError{{Field: "minutes", Message: "total tambahan waktu maksimal 600 menit"}})
	}
	if int(p.ExtraAttempts)+int(addAttempts) > 10 {
		return apperror.BadRequest("Tambahan kesempatan peserta sudah maksimal (10)")
	}
	p.ExtraTimeMinutes += addMinutes
	p.ExtraAttempts += addAttempts
	if err := s.repo.UpdateParticipant(ctx, p); err != nil {
		return mapRepoError(err)
	}
	if addMinutes != 0 {
		return s.deadlines.RecalcDeadlines(ctx, scheduleID, &studentID)
	}
	return nil
}

// ---- token ----

// Token mengembalikan token yang berlaku saat ini. Token tidak dicatat di log.
func (s *Service) Token(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*TokenResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if !row.TokenEnabled || len(row.TokenSecret) == 0 {
		return nil, apperror.BadRequest("Token tidak diaktifkan pada jadwal ini")
	}
	now := s.now()
	rotate := rotateMinutes(row.TokenRotateMinutes)
	res := &TokenResponse{
		Token:       examtoken.TokenAt(row.TokenSecret, int(row.TokenLength), rotate, now),
		TokenLength: row.TokenLength, TokenRotateMinutes: row.TokenRotateMinutes,
		ServerTime: now.In(location(row.Timezone)),
	}
	if rotate != nil {
		left := examtoken.SecondsLeft(rotate, now)
		res.SecondsLeft = &left
	}
	return res, nil
}

// RegenerateToken mengganti rahasia token; siswa yang sudah mulai tidak terpengaruh.
func (s *Service) RegenerateToken(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*TokenResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if !row.TokenEnabled {
		return nil, apperror.BadRequest("Token tidak diaktifkan pada jadwal ini")
	}
	if row.Status == StatusCancelled {
		return nil, apperror.Conflict("Jadwal sudah dibatalkan")
	}
	secret, err := examtoken.NewSecret()
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if err := s.repo.UpdateFields(ctx, row.SchoolID, id, map[string]any{"token_secret": secret}); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Token(ctx, actor, &row.SchoolID, id)
}

// ---- pemantauan dan hasil ----

func (s *Service) Monitor(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*MonitorResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Monitor(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	qc, err := s.repo.QuestionCount(ctx, row.ExamID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loc := location(row.Timezone)
	now := s.now()
	res := &MonitorResponse{ServerTime: now.In(loc), TimeState: timeState(&row.Schedule, now), QuestionCount: qc,
		Items: make([]MonitorItem, 0, len(rows))}
	for _, r := range rows {
		res.Summary.Total++
		switch r.State {
		case "in_progress":
			res.Summary.InProgress++
		case "submitted":
			res.Summary.Submitted++
		default:
			res.Summary.NotStarted++
		}
		res.Items = append(res.Items, MonitorItem{StudentID: r.StudentID, Name: r.Name, NIS: r.NIS, ClassName: r.ClassName,
			ExtraTimeMinutes: r.ExtraTimeMinutes, State: r.State, AttemptID: r.AttemptID, AttemptNo: r.AttemptNo,
			StartedAt: inLoc(r.StartedAt, loc), DeadlineAt: inLoc(r.DeadlineAt, loc), SubmittedAt: inLoc(r.SubmittedAt, loc),
			Answered: r.Answered})
	}
	return res, nil
}

// Results merekap nilai sesuai score_policy (query 9.6).
func (s *Service) Results(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ResultsResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Results(ctx, id, row.ScorePolicy)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	participants, err := s.repo.EligibleCount(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loc := location(row.Timezone)
	res := &ResultsResponse{ScorePolicy: row.ScorePolicy, PassingScore: row.PassingScore,
		ResultsPublishedAt: inLoc(row.ResultsPublishedAt, loc), Items: make([]ResultItem, 0, len(rows))}
	res.Summary.Participants = int(participants)
	sum, scored := 0.0, 0
	for _, r := range rows {
		item := ResultItem{StudentID: r.StudentID, Name: r.Name, NIS: r.NIS, ClassName: r.ClassName, AttemptID: r.AttemptID,
			AttemptNo: r.AttemptNo, TotalScore: r.TotalScore, MaxScore: r.MaxScore, ScorePercent: r.ScorePercent,
			GradingStatus: r.GradingStatus, SubmittedAt: inLoc(r.SubmittedAt, loc)}
		res.Summary.Submitted++
		if r.GradingStatus != "complete" {
			res.Summary.Pending++
		}
		if r.ScorePercent != nil {
			sum += *r.ScorePercent
			scored++
			if row.PassingScore != nil {
				passed := *r.ScorePercent >= *row.PassingScore
				item.Passed = &passed
				if passed {
					res.Summary.Passed++
				}
			}
		}
		res.Items = append(res.Items, item)
	}
	if scored > 0 {
		avg := float64(int(sum/float64(scored)*100+0.5)) / 100
		res.Summary.Average = &avg
	}
	return res, nil
}

// PublishResults mengisi results_published_at (untuk result_visibility = manual).
func (s *Service) PublishResults(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status != StatusPublished {
		return nil, apperror.BadRequest("Hasil hanya dapat dipublikasikan untuk jadwal yang sudah dipublikasikan")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdateFields(ctx, row.SchoolID, id, map[string]any{"results_published_at": s.now().UTC()}); err != nil {
			return err
		}
		return s.record(ctx, &row.Schedule, "exam_schedule.publish_results", map[string]any{})
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// ---- helper ----

func (s *Service) find(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleRow, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return row, nil
}

func (s *Service) findEditable(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ScheduleRow, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if !canEdit(actor, &row.Schedule) {
		return nil, apperror.Forbidden("Jadwal ini hanya dapat dilihat")
	}
	return row, nil
}

func (s *Service) participant(ctx context.Context, scheduleID, studentID uuid.UUID) (*ParticipantResponse, error) {
	rows, err := s.repo.Participants(ctx, scheduleID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for i := range rows {
		if rows[i].StudentID == studentID {
			res := toParticipant(&rows[i])
			return &res, nil
		}
	}
	return nil, apperror.NotFound("Peserta tidak ditemukan")
}

// apply mengisi jadwal dari request, beserta default dan validasi lintas field.
func (s *Service) apply(ctx context.Context, sc *Schedule, req ScheduleRequest) error {
	if req.ExamID != sc.ExamID || sc.ID == uuid.Nil {
		status, err := s.exams.ExamStatus(ctx, sc.SchoolID, req.ExamID)
		if apperror.HasCode(err, apperror.CodeNotFound) {
			return apperror.Validation([]apperror.FieldError{{Field: "exam_id", Message: "paket ujian tidak ditemukan"}})
		}
		if err != nil {
			return apperror.Internal(err)
		}
		if status != "published" {
			return apperror.Validation([]apperror.FieldError{{Field: "exam_id", Message: "jadwal hanya dapat dibuat untuk paket ujian yang sudah dipublikasikan"}})
		}
	}
	ev, err := s.event(ctx, sc.SchoolID, req.ExamEventID)
	if apperror.HasCode(err, apperror.CodeNotFound) {
		return apperror.Validation([]apperror.FieldError{{Field: "exam_event_id", Message: "event ujian tidak ditemukan"}})
	}
	if err != nil {
		return err
	}
	if err := requireActive(ev); err != nil {
		return err
	}

	// Semester dan tahun pelajaran mengikuti event.
	sc.ExamID, sc.ExamEventID = req.ExamID, ev.ID
	sc.SemesterID, sc.AcademicYearID = ev.SemesterID, ev.AcademicYearID
	sc.Title = strings.TrimSpace(req.Title)
	sc.Category = orDefault(req.Category, CategoryMain)
	if sc.RemedialOfScheduleID != nil {
		sc.Category = CategoryRemedial
	}
	sc.StartsAt, sc.EndsAt, sc.DurationMinutes = req.StartsAt.UTC(), req.EndsAt.UTC(), req.DurationMinutes
	sc.HardDeadline = req.HardDeadline == nil || *req.HardDeadline
	sc.ShuffleQuestions, sc.ShuffleOptions = req.ShuffleQuestions, req.ShuffleOptions
	sc.MaxAttempts = req.MaxAttempts
	if sc.MaxAttempts == 0 {
		sc.MaxAttempts = 1
	}
	sc.ScorePolicy = orDefault(req.ScorePolicy, "best")
	sc.PassingScore = req.PassingScore
	sc.ResultVisibility = orDefault(req.ResultVisibility, VisibilityHidden)
	sc.ReviewVisibility = orDefault(req.ReviewVisibility, VisibilityHidden)

	sc.TokenLength = req.TokenLength
	if sc.TokenLength == 0 {
		sc.TokenLength = 6
	}
	if req.TokenEnabled {
		sc.TokenRotateMinutes = req.TokenRotateMinutes
		if !sc.TokenEnabled || len(sc.TokenSecret) == 0 {
			if sc.TokenSecret, err = examtoken.NewSecret(); err != nil {
				return apperror.Internal(err)
			}
		}
	} else {
		sc.TokenRotateMinutes, sc.TokenSecret = nil, nil
	}
	sc.TokenEnabled = req.TokenEnabled
	if err := validateWindow(sc); err != nil {
		return err
	}
	return checkWindow(sc, ev)
}

// event mengambil event induk jadwal; error dari modul examevent sudah berupa apperror.
func (s *Service) event(ctx context.Context, schoolID, eventID uuid.UUID) (*EventInfo, error) {
	ev, err := s.events.Event(ctx, schoolID, eventID)
	if err != nil {
		if _, ok := apperror.As(err); ok {
			return nil, err
		}
		return nil, apperror.Internal(err)
	}
	return ev, nil
}

// requireActive: jadwal hanya dapat dibuat, digeser, atau dipublikasikan pada event aktif.
func requireActive(ev *EventInfo) error {
	if ev.Status == eventActive {
		return nil
	}
	msg := "Event ujian " + ev.Name + " belum aktif; selesaikan pembayaran event terlebih dahulu"
	switch ev.Status {
	case "closed":
		msg = "Event ujian " + ev.Name + " sudah ditutup"
	case "cancelled":
		msg = "Event ujian " + ev.Name + " sudah dibatalkan"
	}
	return apperror.Coded(CodeEventNotActive, http.StatusConflict, msg)
}

// checkWindow: waktu jadwal harus di dalam starts_on..ends_on event menurut zona waktu sekolah.
func checkWindow(sc *Schedule, ev *EventInfo) error {
	from, to := EventBounds(ev)
	if sc.StartsAt.Before(from) || sc.EndsAt.After(to) {
		return apperror.Validation([]apperror.FieldError{{Field: "starts_at",
			Message: "waktu jadwal harus di dalam rentang event (" + ev.StartsOn.String() + " s.d. " + ev.EndsOn.String() + ")"}})
	}
	return nil
}

// EventBounds mengubah rentang tanggal event menjadi [awal hari mulai, awal hari setelah selesai)
// dalam zona waktu sekolah.
func EventBounds(ev *EventInfo) (time.Time, time.Time) {
	loc := location(ev.Timezone)
	from := time.Date(ev.StartsOn.Year(), ev.StartsOn.Month(), ev.StartsOn.Day(), 0, 0, 0, 0, loc)
	to := time.Date(ev.EndsOn.Year(), ev.EndsOn.Month(), ev.EndsOn.Day()+1, 0, 0, 0, 0, loc)
	return from, to
}

func validateWindow(sc *Schedule) error {
	if !sc.EndsAt.After(sc.StartsAt) {
		return apperror.Validation([]apperror.FieldError{{Field: "ends_at", Message: "harus setelah waktu mulai"}})
	}
	if sc.HardDeadline && time.Duration(sc.DurationMinutes)*time.Minute > sc.EndsAt.Sub(sc.StartsAt) {
		return apperror.Validation([]apperror.FieldError{{Field: "duration_minutes",
			Message: "durasi melebihi rentang waktu jadwal; perlebar rentang atau matikan hard_deadline"}})
	}
	return nil
}

func (s *Service) detail(ctx context.Context, actor identity.Identity, row *ScheduleRow) (*ScheduleResponse, error) {
	classes, err := s.repo.Classes(ctx, row.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	attempts, err := s.repo.AttemptCount(ctx, row.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := s.toResponse(row, canEdit(actor, &row.Schedule), attempts > 0, classes)
	return &res, nil
}

func (s *Service) toResponse(row *ScheduleRow, canEdit, hasAttempts bool, classes []ClassRef) ScheduleResponse {
	loc := location(row.Timezone)
	res := ScheduleResponse{
		ID: row.ID, SchoolID: row.SchoolID, ExamID: row.ExamID, ExamTitle: row.ExamTitle, SubjectID: row.SubjectID,
		SubjectName: row.SubjectName, ExamEventID: row.ExamEventID, ExamEventName: row.ExamEventName,
		ExamEventStatus: row.ExamEventStatus, SemesterID: row.SemesterID, AcademicYearID: row.AcademicYearID, Title: row.Title,
		Category: row.Category, RemedialOfScheduleID: row.RemedialOfScheduleID, Timezone: loc.String(),
		StartsAt: row.StartsAt.In(loc), EndsAt: row.EndsAt.In(loc), DurationMinutes: row.DurationMinutes,
		HardDeadline: row.HardDeadline, ShuffleQuestions: row.ShuffleQuestions, ShuffleOptions: row.ShuffleOptions,
		TokenEnabled: row.TokenEnabled, TokenLength: row.TokenLength, TokenRotateMinutes: row.TokenRotateMinutes,
		MaxAttempts: row.MaxAttempts, ScorePolicy: row.ScorePolicy, PassingScore: row.PassingScore,
		ResultVisibility: row.ResultVisibility, ReviewVisibility: row.ReviewVisibility, Status: row.Status,
		TimeState: timeState(&row.Schedule, s.now()), HasAttempts: hasAttempts,
		PublishedAt: inLoc(row.PublishedAt, loc), ResultsPublishedAt: inLoc(row.ResultsPublishedAt, loc),
		CreatedBy: row.CreatedBy, CreatorName: row.CreatorName, CanEdit: canEdit,
		CreatedAt: row.CreatedAt.In(loc), UpdatedAt: row.UpdatedAt.In(loc),
	}
	if classes != nil {
		res.Classes = toClasses(classes)
	}
	return res
}

// timeState diturunkan dari starts_at dan ends_at (tidak disimpan).
func timeState(sc *Schedule, now time.Time) string {
	switch {
	case now.Before(sc.StartsAt):
		return "upcoming"
	case !now.Before(sc.EndsAt):
		return "finished"
	default:
		return "open"
	}
}

func toClasses(rows []ClassRef) []ClassResponse {
	out := make([]ClassResponse, 0, len(rows))
	for _, c := range rows {
		out = append(out, ClassResponse{ID: c.ID, Name: c.Name, GradeLevel: c.GradeLevel})
	}
	return out
}

func toParticipant(r *ParticipantRow) ParticipantResponse {
	return ParticipantResponse{StudentID: r.StudentID, Name: r.Name, NIS: r.NIS, NISN: r.NISN, ClassID: r.ClassID,
		ClassName: r.ClassName, Source: r.Source, Status: r.Status, ExtraTimeMinutes: r.ExtraTimeMinutes,
		ExtraAttempts: r.ExtraAttempts, Note: r.Note, Attempts: r.Attempts, Preview: r.Preview}
}

var locations sync.Map

// location memuat zona waktu sekolah (tersimpan di cache); zona tidak dikenal → UTC.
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

func rotateMinutes(v *int16) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func mapRepoError(err error) error {
	var ge *GuardError
	var ae *apperror.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ae):
		return ae
	case errors.As(err, &ge):
		return apperror.Conflict(ge.Message)
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Jadwal ujian tidak ditemukan")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Jadwal masih dipakai")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data jadwal tidak konsisten dengan data sekolah")
	default:
		return apperror.Internal(err)
	}
}
