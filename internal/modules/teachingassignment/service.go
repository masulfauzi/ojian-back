package teachingassignment

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi struktur kurikulum, pembagian tugas mengajar, tugas tambahan, rekap beban, dan
// dokumen SK.
type Service struct {
	repo  Repository
	tx    Transactor
	clock clock.Clock
	audit audit.Recorder
}

func NewService(repo Repository, tx Transactor, clk clock.Clock) *Service {
	return &Service{repo: repo, tx: tx, clock: clk, audit: audit.Nop{}}
}

// UseAudit memasang pencatat audit (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

// assignmentSnapshot adalah field tugas mengajar yang dicatat di audit.
func assignmentSnapshot(a *Assignment) map[string]any {
	return map[string]any{"semester_id": a.SemesterID, "teacher_id": a.TeacherID, "class_id": a.ClassID,
		"subject_id": a.SubjectID, "hours_per_week": a.HoursPerWeek, "role": a.Role, "notes": a.Notes}
}

func (s *Service) recordAssignment(ctx context.Context, a *Assignment, action string, changes any) error {
	return s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(a.SchoolID), Action: action,
		EntityType: "teaching_assignment", EntityID: audit.ID(a.ID), Changes: changes})
}

// errRollback membatalkan transaksi luar pada mode pratinjau tanpa dianggap gagal.
var errRollback = errors.New("pratinjau: batalkan perubahan")

func (s *Service) semester(ctx context.Context, schoolID uuid.UUID, q, h string) (*semesterctx.Semester, error) {
	return semesterctx.Resolve(ctx, s.repo, schoolID, q, h)
}

// writer: perubahan penugasan dan tugas tambahan hanya oleh pengguna sekolah (kolom created_by
// harus pengguna sekolah yang sama).
func writer(actor identity.Identity, schoolParam *uuid.UUID) (uuid.UUID, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return uuid.Nil, err
	}
	if actor.SchoolID == nil {
		return uuid.Nil, apperror.Forbidden("Pembagian tugas hanya diubah oleh pengguna sekolah")
	}
	return schoolID, nil
}

func mine(actor identity.Identity) (uuid.UUID, error) {
	if actor.SchoolID == nil {
		return uuid.Nil, apperror.Forbidden("Tugas mengajar hanya untuk guru sekolah")
	}
	return *actor.SchoolID, nil
}

func notFound(what string) error { return apperror.NotFound(what + " tidak ditemukan") }

func unprocessable(code apperror.Code, msg string) error {
	return apperror.Coded(code, http.StatusUnprocessableEntity, msg)
}

func optional(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// ---- pengaturan ----

func (s *Service) settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error) {
	set, err := s.repo.Settings(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if set == nil {
		return DefaultSettings(schoolID), nil
	}
	return set, nil
}

func (s *Service) GetSettings(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*SettingsResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	return &SettingsResponse{MinWeeklyHours: set.MinWeeklyHours, MaxWeeklyHours: set.MaxWeeklyHours,
		PrincipalName: set.PrincipalName, PrincipalNIP: set.PrincipalNIP, SKCity: set.SKCity}, nil
}

// UpdateSettings menyimpan pengaturan (upsert).
func (s *Service) UpdateSettings(ctx context.Context, actor identity.Identity, req SettingsRequest) (*SettingsResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if req.MaxWeeklyHours < req.MinWeeklyHours {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "max_weekly_hours", Message: "tidak boleh kurang dari min_weekly_hours"}})
	}
	set := &Settings{SchoolID: schoolID, MinWeeklyHours: req.MinWeeklyHours, MaxWeeklyHours: req.MaxWeeklyHours,
		PrincipalName: optional(req.PrincipalName), PrincipalNIP: optional(req.PrincipalNIP), SKCity: optional(req.SKCity)}
	if err := s.repo.UpsertSettings(ctx, set); err != nil {
		return nil, apperror.Internal(err)
	}
	return s.GetSettings(ctx, actor, &schoolID)
}

// ---- struktur kurikulum ----

// yearOf: academic_year_id eksplisit (harus milik sekolah) atau tahun pelajaran semester kerja.
func (s *Service) yearOf(ctx context.Context, schoolID uuid.UUID, yearID *uuid.UUID, semQ, semH string) (uuid.UUID, error) {
	if yearID != nil && *yearID != uuid.Nil {
		ok, err := s.repo.YearExists(ctx, schoolID, *yearID)
		if err != nil {
			return uuid.Nil, apperror.Internal(err)
		}
		if !ok {
			return uuid.Nil, notFound("Tahun pelajaran")
		}
		return *yearID, nil
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return uuid.Nil, err
	}
	return sem.AcademicYearID, nil
}

func (s *Service) ListAllocations(ctx context.Context, actor identity.Identity, schoolParam, yearID *uuid.UUID, grade int16, semQ, semH string) (*AllocationListResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	year, err := s.yearOf(ctx, schoolID, yearID, semQ, semH)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListAllocations(ctx, schoolID, year, grade)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &AllocationListResponse{AcademicYearID: year, Items: make([]AllocationResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toAllocation(&rows[i]))
	}
	return res, nil
}

func (s *Service) subjectMap(ctx context.Context, schoolID uuid.UUID) (map[uuid.UUID]SubjectInfo, error) {
	list, err := s.repo.Subjects(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make(map[uuid.UUID]SubjectInfo, len(list))
	for _, x := range list {
		out[x.ID] = x
	}
	return out, nil
}

func subjectUnusable() error {
	return unprocessable(CodeSubjectInactive, "Mata pelajaran tidak ditemukan atau nonaktif")
}

func (s *Service) CreateAllocation(ctx context.Context, actor identity.Identity, req AllocationRequest, semQ, semH string) (*AllocationResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	year, err := s.yearOf(ctx, schoolID, req.AcademicYearID, semQ, semH)
	if err != nil {
		return nil, err
	}
	subjects, err := s.subjectMap(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if sb, ok := subjects[req.SubjectID]; !ok || !sb.IsActive {
		return nil, subjectUnusable()
	}
	a := &Allocation{SchoolID: schoolID, AcademicYearID: year, GradeLevel: req.GradeLevel, SubjectID: req.SubjectID,
		HoursPerWeek: req.HoursPerWeek}
	if err := s.repo.CreateAllocation(ctx, a); err != nil {
		if errors.Is(err, ErrDuplicate) {
			return nil, apperror.Conflict("Alokasi mapel ini pada tingkat tersebut sudah ada; ubah alokasi yang ada")
		}
		return nil, apperror.Internal(err)
	}
	return s.allocation(ctx, schoolID, a.ID)
}

func (s *Service) allocation(ctx context.Context, schoolID, id uuid.UUID) (*AllocationResponse, error) {
	row, err := s.repo.FindAllocation(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound("Alokasi kurikulum")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toAllocation(row)
	return &res, nil
}

// UpdateAllocation mengubah JP alokasi. Menurunkan alokasi di bawah JP yang sudah dibagi tetap
// boleh; laporan validasi menandai mapel-kelas tersebut "over".
func (s *Service) UpdateAllocation(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateAllocationRequest) (*AllocationResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if err := s.repo.UpdateAllocationHours(ctx, schoolID, id, req.HoursPerWeek); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, notFound("Alokasi kurikulum")
		}
		return nil, apperror.Internal(err)
	}
	return s.allocation(ctx, schoolID, id)
}

func (s *Service) DeleteAllocation(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	err = s.repo.DeleteAllocation(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return notFound("Alokasi kurikulum")
	}
	if err != nil {
		return apperror.Internal(err)
	}
	return nil
}

// BulkAllocations menyimpan banyak alokasi sekaligus dalam satu transaksi (upsert per tingkat-mapel).
func (s *Service) BulkAllocations(ctx context.Context, actor identity.Identity, req BulkAllocationRequest, semQ, semH string) (*BulkAllocationResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	year, err := s.yearOf(ctx, schoolID, req.AcademicYearID, semQ, semH)
	if err != nil {
		return nil, err
	}
	subjects, err := s.subjectMap(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	var fields []apperror.FieldError
	seen := map[string]int{}
	rows := make([]Allocation, 0, len(req.Items))
	for i, it := range req.Items {
		field := fmt.Sprintf("items[%d]", i)
		if sb, ok := subjects[it.SubjectID]; !ok || !sb.IsActive {
			fields = append(fields, apperror.FieldError{Field: field + ".subject_id", Message: "mata pelajaran tidak ditemukan atau nonaktif"})
			continue
		}
		key := fmt.Sprintf("%d/%s", it.GradeLevel, it.SubjectID)
		if j, dup := seen[key]; dup {
			fields = append(fields, apperror.FieldError{Field: field, Message: fmt.Sprintf("duplikat dengan items[%d]", j)})
			continue
		}
		seen[key] = i
		rows = append(rows, Allocation{SchoolID: schoolID, AcademicYearID: year, GradeLevel: it.GradeLevel,
			SubjectID: it.SubjectID, HoursPerWeek: it.HoursPerWeek})
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	res := &BulkAllocationResponse{AcademicYearID: year, Saved: len(rows)}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpsertAllocations(ctx, rows); err != nil {
			return err
		}
		res.Removed, err = s.repo.DeleteAllocationsNotIn(ctx, schoolID, year, req.ReplaceGrades, rows)
		return err
	})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return res, nil
}

// ---- pembagian tugas mengajar ----

// batch menyimpan referensi (kelas tahun pelajaran semester, mapel, guru) selama satu operasi
// sehingga validasi banyak butir tidak mengulang query.
type batch struct {
	s        *Service
	schoolID uuid.UUID
	sem      *semesterctx.Semester
	actorID  uuid.UUID
	classes  map[uuid.UUID]ClassInfo
	subjects map[uuid.UUID]SubjectInfo
	teachers map[uuid.UUID]TeacherInfo
}

func (s *Service) newBatch(ctx context.Context, schoolID uuid.UUID, sem *semesterctx.Semester, actorID uuid.UUID) (*batch, error) {
	classes, err := s.repo.Classes(ctx, schoolID, sem.AcademicYearID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	subjects, err := s.subjectMap(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	b := &batch{s: s, schoolID: schoolID, sem: sem, actorID: actorID, classes: map[uuid.UUID]ClassInfo{},
		subjects: subjects, teachers: map[uuid.UUID]TeacherInfo{}}
	for _, c := range classes {
		b.classes[c.ID] = c
	}
	return b, nil
}

func (b *batch) loadTeachers(ctx context.Context, ids []uuid.UUID) error {
	var missing []uuid.UUID
	for _, id := range ids {
		if _, ok := b.teachers[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := b.s.repo.Teachers(ctx, b.schoolID, missing)
	if err != nil {
		return apperror.Internal(err)
	}
	for _, id := range missing {
		b.teachers[id] = found[id] // nol bila tidak ada: IsTeacher false
	}
	return nil
}

func notTeacher() error {
	return unprocessable(CodeNotTeacher, "Pengguna bukan guru aktif di sekolah ini (role teacher)")
}

func classNotInYear() error {
	return unprocessable(CodeClassNotInYear, "Kelas tidak ditemukan atau bukan dari tahun pelajaran semester ini")
}

// check memvalidasi referensi satu butir (tanpa query bila referensi sudah dimuat).
func (b *batch) check(ctx context.Context, in AssignmentRequest) (ClassInfo, SubjectInfo, error) {
	if err := b.loadTeachers(ctx, []uuid.UUID{in.TeacherID}); err != nil {
		return ClassInfo{}, SubjectInfo{}, err
	}
	if !b.teachers[in.TeacherID].IsTeacher {
		return ClassInfo{}, SubjectInfo{}, notTeacher()
	}
	c, ok := b.classes[in.ClassID]
	if !ok {
		return ClassInfo{}, SubjectInfo{}, classNotInYear()
	}
	sb, ok := b.subjects[in.SubjectID]
	if !ok || !sb.IsActive {
		return ClassInfo{}, SubjectInfo{}, subjectUnusable()
	}
	if in.Role != "" && !ValidRole(in.Role) {
		return ClassInfo{}, SubjectInfo{}, apperror.Validation([]apperror.FieldError{{Field: "role", Message: "harus main atau team"}})
	}
	if in.HoursPerWeek < 1 || in.HoursPerWeek > 40 {
		return ClassInfo{}, SubjectInfo{}, apperror.Validation([]apperror.FieldError{{Field: "hours_per_week", Message: "harus 1 sampai 40"}})
	}
	return c, sb, nil
}

// add membuat satu tugas mengajar dalam transaksinya sendiri (savepoint bila di dalam transaksi
// luar): kunci mapel-kelas, cek duplikat, guru utama, dan alokasi kurikulum.
func (b *batch) add(ctx context.Context, in AssignmentRequest) (*Assignment, error) {
	c, sb, err := b.check(ctx, in)
	if err != nil {
		return nil, err
	}
	a := &Assignment{SchoolID: b.schoolID, AcademicYearID: b.sem.AcademicYearID, SemesterID: b.sem.ID,
		TeacherID: in.TeacherID, ClassID: in.ClassID, SubjectID: in.SubjectID, HoursPerWeek: in.HoursPerWeek,
		Role: in.Role, Notes: optional(in.Notes), CreatedBy: b.actorID}
	var domainErr error
	err = b.s.tx.Do(ctx, func(ctx context.Context) error {
		repo := b.s.repo
		if err := repo.LockPair(ctx, b.sem.ID, in.ClassID, in.SubjectID); err != nil {
			return err
		}
		exists, err := repo.AssignmentExists(ctx, b.sem.ID, in.TeacherID, in.ClassID, in.SubjectID)
		if err != nil {
			return err
		}
		if exists {
			domainErr = assignmentExists()
			return domainErr
		}
		hasMain, err := repo.MainExists(ctx, b.sem.ID, in.ClassID, in.SubjectID, nil)
		if err != nil {
			return err
		}
		switch {
		case a.Role == "" && hasMain:
			a.Role = RoleTeam
		case a.Role == "":
			a.Role = RoleMain
		case a.Role == RoleMain && hasMain:
			domainErr = mainExists(c.Name, sb.Name)
			return domainErr
		}
		if domainErr, err = b.s.allocationCheck(ctx, b.sem, c, sb, in.HoursPerWeek, nil); err != nil || domainErr != nil {
			if domainErr != nil {
				return domainErr
			}
			return err
		}
		if err := repo.CreateAssignment(ctx, a); err != nil {
			return err
		}
		return b.s.recordAssignment(ctx, a, "teaching_assignment.create", assignmentSnapshot(a))
	})
	switch {
	case domainErr != nil:
		return nil, domainErr
	case errors.Is(err, ErrDuplicate):
		return nil, assignmentExists()
	case errors.Is(err, ErrInvalid):
		return nil, classNotInYear()
	case err != nil:
		return nil, apperror.Internal(err)
	}
	return a, nil
}

// allocationCheck: domainErr bila total JP mapel-kelas melebihi alokasi; err untuk kegagalan query.
func (s *Service) allocationCheck(ctx context.Context, sem *semesterctx.Semester, c ClassInfo, sb SubjectInfo, hours int16, exclude *uuid.UUID) (error, error) {
	alloc, err := s.repo.AllocationFor(ctx, sem.AcademicYearID, c.GradeLevel, sb.ID)
	if err != nil {
		return nil, err
	}
	if alloc == nil {
		return nil, nil
	}
	others, err := s.repo.AssignedHours(ctx, sem.ID, c.ID, sb.ID, exclude)
	if err != nil {
		return nil, err
	}
	if o := CheckAllocation(alloc, others, hours); o != nil {
		return o.Error(c.Name, sb.Name), nil
	}
	return nil, nil
}

func assignmentExists() error {
	return apperror.Coded(CodeAssignmentExists, http.StatusConflict, "Guru ini sudah ditugaskan pada mapel dan kelas tersebut di semester ini")
}

func mainExists(className, subjectName string) error {
	return apperror.Coded(CodeMainExists, http.StatusConflict,
		"Mapel "+subjectName+" di kelas "+className+" sudah punya guru utama; gunakan peran team untuk team teaching")
}

// lockPairs mengunci semua mapel-kelas berurutan agar operasi massal tidak saling deadlock.
func (s *Service) lockPairs(ctx context.Context, semesterID uuid.UUID, pairs []Pair) error {
	sort.Slice(pairs, func(i, j int) bool {
		if c := bytes.Compare(pairs[i].ClassID[:], pairs[j].ClassID[:]); c != 0 {
			return c < 0
		}
		return bytes.Compare(pairs[i].SubjectID[:], pairs[j].SubjectID[:]) < 0
	})
	var last *Pair
	for i := range pairs {
		if last != nil && *last == pairs[i] {
			continue
		}
		if err := s.repo.LockPair(ctx, semesterID, pairs[i].ClassID, pairs[i].SubjectID); err != nil {
			return err
		}
		last = &pairs[i]
	}
	return nil
}

func (s *Service) ListAssignments(ctx context.Context, actor identity.Identity, f AssignmentFilter, schoolParam *uuid.UUID, semQ, semH string) (*AssignmentListResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	f.SchoolID, f.SemesterID = schoolID, sem.ID
	rows, err := s.repo.ListAssignments(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &AssignmentListResponse{Semester: semRef(sem), Items: make([]AssignmentResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toAssignment(&rows[i]))
	}
	return res, nil
}

func (s *Service) CreateAssignment(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, req AssignmentRequest, semQ, semH string) (*AssignmentResponse, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	b, err := s.newBatch(ctx, schoolID, sem, actor.UserID)
	if err != nil {
		return nil, err
	}
	a, err := b.add(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.assignment(ctx, schoolID, a.ID)
}

// BulkCreate membuat banyak tugas mengajar: semua atau tidak sama sekali. Butir divalidasi berurutan
// sehingga alokasi kurikulum memperhitungkan butir sebelumnya; error per butir di field items[i].
func (s *Service) BulkCreate(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, req BulkAssignmentRequest, semQ, semH string) (*BulkAssignmentResponse, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	b, err := s.newBatch(ctx, schoolID, sem, actor.UserID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(req.Items))
	pairs := make([]Pair, 0, len(req.Items))
	for _, it := range req.Items {
		ids = append(ids, it.TeacherID)
		pairs = append(pairs, Pair{ClassID: it.ClassID, SubjectID: it.SubjectID})
	}
	if err := b.loadTeachers(ctx, ids); err != nil {
		return nil, err
	}
	var fields []apperror.FieldError
	created := make([]uuid.UUID, 0, len(req.Items))
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.lockPairs(ctx, sem.ID, pairs); err != nil {
			return err
		}
		for i, it := range req.Items {
			a, err := b.add(ctx, it)
			if err != nil {
				if ae, ok := apperror.As(err); ok && ae.Code == apperror.CodeInternal {
					return err
				}
				fields = append(fields, apperror.FieldError{Field: fmt.Sprintf("items[%d]", i), Message: errorMessage(err)})
				continue
			}
			created = append(created, a.ID)
		}
		if len(fields) > 0 {
			return errRollback
		}
		return nil
	})
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	if err != nil {
		return nil, internal(err)
	}
	res := &BulkAssignmentResponse{Semester: semRef(sem), Created: len(created), Items: []AssignmentResponse{}}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	want := map[uuid.UUID]bool{}
	for _, id := range created {
		want[id] = true
	}
	for i := range rows {
		if want[rows[i].ID] {
			res.Items = append(res.Items, toAssignment(&rows[i]))
		}
	}
	return res, nil
}

// internal meneruskan apperror apa adanya dan membungkus error lain sebagai 500.
func internal(err error) error {
	if _, ok := apperror.As(err); ok {
		return err
	}
	return apperror.Internal(err)
}

func (s *Service) assignment(ctx context.Context, schoolID, id uuid.UUID) (*AssignmentResponse, error) {
	row, err := s.repo.FindAssignment(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound("Tugas mengajar")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toAssignment(row)
	return &res, nil
}

func (s *Service) GetAssignment(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*AssignmentResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.assignment(ctx, schoolID, id)
}

// UpdateAssignment mengubah guru, JP, peran, atau catatan dengan pemeriksaan yang sama seperti tambah.
func (s *Service) UpdateAssignment(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateAssignmentRequest) (*AssignmentResponse, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.FindAssignment(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, notFound("Tugas mengajar")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	a := row.Assignment
	if req.TeacherID != nil && *req.TeacherID != a.TeacherID {
		found, err := s.repo.Teachers(ctx, schoolID, []uuid.UUID{*req.TeacherID})
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !found[*req.TeacherID].IsTeacher {
			return nil, notTeacher()
		}
		a.TeacherID = *req.TeacherID
	}
	if req.HoursPerWeek != nil {
		a.HoursPerWeek = *req.HoursPerWeek
	}
	if req.Role != nil {
		a.Role = *req.Role
	}
	if req.Notes != nil {
		a.Notes = optional(*req.Notes)
	}
	a.UpdatedBy = &actor.UserID
	sem, err := s.repo.SemesterByID(ctx, schoolID, a.SemesterID)
	if err != nil || sem == nil {
		return nil, apperror.Internal(fmt.Errorf("semester tugas mengajar: %v", err))
	}
	c := ClassInfo{ID: a.ClassID, AcademicYearID: a.AcademicYearID, Name: row.ClassName, GradeLevel: row.GradeLevel}
	sb := SubjectInfo{ID: a.SubjectID, Code: row.SubjectCode, Name: row.SubjectName, IsActive: true}
	var domainErr error
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockPair(ctx, a.SemesterID, a.ClassID, a.SubjectID); err != nil {
			return err
		}
		if a.TeacherID != row.TeacherID {
			exists, err := s.repo.AssignmentExists(ctx, a.SemesterID, a.TeacherID, a.ClassID, a.SubjectID)
			if err != nil {
				return err
			}
			if exists {
				domainErr = assignmentExists()
				return domainErr
			}
		}
		if a.Role == RoleMain {
			has, err := s.repo.MainExists(ctx, a.SemesterID, a.ClassID, a.SubjectID, &a.ID)
			if err != nil {
				return err
			}
			if has {
				domainErr = mainExists(c.Name, sb.Name)
				return domainErr
			}
		}
		if a.HoursPerWeek > row.HoursPerWeek {
			if domainErr, err = s.allocationCheck(ctx, sem, c, sb, a.HoursPerWeek, &a.ID); err != nil || domainErr != nil {
				if domainErr != nil {
					return domainErr
				}
				return err
			}
		}
		if err := s.repo.UpdateAssignment(ctx, &a); err != nil {
			return err
		}
		return s.recordAssignment(ctx, &a, "teaching_assignment.update",
			audit.Diff(assignmentSnapshot(&row.Assignment), assignmentSnapshot(&a)))
	})
	switch {
	case domainErr != nil:
		return nil, domainErr
	case errors.Is(err, ErrDuplicate):
		return nil, assignmentExists()
	case errors.Is(err, ErrNotFound):
		return nil, notFound("Tugas mengajar")
	case err != nil:
		return nil, apperror.Internal(err)
	}
	return s.assignment(ctx, schoolID, id)
}

func (s *Service) DeleteAssignment(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		row, err := s.repo.FindAssignment(ctx, schoolID, id)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteAssignment(ctx, schoolID, id); err != nil {
			return err
		}
		return s.recordAssignment(ctx, &row.Assignment, "teaching_assignment.delete", assignmentSnapshot(&row.Assignment))
	})
	if errors.Is(err, ErrNotFound) {
		return notFound("Tugas mengajar")
	}
	if err != nil {
		return apperror.Internal(err)
	}
	return nil
}

// AssignmentsFor adalah titik integrasi untuk modul lain (jurnal, jadwal mengajar; lewat adapter di
// internal/app): tugas mengajar seorang guru pada satu semester.
func (s *Service) AssignmentsFor(ctx context.Context, teacherID, semesterID uuid.UUID) ([]AssignmentRef, error) {
	rows, err := s.repo.AssignmentsOf(ctx, teacherID, semesterID)
	if err != nil {
		return nil, err
	}
	return toRefs(rows), nil
}

// SemesterAssignments adalah titik integrasi untuk modul lain (perangkat pembelajaran): tugas
// mengajar sekolah pada satu semester, opsional untuk satu guru.
func (s *Service) SemesterAssignments(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]AssignmentRef, error) {
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: semesterID, TeacherID: teacherID})
	if err != nil {
		return nil, err
	}
	return toRefs(rows), nil
}

func toRefs(rows []AssignmentRow) []AssignmentRef {
	out := make([]AssignmentRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, AssignmentRef{ID: r.ID, TeacherID: r.TeacherID, TeacherName: r.TeacherName,
			TeacherUsername: r.TeacherUsername, ClassID: r.ClassID, ClassName: r.ClassName, GradeLevel: r.GradeLevel,
			SubjectID: r.SubjectID, SubjectCode: r.SubjectCode, SubjectName: r.SubjectName, HoursPerWeek: r.HoursPerWeek,
			Role: r.Role})
	}
	return out
}

// ---- laporan validasi ----

// Validation: mapel-kelas dari struktur kurikulum yang belum ada gurunya, kurang, atau lebih JP,
// serta mapel-kelas yang diajar tanpa alokasi. all = sertakan yang sudah lengkap.
func (s *Service) Validation(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, all bool, semQ, semH string) (*ValidationResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	states, subjects, err := s.pairStates(ctx, schoolID, sem)
	if err != nil {
		return nil, err
	}
	res := &ValidationResponse{Semester: semRef(sem), Items: []ValidationItem{}}
	for _, st := range states {
		res.Summary.Pairs++
		switch st.Status {
		case PairComplete:
			res.Summary.Complete++
		case PairUnassigned:
			res.Summary.Unassigned++
		case PairUnder:
			res.Summary.Under++
		case PairOver:
			res.Summary.Over++
		case PairNoAllocation:
			res.Summary.NoAllocation++
		}
		if st.Status == PairComplete && !all {
			continue
		}
		sb := subjects[st.SubjectID]
		item := ValidationItem{Class: ClassRef{ID: st.Class.ID, Name: st.Class.Name, GradeLevel: st.Class.GradeLevel},
			Subject: SubjectRef{ID: sb.ID, Code: sb.Code, Name: sb.Name}, Allocated: st.Allocated, Assigned: st.Assigned,
			Teachers: st.Teachers, Status: st.Status}
		if st.Allocated != nil {
			item.Difference = st.Assigned - int(*st.Allocated)
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// pairStates menghitung status semua mapel-kelas, terurut tingkat, kelas, mapel.
func (s *Service) pairStates(ctx context.Context, schoolID uuid.UUID, sem *semesterctx.Semester) ([]PairState, map[uuid.UUID]SubjectInfo, error) {
	classes, err := s.repo.Classes(ctx, schoolID, sem.AcademicYearID)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	allocRows, err := s.repo.ListAllocations(ctx, schoolID, sem.AcademicYearID, 0)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	allocs := make([]Allocation, len(allocRows))
	for i := range allocRows {
		allocs[i] = allocRows[i].Allocation
	}
	hours, teachers, err := s.repo.PairTotals(ctx, sem.ID)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	subjects, err := s.subjectMap(ctx, schoolID)
	if err != nil {
		return nil, nil, err
	}
	states := EvaluatePairs(classes, allocs, hours, teachers)
	sort.SliceStable(states, func(i, j int) bool {
		a, b := states[i], states[j]
		if a.Class.GradeLevel != b.Class.GradeLevel {
			return a.Class.GradeLevel < b.Class.GradeLevel
		}
		if a.Class.Name != b.Class.Name {
			return a.Class.Name < b.Class.Name
		}
		return subjects[a.SubjectID].Name < subjects[b.SubjectID].Name
	})
	return states, subjects, nil
}

// ---- tugas tambahan ----

func (s *Service) ListDutyTypes(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) ([]DutyTypeResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListDutyTypes(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]DutyTypeResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toDutyType(&rows[i]))
	}
	return out, nil
}

func dutyTypeErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return notFound("Jenis tugas tambahan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Nama jenis tugas tambahan sudah dipakai")
	}
	return apperror.Internal(err)
}

func (s *Service) CreateDutyType(ctx context.Context, actor identity.Identity, req DutyTypeRequest) (*DutyTypeResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	t := &DutyType{SchoolID: schoolID, Name: strings.TrimSpace(req.Name), DefaultEquivalentHours: RoundHours(req.DefaultEquivalentHours),
		IsActive: req.IsActive == nil || *req.IsActive}
	if err := s.repo.CreateDutyType(ctx, t); err != nil {
		return nil, dutyTypeErr(err)
	}
	res := toDutyType(t)
	return &res, nil
}

func (s *Service) UpdateDutyType(ctx context.Context, actor identity.Identity, id uuid.UUID, req DutyTypeRequest) (*DutyTypeResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	t, err := s.repo.FindDutyType(ctx, schoolID, id)
	if err != nil {
		return nil, dutyTypeErr(err)
	}
	t.Name, t.DefaultEquivalentHours = strings.TrimSpace(req.Name), RoundHours(req.DefaultEquivalentHours)
	if req.IsActive != nil {
		t.IsActive = *req.IsActive
	}
	if err := s.repo.UpdateDutyType(ctx, t); err != nil {
		return nil, dutyTypeErr(err)
	}
	res := toDutyType(t)
	return &res, nil
}

// DeleteDutyType menghapus preset yang belum dipakai; yang sudah dipakai cukup dinonaktifkan.
func (s *Service) DeleteDutyType(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	err = s.repo.DeleteDutyType(ctx, schoolID, id)
	if errors.Is(err, ErrInvalid) {
		return apperror.Coded(CodeInUse, http.StatusConflict, "Jenis tugas tambahan sudah dipakai; nonaktifkan saja")
	}
	if err != nil {
		return dutyTypeErr(err)
	}
	return nil
}

func (s *Service) ListDuties(ctx context.Context, actor identity.Identity, schoolParam, teacherID *uuid.UUID, semQ, semH string) (*DutyListResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListDuties(ctx, schoolID, sem.ID, teacherID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &DutyListResponse{Semester: semRef(sem), Items: make([]DutyResponse, 0, len(rows))}
	for i := range rows {
		res.Items = append(res.Items, toDuty(&rows[i]))
	}
	return res, nil
}

func dutyErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return notFound("Tugas tambahan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Coded(CodeDutyExists, http.StatusConflict, "Guru ini sudah memegang tugas tambahan dengan nama yang sama di semester ini")
	case errors.Is(err, ErrInvalid):
		return unprocessable(CodeNotTeacher, "Guru atau jenis tugas tidak valid untuk sekolah ini")
	}
	return apperror.Internal(err)
}

// CreateDuty menambah tugas tambahan; nama dan ekuivalensi bawaan dari preset bila duty_type_id diisi.
func (s *Service) CreateDuty(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, req DutyRequest, semQ, semH string) (*DutyResponse, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	found, err := s.repo.Teachers(ctx, schoolID, []uuid.UUID{req.TeacherID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !found[req.TeacherID].IsTeacher {
		return nil, notTeacher()
	}
	d := &Duty{SchoolID: schoolID, SemesterID: sem.ID, TeacherID: req.TeacherID, Name: strings.TrimSpace(req.Name),
		Notes: optional(req.Notes), CreatedBy: actor.UserID}
	if req.DutyTypeID != nil {
		t, err := s.repo.FindDutyType(ctx, schoolID, *req.DutyTypeID)
		if errors.Is(err, ErrNotFound) || (err == nil && !t.IsActive) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "duty_type_id", Message: "jenis tugas tidak ditemukan atau nonaktif"}})
		}
		if err != nil {
			return nil, apperror.Internal(err)
		}
		d.DutyTypeID = &t.ID
		if d.Name == "" {
			d.Name = t.Name
		}
		d.EquivalentHours = t.DefaultEquivalentHours
	}
	if req.EquivalentHours != nil {
		d.EquivalentHours = RoundHours(*req.EquivalentHours)
	}
	var fields []apperror.FieldError
	if len(d.Name) < 2 {
		fields = append(fields, apperror.FieldError{Field: "name", Message: "wajib diisi (atau pilih duty_type_id)"})
	}
	if req.DutyTypeID == nil && req.EquivalentHours == nil {
		fields = append(fields, apperror.FieldError{Field: "equivalent_hours", Message: "wajib diisi (atau pilih duty_type_id)"})
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	if err := s.repo.CreateDuty(ctx, d); err != nil {
		return nil, dutyErr(err)
	}
	return s.duty(ctx, schoolID, d.ID)
}

func (s *Service) duty(ctx context.Context, schoolID, id uuid.UUID) (*DutyResponse, error) {
	row, err := s.repo.FindDuty(ctx, schoolID, id)
	if err != nil {
		return nil, dutyErr(err)
	}
	res := toDuty(row)
	return &res, nil
}

func (s *Service) UpdateDuty(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateDutyRequest) (*DutyResponse, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.FindDuty(ctx, schoolID, id)
	if err != nil {
		return nil, dutyErr(err)
	}
	d := row.Duty
	if req.Name != nil {
		d.Name = strings.TrimSpace(*req.Name)
	}
	if req.EquivalentHours != nil {
		d.EquivalentHours = RoundHours(*req.EquivalentHours)
	}
	if req.Notes != nil {
		d.Notes = optional(*req.Notes)
	}
	d.UpdatedBy = &actor.UserID
	if err := s.repo.UpdateDuty(ctx, &d); err != nil {
		return nil, dutyErr(err)
	}
	return s.duty(ctx, schoolID, id)
}

func (s *Service) DeleteDuty(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteDuty(ctx, schoolID, id); err != nil {
		return dutyErr(err)
	}
	return nil
}

// ---- helper ----

// errorMessage meringkas error butir (bulk, impor, salin) menjadi satu kalimat.
func errorMessage(err error) string {
	appErr, ok := apperror.As(err)
	if !ok || appErr.Code == apperror.CodeInternal {
		return apperror.InternalMessage
	}
	if len(appErr.Fields) == 0 {
		return appErr.Message
	}
	parts := make([]string, 0, len(appErr.Fields))
	for _, f := range appErr.Fields {
		parts = append(parts, f.Field+": "+f.Message)
	}
	return strings.Join(parts, "; ")
}

func semRef(s *semesterctx.Semester) SemesterRef {
	return SemesterRef{ID: s.ID, Term: s.Term, AcademicYear: s.AcademicYear}
}

func toAllocation(r *AllocationRow) AllocationResponse {
	return AllocationResponse{ID: r.ID, AcademicYearID: r.AcademicYearID, GradeLevel: r.GradeLevel,
		Subject: SubjectRef{ID: r.SubjectID, Code: r.SubjectCode, Name: r.SubjectName}, HoursPerWeek: r.HoursPerWeek,
		UpdatedAt: r.UpdatedAt}
}

func toAssignment(r *AssignmentRow) AssignmentResponse {
	return AssignmentResponse{ID: r.ID, SemesterID: r.SemesterID,
		Teacher:      TeacherRef{ID: r.TeacherID, Name: r.TeacherName, Username: r.TeacherUsername},
		Class:        ClassRef{ID: r.ClassID, Name: r.ClassName, GradeLevel: r.GradeLevel},
		Subject:      SubjectRef{ID: r.SubjectID, Code: r.SubjectCode, Name: r.SubjectName},
		HoursPerWeek: r.HoursPerWeek, Role: r.Role, Notes: r.Notes, UpdatedAt: r.UpdatedAt}
}

func toDutyType(t *DutyType) DutyTypeResponse {
	return DutyTypeResponse{ID: t.ID, Name: t.Name, DefaultEquivalentHours: t.DefaultEquivalentHours, IsActive: t.IsActive}
}

func toDuty(r *DutyRow) DutyResponse {
	return DutyResponse{ID: r.ID, SemesterID: r.SemesterID,
		Teacher:    TeacherRef{ID: r.TeacherID, Name: r.TeacherName, Username: r.TeacherUsername},
		DutyTypeID: r.DutyTypeID, Name: r.Name, EquivalentHours: r.EquivalentHours, Notes: r.Notes, UpdatedAt: r.UpdatedAt}
}
