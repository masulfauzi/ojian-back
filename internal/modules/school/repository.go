package school

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound  = errors.New("sekolah tidak ditemukan")
	ErrDuplicate = errors.New("kode atau NPSN sekolah sudah dipakai")
)

type ListFilter struct {
	// OnlyID membatasi hasil ke satu sekolah (isolasi untuk user sekolah).
	OnlyID         *uuid.UUID
	Search         string
	EducationLevel string
	IsActive       *bool
	Offset         int
	Limit          int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel schools.
type Repository interface {
	Create(ctx context.Context, s *School) error
	FindByID(ctx context.Context, id uuid.UUID) (*School, error)
	FindByCode(ctx context.Context, code string) (*School, error)
	CodeExists(ctx context.Context, code string, excludeID uuid.UUID) (bool, error)
	NPSNExists(ctx context.Context, npsn string, excludeID uuid.UUID) (bool, error)
	List(ctx context.Context, f ListFilter) ([]School, int64, error)
	Update(ctx context.Context, s *School) error
	Delete(ctx context.Context, id uuid.UUID) error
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

func (r *gormRepository) Create(ctx context.Context, s *School) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	err := r.conn(ctx).Create(s).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) FindByID(ctx context.Context, id uuid.UUID) (*School, error) {
	var s School
	err := r.conn(ctx).First(&s, "id = ?", id).Error
	return one(&s, err)
}

func (r *gormRepository) FindByCode(ctx context.Context, code string) (*School, error) {
	var s School
	err := r.conn(ctx).First(&s, "code = ?", code).Error
	return one(&s, err)
}

func (r *gormRepository) CodeExists(ctx context.Context, code string, excludeID uuid.UUID) (bool, error) {
	return r.exists(ctx, "code = ?", code, excludeID)
}

func (r *gormRepository) NPSNExists(ctx context.Context, npsn string, excludeID uuid.UUID) (bool, error) {
	return r.exists(ctx, "npsn = ?", npsn, excludeID)
}

func (r *gormRepository) exists(ctx context.Context, cond string, value any, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&School{}).Where(cond, value)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]School, int64, error) {
	q := r.conn(ctx).Model(&School{})
	if f.OnlyID != nil {
		q = q.Where("id = ?", *f.OnlyID)
	}
	if f.Search != "" {
		pattern := pagination.ContainsPattern(f.Search)
		q = q.Where("(name ILIKE ? OR code ILIKE ? OR npsn ILIKE ?)", pattern, pattern, pattern)
	}
	if f.EducationLevel != "" {
		q = q.Where("education_level = ?", f.EducationLevel)
	}
	if f.IsActive != nil {
		q = q.Where("is_active = ?", *f.IsActive)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	schools := []School{}
	if total == 0 {
		return schools, 0, nil
	}
	err := q.Order("name").Order("id").Offset(f.Offset).Limit(f.Limit).Find(&schools).Error
	return schools, total, err
}

func (r *gormRepository) Update(ctx context.Context, s *School) error {
	res := r.conn(ctx).Model(s).
		Select("code", "npsn", "name", "education_level", "ownership", "address", "city",
			"province", "postal_code", "phone", "email", "logo_url", "timezone", "is_active", "updated_at").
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

// Delete melakukan soft delete.
func (r *gormRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res := r.conn(ctx).Delete(&School{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func one(s *School, err error) (*School, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}
