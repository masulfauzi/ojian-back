package menu

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrNotFound    = errors.New("menu tidak ditemukan")
	ErrDuplicate   = errors.New("kode menu sudah dipakai")
	ErrHasChildren = errors.New("menu masih memiliki anak")
)

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel menus.
type Repository interface {
	Create(ctx context.Context, m *Menu) error
	FindByID(ctx context.Context, id uuid.UUID) (*Menu, error)
	FindAll(ctx context.Context) ([]Menu, error)
	CodeExists(ctx context.Context, code string, excludeID uuid.UUID) (bool, error)
	CountChildren(ctx context.Context, id uuid.UUID) (int64, error)
	Update(ctx context.Context, m *Menu) error
	Delete(ctx context.Context, id uuid.UUID) error
	// Reorder memperbarui parent_id dan sort_order beberapa menu dalam satu transaksi.
	Reorder(ctx context.Context, items []ReorderItem) error
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) Create(ctx context.Context, m *Menu) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	err := r.db.WithContext(ctx).Create(m).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) FindByID(ctx context.Context, id uuid.UUID) (*Menu, error) {
	var m Menu
	err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *gormRepository) FindAll(ctx context.Context) ([]Menu, error) {
	menus := []Menu{}
	err := r.db.WithContext(ctx).Order("sort_order").Order("name").Find(&menus).Error
	return menus, err
}

func (r *gormRepository) CodeExists(ctx context.Context, code string, excludeID uuid.UUID) (bool, error) {
	q := r.db.WithContext(ctx).Model(&Menu{}).Where("code = ?", code)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *gormRepository) CountChildren(ctx context.Context, id uuid.UUID) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&Menu{}).Where("parent_id = ?", id).Count(&count).Error
	return count, err
}

func (r *gormRepository) Update(ctx context.Context, m *Menu) error {
	res := r.db.WithContext(ctx).Model(m).
		Select("parent_id", "code", "name", "type", "path", "icon", "sort_order", "is_active", "product", "updated_at").
		Updates(m)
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

func (r *gormRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(&Menu{}, "id = ?", id)
	if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
		return ErrHasChildren
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Reorder(ctx context.Context, items []ReorderItem) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for _, it := range items {
			res := tx.Model(&Menu{}).Where("id = ?", it.ID).Updates(map[string]any{
				"parent_id":  it.ParentID,
				"sort_order": it.SortOrder,
				"updated_at": now,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return ErrNotFound
			}
		}
		return nil
	})
}
