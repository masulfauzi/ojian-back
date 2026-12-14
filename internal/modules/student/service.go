package student

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var nisPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,20}$`)

// Transactor menjalankan beberapa operasi lintas modul dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// AccountInput adalah data akun login siswa (username = NISN).
type AccountInput struct {
	Name     string
	NISN     string
	Email    string
	Password string
}

// AccountManager adalah kebutuhan modul student terhadap akun login (modul user).
type AccountManager interface {
	CreateStudentAccount(ctx context.Context, schoolID uuid.UUID, in AccountInput) (uuid.UUID, error)
	UpdateStudentAccount(ctx context.Context, userID uuid.UUID, in AccountInput) error
	SetAccountActive(ctx context.Context, userID uuid.UUID, active bool) error
	DeleteAccount(ctx context.Context, userID uuid.UUID) error
}

// ClassPlacer adalah kebutuhan modul student terhadap semester dan kelas (modul academic/classroom).
type ClassPlacer interface {
	// ActiveSemesterID mengembalikan semester aktif sekolah, atau nil bila belum ada.
	ActiveSemesterID(ctx context.Context, schoolID uuid.UUID) (*uuid.UUID, error)
	// PlaceInActiveSemester menempatkan siswa ke kelas pada semester aktif.
	PlaceInActiveSemester(ctx context.Context, schoolID, studentID, classID uuid.UUID) error
	// ClassIDByName mencari kelas pada tahun pelajaran semester aktif berdasarkan nama.
	ClassIDByName(ctx context.Context, schoolID uuid.UUID, name string) (uuid.UUID, error)
}

// Service berisi logika bisnis kesiswaan. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo     Repository
	accounts AccountManager
	classes  ClassPlacer
	tx       Transactor
	// validate memvalidasi struct (tag `validate`) untuk baris impor.
	validate func(any) error
}

func NewService(repo Repository, accounts AccountManager, classes ClassPlacer, tx Transactor, validate func(any) error) *Service {
	return &Service{repo: repo, accounts: accounts, classes: classes, tx: tx, validate: validate}
}

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]StudentResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	if q.Status != "" && !IsValidStatus(q.Status) {
		return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "status", Message: "harus salah satu dari: active, graduated, transferred, dropped_out"}})
	}
	semesterID := q.SemesterID
	if semesterID == nil {
		// Tanpa semester_id, kelas yang ditampilkan dan filter kelas memakai semester aktif.
		if semesterID, err = s.classes.ActiveSemesterID(ctx, schoolID); err != nil {
			return nil, pagination.Meta{}, apperror.Internal(err)
		}
	}
	if (q.ClassID != nil || q.Unassigned) && semesterID == nil {
		return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "wajib diisi karena belum ada semester aktif"}})
	}

	p := pagination.New(q.Page, q.Limit)
	rows, total, err := s.repo.List(ctx, ListFilter{
		SchoolID: schoolID, Search: strings.TrimSpace(q.Search), Status: q.Status,
		ClassID: q.ClassID, SemesterID: semesterID, Unassigned: q.Unassigned,
		Offset: p.Offset(), Limit: p.Limit,
	})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items := make([]StudentResponse, 0, len(rows))
	for i := range rows {
		items = append(items, toResponse(&rows[i]))
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*StudentResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.row(ctx, schoolID, id)
}

// Create membuat akun (username = NISN) dan data siswa dalam satu transaksi, lalu (opsional)
// menempatkannya di kelas pada semester aktif.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateStudentRequest) (*CreateStudentResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	return s.create(ctx, schoolID, req)
}

func (s *Service) create(ctx context.Context, schoolID uuid.UUID, req CreateStudentRequest) (*CreateStudentResponse, error) {
	st := &Student{SchoolID: schoolID, Status: StatusActive}
	if err := s.apply(ctx, st, req.StudentInput); err != nil {
		return nil, err
	}
	password, generated := req.Password, ""
	if password == "" {
		generated = randomPassword()
		password = generated
	}

	err := s.tx.Do(ctx, func(ctx context.Context) error {
		userID, err := s.accounts.CreateStudentAccount(ctx, schoolID, AccountInput{
			Name: req.Name, NISN: st.NISN, Email: req.Email, Password: password,
		})
		if err != nil {
			return err
		}
		st.UserID = userID
		if err := s.repo.Create(ctx, st); err != nil {
			return mapRepoError(err)
		}
		if req.ClassID != nil {
			return s.classes.PlaceInActiveSemester(ctx, schoolID, st.ID, *req.ClassID)
		}
		return nil
	})
	if err != nil {
		return nil, asAppError(err)
	}
	res, err := s.row(ctx, schoolID, st.ID)
	if err != nil {
		return nil, err
	}
	return &CreateStudentResponse{StudentResponse: *res, InitialPassword: generated}, nil
}

// Update mengubah data siswa dan menyamakan akunnya (nama, NISN, email). Perubahan status
// selain active menonaktifkan akun; kembali active mengaktifkannya lagi.
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateStudentRequest) (*StudentResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.apply(ctx, st, req.StudentInput); err != nil {
		return nil, err
	}
	statusChanged := st.Status != req.Status
	if statusChanged {
		now := time.Now()
		st.Status, st.StatusChangedAt = req.Status, &now
	}

	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Update(ctx, st); err != nil {
			return mapRepoError(err)
		}
		if err := s.accounts.UpdateStudentAccount(ctx, st.UserID, AccountInput{Name: req.Name, NISN: st.NISN, Email: req.Email}); err != nil {
			return err
		}
		if statusChanged {
			return s.accounts.SetAccountActive(ctx, st.UserID, st.Status == StatusActive)
		}
		return nil
	})
	if err != nil {
		return nil, asAppError(err)
	}
	return s.row(ctx, schoolID, id)
}

// Delete melakukan soft delete siswa beserta akunnya. Riwayat kelas tetap tersimpan.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	st, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return mapRepoError(err)
	}
	return asAppError(s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Delete(ctx, schoolID, id); err != nil {
			return mapRepoError(err)
		}
		return s.accounts.DeleteAccount(ctx, st.UserID)
	}))
}

func (s *Service) ClassHistory(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) ([]ClassHistoryItem, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.Find(ctx, schoolID, id); err != nil {
		return nil, mapRepoError(err)
	}
	rows, err := s.repo.ClassHistory(ctx, schoolID, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	items := make([]ClassHistoryItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, ClassHistoryItem{
			AcademicYear: r.AcademicYear, SemesterID: r.SemesterID, Term: r.Term, TermName: termName(r.Term),
			ClassID: r.ClassID, ClassName: r.ClassName, GradeLevel: r.GradeLevel,
		})
	}
	return items, nil
}

// ---- dipakai modul lain lewat adapter ----

// ByUser mengembalikan siswa (yang belum dihapus) pemilik akun userID.
func (s *Service) ByUser(ctx context.Context, userID uuid.UUID) (*Student, error) {
	st, err := s.repo.FindByUser(ctx, userID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return st, nil
}

// Statuses mengembalikan status siswa (yang belum dihapus) milik sekolah.
func (s *Service) Statuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.repo.Statuses(ctx, schoolID, ids)
}

// SetStatuses mengubah status beberapa siswa (mis. lulus) dan menyesuaikan status akunnya.
// Dipanggil di dalam transaksi pemanggil.
func (s *Service) SetStatuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, status string) error {
	if !IsValidStatus(status) {
		return apperror.BadRequest("Status siswa tidak dikenal")
	}
	userIDs, err := s.repo.SetStatus(ctx, schoolID, ids, status)
	if err != nil {
		return apperror.Internal(err)
	}
	for _, uid := range userIDs {
		if err := s.accounts.SetAccountActive(ctx, uid, status == StatusActive); err != nil {
			return err
		}
	}
	return nil
}

// ---- helper ----

// apply memvalidasi dan menormalkan input, memeriksa keunikan NIS/NISN dalam sekolah, lalu
// mengisi entity.
func (s *Service) apply(ctx context.Context, st *Student, in StudentInput) error {
	nis, nisn := strings.TrimSpace(in.NIS), strings.TrimSpace(in.NISN)
	if !nisPattern.MatchString(nis) {
		return apperror.Validation([]apperror.FieldError{{Field: "nis", Message: "hanya boleh huruf, angka, titik, garis bawah, atau tanda hubung (maks 20 karakter)"}})
	}
	birth, err := optionalDate("birth_date", in.BirthDate)
	if err != nil {
		return err
	}
	admission, err := optionalDate("admission_date", in.AdmissionDate)
	if err != nil {
		return err
	}
	if nis != st.NIS {
		exists, err := s.repo.NISExists(ctx, st.SchoolID, nis, st.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("NIS " + nis + " sudah dipakai siswa lain di sekolah ini")
		}
	}
	if nisn != st.NISN {
		exists, err := s.repo.NISNExists(ctx, st.SchoolID, nisn, st.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("NISN " + nisn + " sudah dipakai siswa lain di sekolah ini")
		}
	}
	st.NIS, st.NISN = nis, nisn
	st.Gender = optional(strings.ToUpper(in.Gender))
	st.BirthPlace = optional(in.BirthPlace)
	st.BirthDate, st.AdmissionDate = birth, admission
	return nil
}

func (s *Service) row(ctx context.Context, schoolID, id uuid.UUID) (*StudentResponse, error) {
	semesterID, err := s.classes.ActiveSemesterID(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	row, err := s.repo.FindRow(ctx, schoolID, id, semesterID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(row)
	return &res, nil
}

func optionalDate(field, v string) (*date.Date, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	d, err := date.Parse(v)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: field, Message: "format tanggal harus YYYY-MM-DD"}})
	}
	return &d, nil
}

func optional(s string) *string {
	v := strings.TrimSpace(s)
	if v == "" {
		return nil
	}
	return &v
}

// randomPassword membuat password awal 8 karakter tanpa huruf/angka yang mirip (0/O, 1/l/I).
func randomPassword() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[n.Int64()]
	}
	return string(b)
}

// asAppError memastikan error dari transaksi (bisa dari modul lain lewat adapter) berbentuk apperror.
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
		return apperror.NotFound("Siswa tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("NIS atau NISN sudah dipakai siswa lain di sekolah ini")
	default:
		return apperror.Internal(err)
	}
}
