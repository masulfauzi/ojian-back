package student

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound  = errors.New("siswa tidak ditemukan")
	ErrDuplicate = errors.New("NIS atau NISN sudah dipakai")
)

type ListFilter struct {
	SchoolID uuid.UUID
	Search   string
	Status   string
	ClassID  *uuid.UUID
	// SemesterID menentukan kelas yang ikut ditampilkan; bersama Unassigned: siswa aktif
	// yang belum punya kelas pada semester itu (query 6.4).
	SemesterID *uuid.UUID
	Unassigned bool
	Offset     int
	Limit      int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel students. Query baca
// menggabungkan users (nama/akun) dan class_students/classes (kelas) secara read-only.
// Semua method menerima schoolID sebagai lingkup wajib.
type Repository interface {
	Create(ctx context.Context, s *Student) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Student, error)
	FindByUser(ctx context.Context, userID uuid.UUID) (*Student, error)
	FindRow(ctx context.Context, schoolID, id uuid.UUID, semesterID *uuid.UUID) (*StudentRow, error)
	List(ctx context.Context, f ListFilter) ([]StudentRow, int64, error)
	NISExists(ctx context.Context, schoolID uuid.UUID, nis string, excludeID uuid.UUID) (bool, error)
	NISNExists(ctx context.Context, schoolID uuid.UUID, nisn string, excludeID uuid.UUID) (bool, error)
	Update(ctx context.Context, s *Student) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
	ClassHistory(ctx context.Context, schoolID, id uuid.UUID) ([]ClassHistoryRow, error)
	// Statuses mengembalikan status siswa (yang belum dihapus) milik sekolah.
	Statuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// SetStatus mengubah status beberapa siswa dan mengembalikan user_id mereka.
	SetStatus(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, status string) ([]uuid.UUID, error)
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

// conn memakai transaksi dari context bila ada (lihat database.Transactor).
func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

func (r *gormRepository) Create(ctx context.Context, s *Student) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	err := r.conn(ctx).Create(s).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Student, error) {
	var s Student
	err := r.conn(ctx).First(&s, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepository) FindByUser(ctx context.Context, userID uuid.UUID) (*Student, error) {
	var s Student
	err := r.conn(ctx).First(&s, "user_id = ?", userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

// base membangun query siswa + akun + (opsional) kelas pada semester tertentu, beserta daftar
// kolomnya. Kolom dipasang terpisah agar Count tidak terpengaruh Select.
func (r *gormRepository) base(ctx context.Context, schoolID uuid.UUID, semesterID *uuid.UUID) (*gorm.DB, string) {
	q := r.conn(ctx).Table("students s").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND s.deleted_at IS NULL", schoolID)
	cols := "s.*, u.name, u.username, u.email, u.is_active AS account_active"
	if semesterID != nil {
		q = q.Joins("LEFT JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = ?", *semesterID).
			Joins("LEFT JOIN classes c ON c.id = cs.class_id")
		cols += ", c.id AS class_id, c.name AS class_name, c.grade_level"
	}
	return q, cols
}

func (r *gormRepository) FindRow(ctx context.Context, schoolID, id uuid.UUID, semesterID *uuid.UUID) (*StudentRow, error) {
	var row StudentRow
	q, cols := r.base(ctx, schoolID, semesterID)
	res := q.Select(cols).Where("s.id = ?", id).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]StudentRow, int64, error) {
	q, cols := r.base(ctx, f.SchoolID, f.SemesterID)
	if f.Search != "" {
		p := pagination.ContainsPattern(f.Search)
		q = q.Where("(u.name ILIKE ? OR s.nis ILIKE ? OR s.nisn ILIKE ?)", p, p, p)
	}
	if f.Status != "" {
		q = q.Where("s.status = ?", f.Status)
	}
	if f.SemesterID != nil {
		switch {
		case f.Unassigned:
			q = q.Where("s.status = ? AND cs.student_id IS NULL", StatusActive)
		case f.ClassID != nil:
			q = q.Where("cs.class_id = ?", *f.ClassID)
		}
	}

	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []StudentRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(cols).Order("u.name").Order("s.id").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) NISExists(ctx context.Context, schoolID uuid.UUID, nis string, excludeID uuid.UUID) (bool, error) {
	return r.exists(ctx, schoolID, "nis = ?", nis, excludeID)
}

func (r *gormRepository) NISNExists(ctx context.Context, schoolID uuid.UUID, nisn string, excludeID uuid.UUID) (bool, error) {
	return r.exists(ctx, schoolID, "nisn = ?", nisn, excludeID)
}

func (r *gormRepository) exists(ctx context.Context, schoolID uuid.UUID, cond, value string, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&Student{}).Where("school_id = ?", schoolID).Where(cond, value)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) Update(ctx context.Context, s *Student) error {
	s.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(s).Where("school_id = ?", s.SchoolID).
		Select("nis", "nisn", "gender", "birth_place", "birth_date", "admission_date",
			"status", "status_changed_at", "updated_at").
		Updates(s)
	if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete melakukan soft delete (NIS/NISN bisa dipakai lagi karena index unik parsial).
func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Student{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) ClassHistory(ctx context.Context, schoolID, id uuid.UUID) ([]ClassHistoryRow, error) {
	rows := []ClassHistoryRow{}
	err := r.conn(ctx).Raw(`
		SELECT ay.name AS academic_year, sm.id AS semester_id, sm.term,
		       c.id AS class_id, c.name AS class_name, c.grade_level
		FROM class_students cs
		JOIN semesters sm      ON sm.id = cs.semester_id
		JOIN academic_years ay ON ay.id = sm.academic_year_id
		JOIN classes c         ON c.id = cs.class_id
		WHERE cs.student_id = ? AND cs.school_id = ?
		ORDER BY sm.start_date`, id, schoolID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Statuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []Student
	if err := r.conn(ctx).Select("id", "status").
		Where("school_id = ? AND id IN ?", schoolID, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, s := range rows {
		out[s.ID] = s.Status
	}
	return out, nil
}

func (r *gormRepository) SetStatus(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, status string) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	now := time.Now()
	var students []Student
	q := r.conn(ctx).Model(&students).Where("school_id = ? AND id IN ?", schoolID, ids)
	if err := q.Select("id", "user_id").Find(&students).Error; err != nil {
		return nil, err
	}
	if err := r.conn(ctx).Model(&Student{}).Where("school_id = ? AND id IN ?", schoolID, ids).
		Updates(map[string]any{"status": status, "status_changed_at": now, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	userIDs := make([]uuid.UUID, 0, len(students))
	for _, s := range students {
		userIDs = append(userIDs, s.UserID)
	}
	return userIDs, nil
}
