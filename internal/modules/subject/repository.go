package subject

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound  = errors.New("mata pelajaran tidak ditemukan")
	ErrDuplicate = errors.New("kode atau nama mata pelajaran sudah dipakai")
	ErrInUse     = errors.New("mata pelajaran masih dipakai")
)

type ListFilter struct {
	SchoolID uuid.UUID
	Search   string
	IsActive *bool
	Offset   int
	Limit    int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel subjects.
type Repository interface {
	Create(ctx context.Context, s *Subject) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Subject, error)
	List(ctx context.Context, f ListFilter) ([]Subject, int64, error)
	// Exists memeriksa kode/nama (tanpa membedakan huruf besar/kecil) dalam sekolah.
	Exists(ctx context.Context, schoolID uuid.UUID, column, value string, excludeID uuid.UUID) (bool, error)
	Update(ctx context.Context, s *Subject) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

func (r *gormRepository) Create(ctx context.Context, s *Subject) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	err := r.conn(ctx).Create(s).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Subject, error) {
	var s Subject
	err := r.conn(ctx).First(&s, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Subject, int64, error) {
	q := r.conn(ctx).Model(&Subject{}).Where("school_id = ?", f.SchoolID)
	if f.Search != "" {
		p := pagination.ContainsPattern(f.Search)
		q = q.Where("(name ILIKE ? OR code ILIKE ?)", p, p)
	}
	if f.IsActive != nil {
		q = q.Where("is_active = ?", *f.IsActive)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []Subject{}
	if total == 0 {
		return items, 0, nil
	}
	err := q.Order("lower(name)").Offset(f.Offset).Limit(f.Limit).Find(&items).Error
	return items, total, err
}

func (r *gormRepository) Exists(ctx context.Context, schoolID uuid.UUID, column, value string, excludeID uuid.UUID) (bool, error) {
	if column != "code" && column != "name" {
		return false, errors.New("kolom tidak didukung")
	}
	q := r.conn(ctx).Model(&Subject{}).Where("school_id = ? AND lower("+column+") = ?", schoolID, strings.ToLower(value))
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) Update(ctx context.Context, s *Subject) error {
	s.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(s).Where("school_id = ?", s.SchoolID).
		Select("code", "name", "is_active", "updated_at").Updates(s)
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

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Subject{})
	if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
		return ErrInUse
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
