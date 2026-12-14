package calendar

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

var (
	ErrNotFound = errors.New("hari libur tidak ditemukan")
	ErrInvalid  = errors.New("data hari libur tidak valid")
)

type ListFilter struct {
	SchoolID uuid.UUID
	From, To *date.Date
	Offset   int
	Limit    int
}

// Repository adalah satu-satunya pemakai GORM untuk tabel school_holidays.
type Repository interface {
	Create(ctx context.Context, h *Holiday) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Holiday, error)
	List(ctx context.Context, f ListFilter) ([]Holiday, int64, error)
	Update(ctx context.Context, h *Holiday) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

func (r *gormRepository) Create(ctx context.Context, h *Holiday) error {
	if h.ID == uuid.Nil {
		h.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(h).Error)
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Holiday, error) {
	var h Holiday
	err := r.conn(ctx).First(&h, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &h, err
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Holiday, int64, error) {
	q := r.conn(ctx).Model(&Holiday{}).Where("school_id = ?", f.SchoolID)
	if f.From != nil {
		q = q.Where("end_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("start_date <= ?", *f.To)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []Holiday{}
	err := q.Order("start_date, name").Offset(f.Offset).Limit(f.Limit).Find(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Update(ctx context.Context, h *Holiday) error {
	res := r.conn(ctx).Model(h).Where("school_id = ?", h.SchoolID).
		Select("name", "start_date", "end_date").Updates(h)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Holiday{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func translate(err error) error {
	if errors.Is(err, gorm.ErrCheckConstraintViolated) || errors.Is(err, gorm.ErrForeignKeyViolated) {
		return ErrInvalid
	}
	return err
}
