package leave

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// Kode error izin (issue-presensi.md, tabel kode error).
const (
	CodeNoSchoolDay      apperror.Code = "LEAVE_NO_SCHOOL_DAY"
	CodeRangeTooLong     apperror.Code = "LEAVE_RANGE_TOO_LONG"
	CodeBackdateExceeded apperror.Code = "LEAVE_BACKDATE_EXCEEDED"
	CodeProofRequired    apperror.Code = "LEAVE_PROOF_REQUIRED"
	CodeOverlap          apperror.Code = "LEAVE_OVERLAP"
	CodeNotPending       apperror.Code = "LEAVE_NOT_PENDING"
)

// maxProofs adalah jumlah maksimal berkas bukti per pengajuan.
const maxProofs = 3

// menuLeaves: pemegang attendance_leaves.view melihat semua izin di sekolahnya.
const menuLeaves = "attendance_leaves"

func unprocessable(code apperror.Code, msg string) error {
	return apperror.Coded(code, http.StatusUnprocessableEntity, msg)
}

// Rules adalah aturan pengajuan izin dari pengaturan presensi sekolah.
type Rules struct {
	ProofRequired bool
	MaxDays       int
	BackdateDays  int
	Timezone      string
}

// AttendanceEffects adalah kebutuhan modul leave terhadap modul attendance. ApplyLeave dan
// RevokeLeave dipanggil di dalam transaksi yang sama dengan perubahan status izin.
type AttendanceEffects interface {
	Rules(ctx context.Context, schoolID uuid.UUID) (*Rules, date.Date, error)
	CountSchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) (int, error)
	ApplyLeave(ctx context.Context, in Effect) (int, error)
	RevokeLeave(ctx context.Context, in Effect) (int, error)
}

// Effect adalah izin yang diwujudkan atau dibatalkan pada data presensi.
type Effect struct {
	SchoolID, LeaveID, StudentID, ActorID uuid.UUID
	LeaveType                             string
	StartDate, EndDate                    date.Date
	Reason                                string
}

// ProofStore adalah kebutuhan terhadap modul media (bukti izin dan URL bertanda tangan).
type ProofStore interface {
	LeaveProofs(ctx context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	SignedURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error)
}

type PermissionChecker interface {
	HasPermission(ctx context.Context, roleID uuid.UUID, menuCode, action string) (bool, error)
}

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi alur pengajuan, keputusan, dan pembatalan izin.
type Service struct {
	repo   Repository
	effect AttendanceEffects
	proofs ProofStore
	perms  PermissionChecker
	tx     Transactor
	clock  clock.Clock
}

func NewService(repo Repository, effect AttendanceEffects, proofs ProofStore, perms PermissionChecker, tx Transactor, clk clock.Clock) *Service {
	return &Service{repo: repo, effect: effect, proofs: proofs, perms: perms, tx: tx, clock: clk}
}

func (s *Service) student(ctx context.Context, actor identity.Identity) (*StudentRef, error) {
	st, err := s.repo.StudentByUser(ctx, actor.UserID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.Forbidden("Pengajuan izin hanya untuk akun siswa aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return st, nil
}

// Create mengajukan izin (status awal pending).
func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateRequest) (*LeaveResponse, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, err
	}
	rules, today, err := s.effect.Rules(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > 1000 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "reason", Message: "harus 3 sampai 1000 karakter"}})
	}
	start, end, err := parseRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	if start.Before(date.Of(today.AddDate(0, 0, -rules.BackdateDays))) {
		return nil, unprocessable(CodeBackdateExceeded,
			"Izin hanya dapat diajukan mundur paling lama "+strconv.Itoa(rules.BackdateDays)+" hari")
	}
	if days := daysBetween(start, end); days > rules.MaxDays {
		return nil, unprocessable(CodeRangeTooLong, "Satu izin paling lama "+strconv.Itoa(rules.MaxDays)+" hari")
	}
	n, err := s.effect.CountSchoolDays(ctx, st.SchoolID, start, end)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, unprocessable(CodeNoSchoolDay, "Rentang izin tidak memuat hari sekolah")
	}
	ids, err := s.checkProofs(ctx, actor, st, req.MediaIDs, rules.ProofRequired)
	if err != nil {
		return nil, err
	}

	r := &Request{SchoolID: st.SchoolID, StudentID: st.ID, LeaveType: req.LeaveType, StartDate: start, EndDate: end,
		Reason: reason, Status: StatusPending, SubmittedAt: s.clock.Now()}
	if err := s.repo.Create(ctx, r, ids); err != nil {
		if errors.Is(err, ErrOverlap) {
			return nil, apperror.Coded(CodeOverlap, http.StatusConflict, "Tanggal izin tumpang tindih dengan izin lain yang masih aktif")
		}
		return nil, apperror.Internal(err)
	}
	return s.get(ctx, st.SchoolID, r.ID)
}

// checkProofs: maks 3, minimal 1 bila wajib; harus bukti izin milik pengunggah, belum dihapus,
// dan belum terlampir pada izin lain.
func (s *Service) checkProofs(ctx context.Context, actor identity.Identity, st *StudentRef, raw []uuid.UUID, required bool) ([]uuid.UUID, error) {
	ids := dedupe(raw)
	if len(ids) > maxProofs {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "media_ids", Message: "maksimal 3 berkas bukti"}})
	}
	if required && len(ids) == 0 {
		return nil, unprocessable(CodeProofRequired, "Bukti izin wajib dilampirkan")
	}
	if len(ids) == 0 {
		return ids, nil
	}
	owned, err := s.proofs.LeaveProofs(ctx, st.SchoolID, actor.UserID, ids)
	if err != nil {
		return nil, err
	}
	if len(owned) != len(ids) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "media_ids", Message: "bukti tidak ditemukan atau bukan milik Anda"}})
	}
	attached, err := s.repo.AttachedMedia(ctx, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if len(attached) > 0 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "media_ids", Message: "bukti sudah terlampir pada izin lain"}})
	}
	return ids, nil
}

// Mine adalah daftar izin milik siswa yang login.
func (s *Service) Mine(ctx context.Context, actor identity.Identity, page, limit int) ([]LeaveResponse, pagination.Meta, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	return s.list(ctx, ListFilter{SchoolID: st.SchoolID, StudentID: &st.ID}, page, limit)
}

// List adalah antrean dan riwayat izin sekolah untuk admin presensi (query 9.10 diperluas).
func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]LeaveResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	switch q.Status {
	case "", StatusPending, StatusApproved, StatusRejected, StatusCancelled:
	default:
		return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "status",
			Message: "harus pending, approved, rejected, atau cancelled"}})
	}
	f := ListFilter{SchoolID: schoolID, Status: q.Status, ClassID: q.ClassID, Search: strings.TrimSpace(q.Search)}
	for field, raw := range map[string]string{"date_from": q.DateFrom, "date_to": q.DateTo} {
		if raw == "" {
			continue
		}
		d, err := date.Parse(raw)
		if err != nil {
			return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: field, Message: "format tanggal harus YYYY-MM-DD"}})
		}
		if field == "date_from" {
			f.From = &d
		} else {
			f.To = &d
		}
	}
	return s.list(ctx, f, q.Page, q.Limit)
}

func (s *Service) list(ctx context.Context, f ListFilter, page, limit int) ([]LeaveResponse, pagination.Meta, error) {
	p := pagination.New(page, limit)
	f.Offset, f.Limit = p.Offset(), p.Limit
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	files, err := s.repo.Files(ctx, ids)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	loc := s.location(ctx, f.SchoolID)
	out := make([]LeaveResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toResponse(&rows[i], files, loc))
	}
	return out, pagination.NewMeta(p, total), nil
}

// Get: pemilik (siswa) atau pemegang attendance_leaves.view di sekolah yang sama; lainnya 404.
func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*LeaveResponse, error) {
	row, err := s.visible(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.get(ctx, row.SchoolID, row.ID)
}

// FileURL mengembalikan URL bertanda tangan bukti izin (PDF dipaksa diunduh).
func (s *Service) FileURL(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id, mediaID uuid.UUID) (*FileURLResponse, error) {
	row, err := s.visible(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	files, err := s.repo.Files(ctx, []uuid.UUID{row.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, f := range files {
		if f.MediaID == mediaID {
			url, exp, err := s.proofs.SignedURL(ctx, row.SchoolID, mediaID)
			if err != nil {
				return nil, err
			}
			return &FileURLResponse{URL: url, ExpiresAt: exp}, nil
		}
	}
	return nil, apperror.NotFound("Berkas bukti tidak ditemukan pada izin ini")
}

func (s *Service) visible(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*Row, error) {
	admin, err := s.perms.HasPermission(ctx, actor.RoleID, menuLeaves, "view")
	if err != nil {
		return nil, apperror.Internal(err)
	}
	notFound := apperror.NotFound("Izin tidak ditemukan")
	if admin {
		schoolID, err := actor.SchoolScope(schoolParam)
		if err != nil {
			return nil, err
		}
		row, err := s.repo.Find(ctx, schoolID, id)
		if errors.Is(err, ErrNotFound) {
			return nil, notFound
		}
		if err != nil {
			return nil, apperror.Internal(err)
		}
		return row, nil
	}
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, notFound
	}
	row, err := s.repo.Find(ctx, st.SchoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && row.StudentID != st.ID) {
		return nil, notFound
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return row, nil
}

// Cancel: siswa membatalkan izin miliknya yang masih pending.
func (s *Service) Cancel(ctx context.Context, actor identity.Identity, id uuid.UUID) (*LeaveResponse, error) {
	st, err := s.student(ctx, actor)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.Find(ctx, st.SchoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && row.StudentID != st.ID) {
		return nil, apperror.NotFound("Izin tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	ok, err := s.repo.Cancel(ctx, st.SchoolID, id, actor.UserID, StatusPending, nil, s.clock.Now())
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, notPending()
	}
	return s.get(ctx, st.SchoolID, id)
}

// Approve menyetujui izin dan mewujudkannya menjadi presensi dalam satu transaksi.
func (s *Service) Approve(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req DecisionRequest) (*LeaveResponse, error) {
	schoolID, err := s.decider(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	applied := 0
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		r, err := s.repo.Approve(ctx, schoolID, id, actor.UserID, optional(req.Note), s.clock.Now())
		if err != nil {
			return apperror.Internal(err)
		}
		if r == nil {
			return s.missingOrDecided(ctx, schoolID, id)
		}
		applied, err = s.effect.ApplyLeave(ctx, Effect{SchoolID: schoolID, LeaveID: r.ID, StudentID: r.StudentID,
			ActorID: actor.UserID, LeaveType: r.LeaveType, StartDate: r.StartDate, EndDate: r.EndDate})
		return err
	})
	if err != nil {
		return nil, wrap(err)
	}
	res, err := s.get(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	res.AppliedDays = &applied
	return res, nil
}

// Reject menolak izin; catatan wajib. Tidak menyentuh data presensi.
func (s *Service) Reject(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req DecisionRequest) (*LeaveResponse, error) {
	schoolID, err := s.decider(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	note, err := requiredNote(req.Note)
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.Reject(ctx, schoolID, id, actor.UserID, note, s.clock.Now())
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, s.missingOrDecided(ctx, schoolID, id)
	}
	return s.get(ctx, schoolID, id)
}

// Revoke membatalkan izin yang sudah disetujui (admin): dampak presensi dibatalkan (query 9.4)
// lalu status menjadi cancelled, dalam satu transaksi. Catatan wajib.
func (s *Service) Revoke(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req DecisionRequest) (*LeaveResponse, error) {
	schoolID, err := s.decider(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	note, err := requiredNote(req.Note)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Izin tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if row.Status != StatusApproved {
		return nil, apperror.Coded(CodeNotPending, http.StatusConflict, "Hanya izin yang sudah disetujui yang dapat dibatalkan")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		ok, err := s.repo.Cancel(ctx, schoolID, id, actor.UserID, StatusApproved, &note, s.clock.Now())
		if err != nil {
			return apperror.Internal(err)
		}
		if !ok {
			return apperror.Coded(CodeNotPending, http.StatusConflict, "Izin sudah berubah status")
		}
		_, err = s.effect.RevokeLeave(ctx, Effect{SchoolID: schoolID, LeaveID: id, StudentID: row.StudentID,
			ActorID: actor.UserID, Reason: note})
		return err
	})
	if err != nil {
		return nil, wrap(err)
	}
	return s.get(ctx, schoolID, id)
}

// ---- helper ----

// decider: keputusan dicatat dengan FK (user, sekolah), jadi hanya pengguna sekolah.
func (s *Service) decider(actor identity.Identity, schoolParam *uuid.UUID) (uuid.UUID, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return uuid.Nil, err
	}
	if actor.IsPlatform() {
		return uuid.Nil, apperror.Forbidden("Keputusan izin hanya oleh pengguna sekolah")
	}
	return schoolID, nil
}

func (s *Service) missingOrDecided(ctx context.Context, schoolID, id uuid.UUID) error {
	if _, err := s.repo.Find(ctx, schoolID, id); errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Izin tidak ditemukan")
	}
	return notPending()
}

func notPending() error {
	return apperror.Coded(CodeNotPending, http.StatusConflict, "Izin sudah diputuskan atau dibatalkan")
}

func (s *Service) get(ctx context.Context, schoolID, id uuid.UUID) (*LeaveResponse, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Izin tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	files, err := s.repo.Files(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toResponse(row, files, s.location(ctx, schoolID))
	return &res, nil
}

var locations sync.Map

func (s *Service) location(ctx context.Context, schoolID uuid.UUID) *time.Location {
	rules, _, err := s.effect.Rules(ctx, schoolID)
	name := "Asia/Jakarta"
	if err == nil && rules.Timezone != "" {
		name = rules.Timezone
	}
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
	}
	locations.Store(name, loc)
	return loc
}

func toResponse(r *Row, files []FileRow, loc *time.Location) LeaveResponse {
	res := LeaveResponse{ID: r.ID, Student: StudentView{ID: r.StudentID, Name: r.StudentName, NIS: r.NIS, ClassName: r.ClassName},
		LeaveType: r.LeaveType, StartDate: r.StartDate, EndDate: r.EndDate, Days: daysBetween(r.StartDate, r.EndDate),
		Reason: r.Reason, Status: r.Status, Files: []FileView{}, FileCount: r.FileCount,
		SubmittedAt: r.SubmittedAt.In(loc), DecidedBy: r.DeciderName, DecidedAt: inLoc(r.DecidedAt, loc),
		DecisionNote: r.DecisionNote, CancelledBy: r.CancellerName, CancelledAt: inLoc(r.CancelledAt, loc),
		CancelNote: r.CancelNote}
	for _, f := range files {
		if f.LeaveRequestID == r.ID {
			res.Files = append(res.Files, FileView{MediaID: f.MediaID, OriginalName: f.OriginalName, MimeType: f.MimeType, SizeBytes: f.SizeBytes})
		}
	}
	return res
}

func parseRange(startRaw, endRaw string) (date.Date, date.Date, error) {
	start, err := date.Parse(startRaw)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "start_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	end, err := date.Parse(endRaw)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	if end.Before(start) {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "tidak boleh sebelum tanggal mulai"}})
	}
	return start, end, nil
}

// daysBetween menghitung hari kalender inklusif.
func daysBetween(a, b date.Date) int { return int(b.Sub(a.Time).Hours()/24) + 1 }

func requiredNote(note string) (string, error) {
	n := strings.TrimSpace(note)
	if utf8.RuneCountInString(n) < 3 {
		return "", apperror.Validation([]apperror.FieldError{{Field: "note", Message: "catatan wajib diisi (minimal 3 karakter)"}})
	}
	return n, nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func wrap(err error) error {
	if ae, ok := apperror.As(err); ok {
		return ae
	}
	return apperror.Internal(err)
}
