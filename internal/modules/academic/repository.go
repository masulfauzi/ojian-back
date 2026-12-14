package academic

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

var (
	ErrNotFound  = errors.New("data akademik tidak ditemukan")
	ErrDuplicate = errors.New("nama tahun pelajaran sudah dipakai")
	ErrOverlap   = errors.New("periode beririsan")
	ErrInUse     = errors.New("data masih dipakai")
	ErrInvalid   = errors.New("data melanggar aturan database")
)

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel academic_years dan
// semesters. Semua method menerima schoolID sebagai lingkup wajib.
type Repository interface {
	CreateYear(ctx context.Context, y *AcademicYear, sems []Semester) error
	FindYear(ctx context.Context, schoolID, id uuid.UUID) (*AcademicYear, error)
	ListYears(ctx context.Context, schoolID uuid.UUID, offset, limit int) ([]AcademicYear, int64, error)
	UpdateYear(ctx context.Context, y *AcademicYear) error
	// DeleteYear menghapus tahun beserta semesternya; ErrInUse bila masih dipakai kelas.
	DeleteYear(ctx context.Context, schoolID, id uuid.UUID) error
	YearNameExists(ctx context.Context, schoolID uuid.UUID, name string, excludeID uuid.UUID) (bool, error)

	SemestersOf(ctx context.Context, yearIDs []uuid.UUID) ([]Semester, error)
	FindSemester(ctx context.Context, schoolID, id uuid.UUID) (*Semester, error)
	ListSemesters(ctx context.Context, schoolID uuid.UUID, yearID *uuid.UUID) ([]Semester, error)
	ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*Semester, error)
	UpdateSemesterDates(ctx context.Context, s *Semester) error
	// ActivateSemester menonaktifkan semester aktif lama lalu mengaktifkan id, dalam satu transaksi.
	ActivateSemester(ctx context.Context, schoolID, id uuid.UUID) error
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

func (r *gormRepository) CreateYear(ctx context.Context, y *AcademicYear, sems []Semester) error {
	if y.ID == uuid.Nil {
		y.ID = uuid.New()
	}
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(y).Error; err != nil {
			return err
		}
		for i := range sems {
			if sems[i].ID == uuid.Nil {
				sems[i].ID = uuid.New()
			}
			sems[i].SchoolID = y.SchoolID
			sems[i].AcademicYearID = y.ID
		}
		return tx.Create(&sems).Error
	})
	return translate(err)
}

func (r *gormRepository) FindYear(ctx context.Context, schoolID, id uuid.UUID) (*AcademicYear, error) {
	var y AcademicYear
	err := r.conn(ctx).First(&y, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &y, err
}

func (r *gormRepository) ListYears(ctx context.Context, schoolID uuid.UUID, offset, limit int) ([]AcademicYear, int64, error) {
	q := r.conn(ctx).Model(&AcademicYear{}).Where("school_id = ?", schoolID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	years := []AcademicYear{}
	if total == 0 {
		return years, 0, nil
	}
	err := q.Order("start_date DESC").Offset(offset).Limit(limit).Find(&years).Error
	return years, total, err
}

func (r *gormRepository) UpdateYear(ctx context.Context, y *AcademicYear) error {
	res := r.conn(ctx).Model(y).Where("school_id = ?", y.SchoolID).
		Select("name", "start_date", "end_date", "updated_at").Updates(y)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) DeleteYear(ctx context.Context, schoolID, id uuid.UUID) error {
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("academic_year_id = ? AND school_id = ?", id, schoolID).Delete(&Semester{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ? AND school_id = ?", id, schoolID).Delete(&AcademicYear{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
	return translate(err)
}

func (r *gormRepository) YearNameExists(ctx context.Context, schoolID uuid.UUID, name string, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&AcademicYear{}).Where("school_id = ? AND name = ?", schoolID, name)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) SemestersOf(ctx context.Context, yearIDs []uuid.UUID) ([]Semester, error) {
	sems := []Semester{}
	if len(yearIDs) == 0 {
		return sems, nil
	}
	err := r.conn(ctx).Where("academic_year_id IN ?", yearIDs).Order("term").Find(&sems).Error
	return sems, err
}

func (r *gormRepository) FindSemester(ctx context.Context, schoolID, id uuid.UUID) (*Semester, error) {
	var s Semester
	err := r.conn(ctx).First(&s, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepository) ListSemesters(ctx context.Context, schoolID uuid.UUID, yearID *uuid.UUID) ([]Semester, error) {
	q := r.conn(ctx).Where("school_id = ?", schoolID)
	if yearID != nil {
		q = q.Where("academic_year_id = ?", *yearID)
	}
	sems := []Semester{}
	err := q.Order("start_date DESC").Find(&sems).Error
	return sems, err
}

func (r *gormRepository) ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*Semester, error) {
	var s Semester
	err := r.conn(ctx).First(&s, "school_id = ? AND is_active", schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepository) UpdateSemesterDates(ctx context.Context, s *Semester) error {
	res := r.conn(ctx).Model(s).Where("school_id = ?", s.SchoolID).
		Select("start_date", "end_date", "updated_at").Updates(s)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) ActivateSemester(ctx context.Context, schoolID, id uuid.UUID) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		// Nonaktifkan dulu agar index parsial "satu semester aktif per sekolah" tidak dilanggar.
		if err := tx.Model(&Semester{}).Where("school_id = ? AND is_active AND id <> ?", schoolID, id).
			Updates(map[string]any{"is_active": false, "updated_at": now}).Error; err != nil {
			return err
		}
		res := tx.Model(&Semester{}).Where("id = ? AND school_id = ?", id, schoolID).
			Updates(map[string]any{"is_active": true, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	}))
}

// translate memetakan error database ke sentinel error modul.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return err
	case database.IsExclusionViolation(err):
		return ErrOverlap
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return ErrInUse
	case errors.Is(err, gorm.ErrCheckConstraintViolated):
		return ErrInvalid
	default:
		return err
	}
}
