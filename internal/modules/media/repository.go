package media

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/USERNAME/exam-api/internal/database"
)

var ErrNotFound = errors.New("media tidak ditemukan")

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel media_files.
type Repository interface {
	Create(ctx context.Context, m *MediaFile) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*MediaFile, error)
	// ExistingIDs mengembalikan ID media aktif milik sekolah dengan purpose tertentu.
	ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, purpose string) ([]uuid.UUID, error)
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

func (r *gormRepository) Create(ctx context.Context, m *MediaFile) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return r.conn(ctx).Create(m).Error
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*MediaFile, error) {
	var m MediaFile
	err := r.conn(ctx).First(&m, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &m, err
}

func (r *gormRepository) ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, purpose string) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	if len(ids) == 0 {
		return out, nil
	}
	err := r.conn(ctx).Model(&MediaFile{}).
		Where("school_id = ? AND purpose = ? AND id IN ?", schoolID, purpose, ids).
		Pluck("id", &out).Error
	return out, err
}

// Delete melakukan soft delete; objek di penyimpanan dibiarkan untuk pembersihan berkala.
func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&MediaFile{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
