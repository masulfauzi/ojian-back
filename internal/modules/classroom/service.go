package classroom

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

const (
	studentActive    = "active"
	studentGraduated = "graduated"
)

// SemesterInfo adalah ringkasan semester yang dibutuhkan modul classroom.
type SemesterInfo struct {
	ID             uuid.UUID
	AcademicYearID uuid.UUID
	IsActive       bool
}

// Calendar adalah kebutuhan modul classroom terhadap tahun pelajaran dan semester (modul academic).
type Calendar interface {
	// Semester mengembalikan semester milik sekolah, atau apperror NotFound.
	Semester(ctx context.Context, schoolID, id uuid.UUID) (*SemesterInfo, error)
	// ActiveSemester mengembalikan semester aktif, atau nil bila belum ada.
	ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*SemesterInfo, error)
	YearExists(ctx context.Context, schoolID, id uuid.UUID) (bool, error)
	Activate(ctx context.Context, schoolID, semesterID uuid.UUID) error
}

// SchoolInfo memberi jenjang sekolah untuk validasi tingkat kelas (modul school).
type SchoolInfo interface {
	EducationLevel(ctx context.Context, schoolID uuid.UUID) (string, error)
}

// TeacherChecker memastikan user adalah guru aktif di sekolah tersebut (modul user/role).
type TeacherChecker interface {
	IsTeacher(ctx context.Context, schoolID, userID uuid.UUID) (bool, error)
}

// StudentDirectory adalah kebutuhan modul classroom terhadap data siswa (modul student).
type StudentDirectory interface {
	// Statuses mengembalikan status siswa (yang belum dihapus) milik sekolah.
	Statuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// SetStatuses mengubah status siswa dan menyesuaikan akunnya.
	SetStatuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, status string) error
}

// Transactor menjalankan beberapa operasi lintas modul dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi logika bisnis kelas, keanggotaan kelas, dan kenaikan kelas.
type Service struct {
	repo     Repository
	calendar Calendar
	schools  SchoolInfo
	teachers TeacherChecker
	students StudentDirectory
	tx       Transactor
}

func NewService(repo Repository, calendar Calendar, schools SchoolInfo, teachers TeacherChecker,
	students StudentDirectory, tx Transactor) *Service {
	return &Service{repo: repo, calendar: calendar, schools: schools, teachers: teachers, students: students, tx: tx}
}

// ---- kelas ----

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]ClassResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	semesterID, err := s.semesterOrActive(ctx, schoolID, q.SemesterID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	rows, total, err := s.repo.List(ctx, ListFilter{
		SchoolID: schoolID, AcademicYearID: q.AcademicYearID, GradeLevel: q.GradeLevel,
		Search: strings.TrimSpace(q.Search), SemesterID: semesterID, Offset: p.Offset(), Limit: p.Limit,
	})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items := make([]ClassResponse, 0, len(rows))
	for i := range rows {
		items = append(items, toResponse(&rows[i]))
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ClassResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.row(ctx, schoolID, id)
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateClassRequest) (*ClassResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	exists, err := s.calendar.YearExists(ctx, schoolID, req.AcademicYearID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !exists {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "academic_year_id", Message: "tahun pelajaran tidak ditemukan"}})
	}
	c := &Class{SchoolID: schoolID, AcademicYearID: req.AcademicYearID}
	if err := s.apply(ctx, c, req.Name, req.GradeLevel, req.HomeroomUserID); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, mapRepoError(err)
	}
	return s.row(ctx, schoolID, c.ID)
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateClassRequest) (*ClassResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	c, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.apply(ctx, c, req.Name, req.GradeLevel, req.HomeroomUserID); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, c); err != nil {
		return nil, mapRepoError(err)
	}
	return s.row(ctx, schoolID, id)
}

// Delete menghapus kelas; ditolak bila sudah dipakai keanggotaan siswa.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, schoolID, id); err != nil {
		if errors.Is(err, ErrInUse) {
			return apperror.Conflict("Kelas sudah memiliki riwayat anggota sehingga tidak dapat dihapus")
		}
		return mapRepoError(err)
	}
	return nil
}

// Copy menyalin kelas (nama dan tingkat, tanpa wali kelas) dari satu tahun ke tahun lain.
// Aman diulang: kelas dengan nama yang sudah ada dilewati.
func (s *Service) Copy(ctx context.Context, actor identity.Identity, req CopyClassesRequest) (*CountResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if req.FromAcademicYearID == req.ToAcademicYearID {
		return nil, apperror.BadRequest("Tahun pelajaran asal dan tujuan harus berbeda")
	}
	for field, id := range map[string]uuid.UUID{"from_academic_year_id": req.FromAcademicYearID, "to_academic_year_id": req.ToAcademicYearID} {
		exists, err := s.calendar.YearExists(ctx, schoolID, id)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !exists {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field, Message: "tahun pelajaran tidak ditemukan"}})
		}
	}
	n, err := s.repo.CopyClasses(ctx, schoolID, req.FromAcademicYearID, req.ToAcademicYearID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return &CountResponse{Copied: n}, nil
}

// ---- keanggotaan ----

func (s *Service) Members(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, classID uuid.UUID, semesterParam *uuid.UUID) ([]MemberResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.Find(ctx, schoolID, classID); err != nil {
		return nil, mapRepoError(err)
	}
	semesterID, err := s.semesterOrActive(ctx, schoolID, semesterParam)
	if err != nil {
		return nil, err
	}
	if semesterID == nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "wajib diisi karena belum ada semester aktif"}})
	}
	rows, err := s.repo.Members(ctx, schoolID, classID, *semesterID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	items := make([]MemberResponse, 0, len(rows))
	for i := range rows {
		items = append(items, toMember(&rows[i]))
	}
	return items, nil
}

// SetMembers menempatkan siswa ke kelas pada satu semester. Siswa yang sudah punya kelas di
// semester itu dipindahkan (class_id diubah, bukan baris baru).
func (s *Service) SetMembers(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, classID uuid.UUID, req SetMembersRequest) ([]MemberResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if err := s.Place(ctx, schoolID, classID, req.SemesterID, req.StudentIDs); err != nil {
		return nil, err
	}
	return s.Members(ctx, actor, &schoolID, classID, &req.SemesterID)
}

func (s *Service) RemoveMember(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, classID, studentID uuid.UUID, semesterParam *uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	semesterID, err := s.semesterOrActive(ctx, schoolID, semesterParam)
	if err != nil {
		return err
	}
	if semesterID == nil {
		return apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "wajib diisi karena belum ada semester aktif"}})
	}
	if err := s.repo.RemoveMembership(ctx, schoolID, classID, studentID, *semesterID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return apperror.NotFound("Siswa bukan anggota kelas ini pada semester tersebut")
		}
		return apperror.Internal(err)
	}
	return nil
}

// CopyMemberships menyalin keanggotaan siswa aktif dari semester asal ke semester tujuan pada
// tahun pelajaran yang sama (Ganjil → Genap). Siswa yang sudah punya kelas di tujuan dilewati.
func (s *Service) CopyMemberships(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, toSemesterID uuid.UUID, req CopyMembershipsRequest) (*CountResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	from, err := s.calendar.Semester(ctx, schoolID, req.FromSemesterID)
	if err != nil {
		return nil, err
	}
	to, err := s.calendar.Semester(ctx, schoolID, toSemesterID)
	if err != nil {
		return nil, err
	}
	if from.ID == to.ID {
		return nil, apperror.BadRequest("Semester asal dan tujuan harus berbeda")
	}
	if from.AcademicYearID != to.AcademicYearID {
		return nil, apperror.BadRequest("Salin keanggotaan hanya untuk semester dalam tahun pelajaran yang sama; gunakan kenaikan kelas untuk tahun baru")
	}
	n, err := s.repo.CopyMemberships(ctx, schoolID, from.ID, to.ID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return &CountResponse{Copied: n}, nil
}

// Promote memproses naik kelas dan kelulusan dalam satu transaksi.
func (s *Service) Promote(ctx context.Context, actor identity.Identity, req PromotionRequest) (*PromotionResult, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	from, err := s.calendar.Semester(ctx, schoolID, req.FromSemesterID)
	if err != nil {
		return nil, err
	}
	to, err := s.calendar.Semester(ctx, schoolID, req.ToSemesterID)
	if err != nil {
		return nil, err
	}
	if from.ID == to.ID {
		return nil, apperror.BadRequest("Semester asal dan tujuan harus berbeda")
	}

	// Validasi kelas: asal pada tahun semester asal, tujuan pada tahun semester tujuan.
	var ids []uuid.UUID
	for _, m := range req.Mappings {
		ids = append(ids, m.FromClassID)
		if m.ToClassID != nil {
			ids = append(ids, *m.ToClassID)
		}
	}
	for _, o := range req.Overrides {
		ids = append(ids, o.ToClassID)
	}
	classes, err := s.repo.FindMany(ctx, schoolID, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	yearOf := map[uuid.UUID]uuid.UUID{}
	for _, c := range classes {
		yearOf[c.ID] = c.AcademicYearID
	}
	checkClass := func(field string, id, year uuid.UUID) error {
		y, ok := yearOf[id]
		if !ok {
			return apperror.Validation([]apperror.FieldError{{Field: field, Message: "kelas " + id.String() + " tidak ditemukan"}})
		}
		if y != year {
			return apperror.Validation([]apperror.FieldError{{Field: field, Message: "kelas " + id.String() + " tidak berada pada tahun pelajaran semester yang dipilih"}})
		}
		return nil
	}
	destination := map[uuid.UUID]*uuid.UUID{} // kelas asal → kelas tujuan (nil = lulus)
	fromClasses := make([]uuid.UUID, 0, len(req.Mappings))
	for i, m := range req.Mappings {
		field := "mappings[" + strconv.Itoa(i) + "]"
		if err := checkClass(field+".from_class_id", m.FromClassID, from.AcademicYearID); err != nil {
			return nil, err
		}
		if m.ToClassID != nil {
			if err := checkClass(field+".to_class_id", *m.ToClassID, to.AcademicYearID); err != nil {
				return nil, err
			}
		}
		destination[m.FromClassID] = m.ToClassID
		fromClasses = append(fromClasses, m.FromClassID)
	}
	override := map[uuid.UUID]uuid.UUID{}
	for i, o := range req.Overrides {
		if err := checkClass("overrides["+strconv.Itoa(i)+"].to_class_id", o.ToClassID, to.AcademicYearID); err != nil {
			return nil, err
		}
		override[o.StudentID] = o.ToClassID
	}

	members, err := s.repo.MembershipsOf(ctx, schoolID, from.ID, fromClasses)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	selected := map[uuid.UUID]bool{}
	for _, id := range req.StudentIDs {
		selected[id] = true
	}
	memberIDs := make([]uuid.UUID, 0, len(members))
	for _, m := range members {
		memberIDs = append(memberIDs, m.StudentID)
	}
	statuses, err := s.students.Statuses(ctx, schoolID, memberIDs)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	result := &PromotionResult{}
	var rows []ClassStudent
	var graduates []uuid.UUID
	for _, m := range members {
		if statuses[m.StudentID] != studentActive {
			result.Skipped++
			continue
		}
		dst, overridden := override[m.StudentID]
		switch {
		case overridden:
			// Siswa diarahkan ke kelas tujuan lain (mis. tidak naik kelas).
		case len(selected) > 0 && !selected[m.StudentID]:
			result.Skipped++
			continue
		case destination[m.ClassID] == nil:
			graduates = append(graduates, m.StudentID)
			continue
		default:
			dst = *destination[m.ClassID]
		}
		rows = append(rows, ClassStudent{
			StudentID: m.StudentID, SemesterID: to.ID, ClassID: dst, SchoolID: schoolID, AcademicYearID: to.AcademicYearID,
		})
	}

	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpsertMemberships(ctx, rows); err != nil {
			return mapRepoError(err)
		}
		if len(graduates) > 0 {
			if err := s.students.SetStatuses(ctx, schoolID, graduates, studentGraduated); err != nil {
				return err
			}
		}
		if req.Activate {
			return s.calendar.Activate(ctx, schoolID, to.ID)
		}
		return nil
	})
	if err != nil {
		return nil, asAppError(err)
	}
	result.Promoted, result.Graduated = len(rows), len(graduates)
	return result, nil
}

// ---- dipakai modul student lewat adapter ----

// Place menempatkan/memindahkan siswa ke kelas pada semester (aturan 6): siswa harus aktif dan
// milik sekolah, kelas dan semester harus pada tahun pelajaran yang sama.
func (s *Service) Place(ctx context.Context, schoolID, classID, semesterID uuid.UUID, studentIDs []uuid.UUID) error {
	c, err := s.repo.Find(ctx, schoolID, classID)
	if err != nil {
		return mapRepoError(err)
	}
	sem, err := s.calendar.Semester(ctx, schoolID, semesterID)
	if err != nil {
		return err
	}
	if sem.AcademicYearID != c.AcademicYearID {
		return apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "semester tidak berada pada tahun pelajaran kelas ini"}})
	}
	statuses, err := s.students.Statuses(ctx, schoolID, studentIDs)
	if err != nil {
		return apperror.Internal(err)
	}
	rows := make([]ClassStudent, 0, len(studentIDs))
	seen := map[uuid.UUID]bool{}
	for _, id := range studentIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		status, ok := statuses[id]
		if !ok {
			return apperror.NotFound("Siswa " + id.String() + " tidak ditemukan")
		}
		if status != studentActive {
			return apperror.Validation([]apperror.FieldError{{Field: "student_ids", Message: "siswa " + id.String() + " tidak berstatus aktif"}})
		}
		rows = append(rows, ClassStudent{StudentID: id, SemesterID: sem.ID, ClassID: c.ID, SchoolID: schoolID, AcademicYearID: c.AcademicYearID})
	}
	if err := s.repo.UpsertMemberships(ctx, rows); err != nil {
		return mapRepoError(err)
	}
	return nil
}

// PlaceInActiveSemester menempatkan satu siswa ke kelas pada semester aktif.
func (s *Service) PlaceInActiveSemester(ctx context.Context, schoolID, studentID, classID uuid.UUID) error {
	active, err := s.calendar.ActiveSemester(ctx, schoolID)
	if err != nil {
		return asAppError(err)
	}
	if active == nil {
		return apperror.BadRequest("Belum ada semester aktif sehingga siswa belum dapat dimasukkan ke kelas")
	}
	return s.Place(ctx, schoolID, classID, active.ID, []uuid.UUID{studentID})
}

// ClassIDByName mencari kelas berdasarkan nama pada tahun pelajaran semester aktif.
func (s *Service) ClassIDByName(ctx context.Context, schoolID uuid.UUID, name string) (uuid.UUID, error) {
	active, err := s.calendar.ActiveSemester(ctx, schoolID)
	if err != nil {
		return uuid.Nil, asAppError(err)
	}
	if active == nil {
		return uuid.Nil, apperror.BadRequest("Belum ada semester aktif sehingga kolom kelas tidak dapat dipakai")
	}
	c, err := s.repo.FindByName(ctx, schoolID, active.AcademicYearID, name)
	if errors.Is(err, ErrNotFound) {
		return uuid.Nil, apperror.NotFound("Kelas " + name + " tidak ditemukan pada tahun pelajaran semester aktif")
	}
	if err != nil {
		return uuid.Nil, apperror.Internal(err)
	}
	return c.ID, nil
}

// ---- helper ----

// apply memvalidasi nama (unik per tahun), tingkat sesuai jenjang, dan wali kelas (guru di
// sekolah yang sama), lalu mengisi entity.
func (s *Service) apply(ctx context.Context, c *Class, name string, grade int16, homeroom *uuid.UUID) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperror.Validation([]apperror.FieldError{{Field: "name", Message: "wajib diisi"}})
	}
	level, err := s.schools.EducationLevel(ctx, c.SchoolID)
	if err != nil {
		return apperror.Internal(err)
	}
	if min, max := GradeRange(level); grade < min || grade > max {
		return apperror.Validation([]apperror.FieldError{{
			Field:   "grade_level",
			Message: "untuk jenjang " + level + " harus " + strconv.Itoa(int(min)) + " sampai " + strconv.Itoa(int(max)),
		}})
	}
	if !strings.EqualFold(name, c.Name) {
		exists, err := s.repo.NameExists(ctx, c.SchoolID, c.AcademicYearID, name, c.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Kelas " + name + " sudah ada pada tahun pelajaran ini")
		}
	}
	if homeroom != nil {
		ok, err := s.teachers.IsTeacher(ctx, c.SchoolID, *homeroom)
		if err != nil {
			return apperror.Internal(err)
		}
		if !ok {
			return apperror.Validation([]apperror.FieldError{{Field: "homeroom_user_id", Message: "wali kelas harus guru aktif di sekolah ini"}})
		}
	}
	c.Name, c.GradeLevel, c.HomeroomUserID = name, grade, homeroom
	return nil
}

func (s *Service) row(ctx context.Context, schoolID, id uuid.UUID) (*ClassResponse, error) {
	semesterID, err := s.semesterOrActive(ctx, schoolID, nil)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.FindRow(ctx, schoolID, id, semesterID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(row)
	return &res, nil
}

// semesterOrActive memvalidasi semester yang diminta, atau memakai semester aktif (bisa nil).
func (s *Service) semesterOrActive(ctx context.Context, schoolID uuid.UUID, requested *uuid.UUID) (*uuid.UUID, error) {
	if requested != nil {
		sem, err := s.calendar.Semester(ctx, schoolID, *requested)
		if err != nil {
			return nil, err
		}
		return &sem.ID, nil
	}
	active, err := s.calendar.ActiveSemester(ctx, schoolID)
	if err != nil {
		return nil, asAppError(err)
	}
	if active == nil {
		return nil, nil
	}
	return &active.ID, nil
}

func asAppError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := apperror.As(err); ok {
		return err
	}
	return apperror.Internal(err)
}

func mapRepoError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Kelas tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Nama kelas sudah digunakan pada tahun pelajaran ini")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Data kelas tidak konsisten atau masih dipakai")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data kelas tidak memenuhi aturan")
	default:
		return apperror.Internal(err)
	}
}
