package learningdoc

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
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

// Kode menu dasar hak akses (seed migrasi 000050). Dipakai service untuk akses berkas.
const (
	menuTypes  = "learning_doc_types"
	menuMine   = "my_learning_docs"
	menuReview = "learning_doc_review"
	menuRecap  = "learning_doc_recap"
)

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// AssignmentSource memberi tugas mengajar satu semester (modul teachingassignment lewat adapter).
// teacherID nil = semua guru.
type AssignmentSource interface {
	Assignments(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]Assignment, error)
}

// FileStore menyimpan berkas di media (MinIO) lewat adapter.
type FileStore interface {
	Store(ctx context.Context, schoolID, uploader uuid.UUID, filename, mime string, data []byte) (uuid.UUID, error)
	Discard(ctx context.Context, schoolID, mediaID uuid.UUID) error
	DownloadURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error)
}

type PermissionChecker interface {
	HasPermission(ctx context.Context, roleID uuid.UUID, menuCode, action string) (bool, error)
}

// Options mengatur batas unggahan.
type Options struct {
	MaxFileBytes int64
	MaxFiles     int
}

// Service berisi jenis perangkat, pengaturan semester, kewajiban turunan tugas mengajar,
// pengumpulan, verifikasi, dan rekap kelengkapan.
type Service struct {
	repo        Repository
	assignments AssignmentSource
	files       FileStore
	perms       PermissionChecker
	tx          Transactor
	clock       clock.Clock
	opts        Options
	audit       audit.Recorder
}

// UseAudit memasang pencatat audit untuk aksi verifikasi (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

func NewService(repo Repository, assignments AssignmentSource, files FileStore, perms PermissionChecker, tx Transactor,
	clk clock.Clock, opts Options) *Service {
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = 10 * 1024 * 1024
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = 10
	}
	return &Service{repo: repo, assignments: assignments, files: files, perms: perms, tx: tx, clock: clk, opts: opts,
		audit: audit.Nop{}}
}

func (s *Service) semester(ctx context.Context, schoolID uuid.UUID, q, h string) (*semesterctx.Semester, error) {
	return semesterctx.Resolve(ctx, s.repo, schoolID, q, h)
}

var locations sync.Map

func loadLocation(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc, _ = time.LoadLocation("Asia/Jakarta")
	}
	locations.Store(name, loc)
	return loc
}

// location adalah zona waktu sekolah.
func (s *Service) location(ctx context.Context, schoolID uuid.UUID) (*time.Location, error) {
	tz, err := s.repo.SchoolTimezone(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return loadLocation(tz), nil
}

// today adalah tanggal lokal sekolah.
func (s *Service) today(ctx context.Context, schoolID uuid.UUID) (date.Date, error) {
	loc, err := s.location(ctx, schoolID)
	if err != nil {
		return date.Date{}, err
	}
	return date.Of(s.clock.Now().In(loc)), nil
}

// schoolUser: unggah dan verifikasi hanya oleh pengguna sekolah (FK pelaku ke users sekolah).
func schoolUser(actor identity.Identity, what string) (uuid.UUID, error) {
	if actor.SchoolID == nil {
		return uuid.Nil, apperror.Forbidden(what + " hanya oleh pengguna sekolah")
	}
	return *actor.SchoolID, nil
}

func trimmed(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func semRef(s *semesterctx.Semester) SemesterRef {
	return SemesterRef{ID: s.ID, Term: s.Term, AcademicYear: s.AcademicYear}
}

// ---- jenis perangkat ----

func toType(t *DocType) DocTypeResponse {
	return DocTypeResponse{ID: t.ID, Code: t.Code, Name: t.Name, Description: t.Description, Scope: t.Scope,
		IsRequired: t.IsRequired, SortOrder: t.SortOrder, IsActive: t.IsActive, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func typeRef(t *DocType) DocTypeRef {
	return DocTypeRef{ID: t.ID, Code: t.Code, Name: t.Name, Scope: t.Scope}
}

func (s *Service) ListTypes(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) ([]DocTypeResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	list, err := s.repo.ListTypes(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]DocTypeResponse, 0, len(list))
	for i := range list {
		out = append(out, toType(&list[i]))
	}
	return out, nil
}

func validCode(code string) bool {
	if code == "" || len(code) > 30 {
		return false
	}
	for _, r := range code {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func typeFrom(schoolID uuid.UUID, req DocTypeRequest) (*DocType, error) {
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if !validCode(code) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "code", Message: "hanya huruf, angka, _ dan -, maksimal 30 karakter"}})
	}
	name := strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 100 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "name", Message: "harus 2 sampai 100 karakter"}})
	}
	t := &DocType{SchoolID: schoolID, Code: code, Name: name, Description: trimmed(req.Description), Scope: req.Scope,
		IsRequired: true, SortOrder: req.SortOrder, IsActive: true}
	if req.IsRequired != nil {
		t.IsRequired = *req.IsRequired
	}
	if req.IsActive != nil {
		t.IsActive = *req.IsActive
	}
	return t, nil
}

func typeErr(err error) error {
	switch {
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Kode jenis perangkat sudah dipakai")
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Jenis perangkat tidak ditemukan")
	case errors.Is(err, ErrInUse):
		return apperror.Coded(CodeInUse, http.StatusConflict, "Jenis perangkat sudah memiliki pengumpulan; nonaktifkan saja")
	}
	return apperror.Internal(err)
}

func (s *Service) CreateType(ctx context.Context, actor identity.Identity, req DocTypeRequest) (*DocTypeResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	t, err := typeFrom(schoolID, req)
	if err != nil {
		return nil, err
	}
	if err := s.repo.CreateType(ctx, t); err != nil {
		return nil, typeErr(err)
	}
	return s.getType(ctx, schoolID, t.ID)
}

func (s *Service) getType(ctx context.Context, schoolID, id uuid.UUID) (*DocTypeResponse, error) {
	t, err := s.repo.FindType(ctx, schoolID, id)
	if err != nil {
		return nil, typeErr(err)
	}
	res := toType(t)
	return &res, nil
}

// UpdateType mengganti seluruh field. Scope tidak boleh diubah bila sudah ada pengumpulan
// (satuan baris lama akan berbeda).
func (s *Service) UpdateType(ctx context.Context, actor identity.Identity, id uuid.UUID, req DocTypeRequest) (*DocTypeResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	old, err := s.repo.FindType(ctx, schoolID, id)
	if err != nil {
		return nil, typeErr(err)
	}
	t, err := typeFrom(schoolID, req)
	if err != nil {
		return nil, err
	}
	t.ID = id
	if t.Scope != old.Scope {
		used, err := s.repo.TypeUsed(ctx, id)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if used {
			return nil, apperror.Coded(CodeInUse, http.StatusConflict, "Satuan (scope) tidak dapat diubah karena sudah ada pengumpulan")
		}
	}
	if err := s.repo.UpdateType(ctx, t); err != nil {
		return nil, typeErr(err)
	}
	return s.getType(ctx, schoolID, id)
}

func (s *Service) DeleteType(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteType(ctx, schoolID, id); err != nil {
		return typeErr(err)
	}
	return nil
}

// LoadPreset memuat jenis perangkat bawaan (merdeka atau k13). Idempoten: kode yang sudah ada
// (termasuk yang sudah diubah sekolah) dilewati.
func (s *Service) LoadPreset(ctx context.Context, actor identity.Identity, req PresetRequest) (*PresetResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	types, ok := presetTypes(schoolID, req.Preset)
	if !ok {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "preset", Message: "harus merdeka atau k13"}})
	}
	saved, err := s.repo.InsertTypesIgnore(ctx, types)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &PresetResponse{Preset: req.Preset, Created: saved, Skipped: []string{}}
	created := map[string]bool{}
	for _, c := range saved {
		created[c] = true
	}
	for _, t := range types {
		if !created[t.Code] {
			res.Skipped = append(res.Skipped, t.Code)
		}
	}
	if res.Items, err = s.ListTypes(ctx, actor, &schoolID); err != nil {
		return nil, err
	}
	return res, nil
}

// ---- pengaturan semester ----

func (s *Service) rules(ctx context.Context, schoolID, semesterID uuid.UUID) ([]DocType, []Requirement, error) {
	types, err := s.repo.ListTypes(ctx, schoolID)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	reqs, err := s.repo.Requirements(ctx, semesterID)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	return types, reqs, nil
}

func (s *Service) ListRequirements(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*RequirementListResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	types, reqs, err := s.rules(ctx, schoolID, sem.ID)
	if err != nil {
		return nil, err
	}
	byType := map[uuid.UUID]Requirement{}
	for _, r := range reqs {
		byType[r.DocTypeID] = r
	}
	res := &RequirementListResponse{Semester: semRef(sem), Items: make([]RequirementItem, 0, len(types))}
	for i := range types {
		t := &types[i]
		it := RequirementItem{DocType: typeRef(t), IsRequired: t.IsRequired, IsActive: t.IsActive}
		if r, ok := byType[t.ID]; ok {
			it.Configured, it.DueDate = true, r.DueDate
			it.IsActive = t.IsActive && r.IsActive
		}
		res.Items = append(res.Items, it)
	}
	return res, nil
}

// PutRequirements menyimpan batas waktu dan pengecualian per jenis untuk semester kerja (upsert).
func (s *Service) PutRequirements(ctx context.Context, actor identity.Identity, req RequirementsRequest, semQ, semH string) (*RequirementListResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	types, err := s.repo.ListTypes(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	known := map[uuid.UUID]bool{}
	for _, t := range types {
		known[t.ID] = true
	}
	rows := make([]Requirement, 0, len(req.Items))
	seen := map[uuid.UUID]bool{}
	var fields []apperror.FieldError
	for i, it := range req.Items {
		field := "items[" + strconv.Itoa(i) + "]"
		if !known[it.DocTypeID] {
			fields = append(fields, apperror.FieldError{Field: field + ".doc_type_id", Message: "jenis perangkat tidak ditemukan"})
			continue
		}
		if seen[it.DocTypeID] {
			fields = append(fields, apperror.FieldError{Field: field + ".doc_type_id", Message: "duplikat"})
			continue
		}
		seen[it.DocTypeID] = true
		row := Requirement{SchoolID: schoolID, SemesterID: sem.ID, DocTypeID: it.DocTypeID, IsActive: true}
		if it.IsActive != nil {
			row.IsActive = *it.IsActive
		}
		if it.DueDate != nil && strings.TrimSpace(*it.DueDate) != "" {
			d, err := date.Parse(strings.TrimSpace(*it.DueDate))
			if err != nil {
				fields = append(fields, apperror.FieldError{Field: field + ".due_date", Message: "format tanggal harus YYYY-MM-DD"})
				continue
			}
			row.DueDate = &d
		}
		rows = append(rows, row)
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	if err := s.repo.UpsertRequirements(ctx, rows); err != nil {
		return nil, apperror.Internal(err)
	}
	return s.ListRequirements(ctx, actor, &schoolID, sem.ID.String(), "")
}

// ---- kewajiban ----

// obligations menurunkan kewajiban satu semester (teacherID nil = semua guru) beserta pengumpulannya.
func (s *Service) obligations(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]Obligation, []SubmissionRow, error) {
	types, reqs, err := s.rules(ctx, schoolID, semesterID)
	if err != nil {
		return nil, nil, err
	}
	as, err := s.assignments.Assignments(ctx, schoolID, semesterID, teacherID)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	subs, err := s.repo.ListSubmissions(ctx, SubmissionFilter{SchoolID: schoolID, SemesterID: semesterID, TeacherID: teacherID})
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	obs := Derive(Rules(types, reqs), as)
	orphans := Attach(obs, subs)
	return obs, orphans, nil
}

func toObligation(o *Obligation, today date.Date) ObligationResponse {
	t := o.Rule.Type
	res := ObligationResponse{DocType: typeRef(&t), Required: t.IsRequired, DueDate: o.Rule.DueDate, Overdue: o.Overdue(today),
		Teacher:    TeacherRef{ID: o.TeacherID, Name: o.Teacher.TeacherName, Username: o.Teacher.TeacherUsername},
		Subject:    SubjectRef{ID: o.SubjectID, Code: o.SubjectCode, Name: o.SubjectName},
		GradeLevel: o.GradeLevel, Classes: o.Classes, Status: o.Status()}
	if t.Scope == ScopeClass {
		res.Class = &Ref{ID: o.ClassID, Name: o.ClassName}
	}
	if sub := o.Submission; sub != nil {
		res.SubmissionID, res.Version, res.FileCount = &sub.ID, sub.Version, sub.FileCount
		res.SubmittedAt, res.ReviewedAt, res.ReviewNote = sub.SubmittedAt, sub.ReviewedAt, sub.ReviewNote
	}
	return res
}

// MyObligations: semua perangkat yang harus dikumpulkan guru yang login pada semester kerja,
// diturunkan dari tugas mengajarnya, beserta status terkini.
func (s *Service) MyObligations(ctx context.Context, actor identity.Identity, semQ, semH string) (*MyObligationsResponse, error) {
	schoolID, err := schoolUser(actor, "Perangkat pembelajaran")
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	today, err := s.today(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	obs, _, err := s.obligations(ctx, schoolID, sem.ID, &actor.UserID)
	if err != nil {
		return nil, err
	}
	res := &MyObligationsResponse{Semester: semRef(sem), Today: today, Items: make([]ObligationResponse, 0, len(obs))}
	for i := range obs {
		res.Summary.Add(&obs[i], today)
		res.Items = append(res.Items, toObligation(&obs[i], today))
	}
	return res, nil
}

// ---- pengumpulan oleh guru ----

func notObligation() error {
	return apperror.Coded(CodeNotObligation, http.StatusUnprocessableEntity,
		"Perangkat ini tidak termasuk kewajiban Anda pada semester ini (periksa jenis, mapel, dan tingkat/kelas)")
}

// Upload menambahkan satu berkas ke kewajiban milik guru yang login. Baris pengumpulan dibuat
// saat unggahan pertama. Hanya saat pending atau revisi.
func (s *Service) Upload(ctx context.Context, actor identity.Identity, req UploadRequest, semQ, semH string) (*SubmissionDetail, error) {
	schoolID, err := schoolUser(actor, "Perangkat pembelajaran diunggah")
	if err != nil {
		return nil, err
	}
	mime, err := ValidateFile(req.Filename, req.Data, s.opts.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	obs, _, err := s.obligations(ctx, schoolID, sem.ID, &actor.UserID)
	if err != nil {
		return nil, err
	}
	key := Key{DocTypeID: req.DocTypeID, TeacherID: actor.UserID, SubjectID: req.SubjectID, GradeLevel: req.GradeLevel}
	if req.ClassID != nil {
		key = Key{DocTypeID: req.DocTypeID, TeacherID: actor.UserID, SubjectID: req.SubjectID, ClassID: *req.ClassID}
	}
	var ob *Obligation
	for i := range obs {
		if obs[i].Key == key {
			ob = &obs[i]
			break
		}
	}
	if ob == nil {
		return nil, notObligation()
	}

	// Status diperiksa sebelum menyimpan berkas agar tidak ada objek yatim pada kasus umum.
	if ob.Submission != nil {
		if _, err := Next(ob.Submission.Status, ActionUpload); err != nil {
			return nil, err
		}
	}
	mediaID, err := s.files.Store(ctx, schoolID, actor.UserID, req.Filename, mime, req.Data)
	if err != nil {
		return nil, err
	}
	var subID uuid.UUID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		sub := &Submission{SchoolID: schoolID, SemesterID: sem.ID, DocTypeID: req.DocTypeID, TeacherID: actor.UserID,
			SubjectID: req.SubjectID}
		if ob.Rule.Type.Scope == ScopeClass {
			cid := ob.ClassID
			sub.ClassID = &cid
		} else {
			g := ob.GradeLevel
			sub.GradeLevel = &g
		}
		locked, err := s.repo.EnsureSubmission(ctx, sub)
		if err != nil {
			return apperror.Internal(err)
		}
		subID = locked.ID
		if _, err := Next(locked.Status, ActionUpload); err != nil {
			return err
		}
		n, err := s.repo.CountFiles(ctx, locked.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if n >= s.opts.MaxFiles {
			return apperror.Coded(CodeTooManyFiles, http.StatusUnprocessableEntity,
				"Maksimal "+strconv.Itoa(s.opts.MaxFiles)+" berkas per perangkat; hapus berkas lama terlebih dahulu")
		}
		if err := s.repo.AddFile(ctx, &FileLink{SubmissionID: locked.ID, MediaID: mediaID, SchoolID: schoolID}); err != nil {
			return apperror.Internal(err)
		}
		name := req.Filename
		return s.history(ctx, locked, ActionUpload, locked.Status, actor.UserID, &name)
	})
	if err != nil {
		_ = s.files.Discard(ctx, schoolID, mediaID)
		return nil, err
	}
	return s.detail(ctx, schoolID, subID)
}

func (s *Service) history(ctx context.Context, sub *Submission, action, to string, actorID uuid.UUID, note *string) error {
	h := &History{SchoolID: sub.SchoolID, SubmissionID: sub.ID, Action: action, FromStatus: sub.Status, ToStatus: to,
		Version: sub.Version, ActorID: actorID, Note: note}
	if err := s.repo.AddHistory(ctx, h); err != nil {
		return apperror.Internal(err)
	}
	return nil
}

func submissionNotFound() error { return apperror.NotFound("Pengumpulan perangkat tidak ditemukan") }

// own mengunci pengumpulan milik aktor; milik guru lain dijawab 404.
func (s *Service) own(ctx context.Context, actor identity.Identity, schoolID, id uuid.UUID) (*Submission, error) {
	sub, err := s.repo.LockSubmission(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && sub.TeacherID != actor.UserID) {
		return nil, submissionNotFound()
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return sub, nil
}

// RemoveFile menghapus satu berkas dari pengumpulan milik sendiri (pending atau revisi).
func (s *Service) RemoveFile(ctx context.Context, actor identity.Identity, id, mediaID uuid.UUID) (*SubmissionDetail, error) {
	schoolID, err := schoolUser(actor, "Perangkat pembelajaran diubah")
	if err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		sub, err := s.own(ctx, actor, schoolID, id)
		if err != nil {
			return err
		}
		if _, err := Next(sub.Status, ActionRemove); err != nil {
			return err
		}
		files, err := s.repo.Files(ctx, []uuid.UUID{id})
		if err != nil {
			return apperror.Internal(err)
		}
		var name *string
		for _, f := range files {
			if f.MediaID == mediaID {
				n := f.OriginalName
				name = &n
			}
		}
		if name == nil {
			return apperror.NotFound("Berkas tidak ditemukan")
		}
		if err := s.repo.RemoveFile(ctx, id, mediaID); err != nil {
			return apperror.Internal(err)
		}
		if err := s.history(ctx, sub, ActionRemove, sub.Status, actor.UserID, name); err != nil {
			return err
		}
		return s.files.Discard(ctx, schoolID, mediaID)
	})
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, schoolID, id)
}

// Submit mengajukan pengumpulan milik sendiri untuk diverifikasi (versi bertambah).
func (s *Service) Submit(ctx context.Context, actor identity.Identity, id uuid.UUID, note string) (*SubmissionDetail, error) {
	schoolID, err := schoolUser(actor, "Perangkat pembelajaran diajukan")
	if err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		sub, err := s.own(ctx, actor, schoolID, id)
		if err != nil {
			return err
		}
		to, err := Next(sub.Status, ActionSubmit)
		if err != nil {
			return err
		}
		n, err := s.repo.CountFiles(ctx, id)
		if err != nil {
			return apperror.Internal(err)
		}
		if n == 0 {
			return apperror.Coded(CodeEmpty, http.StatusUnprocessableEntity, "Unggah minimal satu berkas sebelum mengajukan")
		}
		if err := s.history(ctx, sub, ActionSubmit, to, actor.UserID, trimmed(note)); err != nil {
			return err
		}
		now := s.clock.Now()
		sub.Status, sub.Version, sub.SubmittedAt = to, sub.Version+1, &now
		return mapUpdate(s.repo.UpdateSubmission(ctx, sub))
	})
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, schoolID, id)
}

func mapUpdate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return submissionNotFound()
	}
	return apperror.Internal(err)
}

// MySubmission: detail pengumpulan milik sendiri (berkas dengan URL unduhan dan riwayat).
func (s *Service) MySubmission(ctx context.Context, actor identity.Identity, id uuid.UUID) (*SubmissionDetail, error) {
	if actor.SchoolID == nil {
		return nil, submissionNotFound()
	}
	d, err := s.detail(ctx, *actor.SchoolID, id)
	if err != nil {
		return nil, err
	}
	if d.Teacher.ID != actor.UserID {
		return nil, submissionNotFound()
	}
	return d, nil
}

// ---- verifikasi ----

// Queue: antrean verifikasi semester kerja. Tanpa filter status: diajukan, revisi, dan diterima
// (pengumpulan yang belum pernah diajukan hanya muncul dengan status=pending).
func (s *Service) Queue(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, f SubmissionFilter, semQ, semH string) (*QueueResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	f.SchoolID, f.SemesterID = schoolID, sem.ID
	if len(f.Statuses) == 0 {
		f.Statuses = []string{StatusSubmitted, StatusRevision, StatusApproved}
	}
	rows, err := s.repo.ListSubmissions(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &QueueResponse{Semester: semRef(sem), Items: make([]SubmissionResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toSubmission(&rows[i]))
	}
	return res, nil
}

// ReviewDetail: detail pengumpulan untuk peninjau (sekolah yang sama).
func (s *Service) ReviewDetail(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*SubmissionDetail, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, schoolID, id)
}

// selfReview: perangkat milik sendiri diverifikasi orang lain, apa pun role aktifnya.
func selfReview() error {
	return apperror.Coded(CodeSelfReview, http.StatusForbidden,
		"Perangkat milik sendiri tidak dapat diverifikasi; minta peninjau lain")
}

// Review menjalankan aksi peninjau: approve (catatan opsional), revision dan reopen (catatan wajib).
// Pemilik perangkat tidak boleh meninjau miliknya sendiri, termasuk admin sekolah.
func (s *Service) Review(ctx context.Context, actor identity.Identity, id uuid.UUID, action, note string) (*SubmissionDetail, error) {
	schoolID, err := schoolUser(actor, "Verifikasi perangkat")
	if err != nil {
		return nil, err
	}
	n := trimmed(note)
	if (action == ActionRevision || action == ActionReopen) && n == nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "note", Message: "catatan wajib diisi"}})
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		sub, err := s.repo.LockSubmission(ctx, schoolID, id)
		if errors.Is(err, ErrNotFound) {
			return submissionNotFound()
		}
		if err != nil {
			return apperror.Internal(err)
		}
		if sub.TeacherID == actor.UserID {
			return selfReview()
		}
		to, err := Next(sub.Status, action)
		if err != nil {
			return err
		}
		if err := s.history(ctx, sub, action, to, actor.UserID, n); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(sub.SchoolID),
			Action: "learning_doc_submission." + action, EntityType: "learning_doc_submission", EntityID: audit.ID(sub.ID),
			Changes: map[string]any{"teacher_id": sub.TeacherID, "doc_type_id": sub.DocTypeID, "version": sub.Version,
				"status_before": sub.Status, "status_after": to, "note": n}}); err != nil {
			return apperror.Internal(err)
		}
		now := s.clock.Now()
		sub.Status, sub.ReviewerID, sub.ReviewedAt, sub.ReviewNote = to, &actor.UserID, &now, n
		return mapUpdate(s.repo.UpdateSubmission(ctx, sub))
	})
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, schoolID, id)
}

// FileURL membuat URL unduhan satu berkas: pemilik pengumpulan, atau pemegang hak lihat
// verifikasi/rekap di sekolah yang sama. Selain itu 404.
func (s *Service) FileURL(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id, mediaID uuid.UUID) (*FileURLResponse, error) {
	reviewer, err := s.canReview(ctx, actor)
	if err != nil {
		return nil, err
	}
	var schoolID uuid.UUID
	if reviewer {
		if schoolID, err = actor.SchoolScope(schoolParam); err != nil {
			return nil, err
		}
	} else if actor.SchoolID != nil {
		schoolID = *actor.SchoolID
	} else {
		return nil, submissionNotFound()
	}
	row, err := s.repo.FindSubmission(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) || (err == nil && !reviewer && row.TeacherID != actor.UserID) {
		return nil, submissionNotFound()
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	files, err := s.repo.Files(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, f := range files {
		if f.MediaID == mediaID {
			url, exp, err := s.files.DownloadURL(ctx, schoolID, mediaID)
			if err != nil {
				return nil, err
			}
			return &FileURLResponse{URL: url, ExpiresAt: exp}, nil
		}
	}
	return nil, apperror.NotFound("Berkas tidak ditemukan")
}

func (s *Service) canReview(ctx context.Context, actor identity.Identity) (bool, error) {
	for _, menu := range []string{menuReview, menuRecap} {
		ok, err := s.perms.HasPermission(ctx, actor.RoleID, menu, "view")
		if err != nil {
			return false, apperror.Internal(err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// ---- detail ----

func toSubmission(r *SubmissionRow) SubmissionResponse {
	res := SubmissionResponse{ID: r.ID, SemesterID: r.SemesterID,
		DocType: DocTypeRef{ID: r.DocTypeID, Code: r.DocTypeCode, Name: r.DocTypeName, Scope: r.DocTypeScope},
		Teacher: TeacherRef{ID: r.TeacherID, Name: r.TeacherName, Username: r.TeacherUsername},
		Subject: SubjectRef{ID: r.SubjectID, Code: r.SubjectCode, Name: r.SubjectName},
		Status:  r.Status, Version: r.Version, FileCount: r.FileCount, SubmittedAt: r.SubmittedAt,
		ReviewedAt: r.ReviewedAt, ReviewNote: r.ReviewNote, UpdatedAt: r.UpdatedAt}
	if r.GradeLevel != nil {
		res.GradeLevel = *r.GradeLevel
	}
	if r.ClassID != nil {
		res.Class = &Ref{ID: *r.ClassID}
		if r.ClassName != nil {
			res.Class.Name = *r.ClassName
		}
		if r.ClassGrade != nil {
			res.GradeLevel = *r.ClassGrade
		}
	}
	if r.ReviewerID != nil {
		res.Reviewer = &Ref{ID: *r.ReviewerID}
		if r.ReviewerName != nil {
			res.Reviewer.Name = *r.ReviewerName
		}
	}
	return res
}

func (s *Service) detail(ctx context.Context, schoolID, id uuid.UUID) (*SubmissionDetail, error) {
	row, err := s.repo.FindSubmission(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, submissionNotFound()
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	files, err := s.repo.Files(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	hist, err := s.repo.History(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &SubmissionDetail{SubmissionResponse: toSubmission(row), Files: make([]FileResponse, 0, len(files)),
		History: make([]HistoryResponse, 0, len(hist))}
	for _, f := range files {
		fr := FileResponse{MediaID: f.MediaID, OriginalName: f.OriginalName, MimeType: f.MimeType, SizeBytes: f.SizeBytes,
			UploadedAt: f.CreatedAt}
		url, exp, err := s.files.DownloadURL(ctx, schoolID, f.MediaID)
		if err != nil {
			return nil, err
		}
		fr.URL, fr.URLExpiresAt = url, &exp
		res.Files = append(res.Files, fr)
	}
	for _, h := range hist {
		res.History = append(res.History, HistoryResponse{Action: h.Action, FromStatus: h.FromStatus, ToStatus: h.ToStatus,
			Version: h.Version, Actor: Ref{ID: h.ActorID, Name: h.ActorName}, Note: h.Note, CreatedAt: h.CreatedAt})
	}
	return res, nil
}
