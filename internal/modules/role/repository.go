package role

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
	ErrNotFound  = errors.New("role tidak ditemukan")
	ErrDuplicate = errors.New("kode role sudah dipakai")
	ErrInUse     = errors.New("role masih dipakai user")
)

type ListFilter struct {
	// AllSchools: tampilkan semua role (khusus user platform tanpa filter sekolah).
	AllSchools bool
	// SchoolID: tampilkan role sistem + role kustom milik sekolah ini.
	SchoolID     *uuid.UUID
	ExcludeCodes []string
	Search       string
	Offset       int
	Limit        int
}

// MatrixRow adalah hasil query 6.3 (semua halaman aktif beserta hak role).
type MatrixRow struct {
	MenuID    uuid.UUID
	Code      string
	Name      string
	ParentID  *uuid.UUID
	SortOrder int
	CanView   bool
	CanCreate bool
	CanUpdate bool
	CanDelete bool
}

// PermissionRow adalah hak role aktif pada satu menu (query 6.2 untuk semua menu).
type PermissionRow struct {
	Code      string
	CanView   bool
	CanCreate bool
	CanUpdate bool
	CanDelete bool
}

// SidebarRow adalah hasil query 6.1.
type SidebarRow struct {
	ID        uuid.UUID
	ParentID  *uuid.UUID
	Code      string
	Name      string
	Type      string
	Path      *string
	Icon      *string
	SortOrder int
	Product   string
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel roles dan role_menus.
// Query hak akses membaca tabel menus (read-only) karena selalu digabung dengan role_menus.
type Repository interface {
	Create(ctx context.Context, r *Role) error
	FindByID(ctx context.Context, id uuid.UUID) (*Role, error)
	FindByIDs(ctx context.Context, ids []uuid.UUID) ([]Role, error)
	FindSystemByCode(ctx context.Context, code string) (*Role, error)
	CodeExists(ctx context.Context, schoolID *uuid.UUID, code string, excludeID uuid.UUID) (bool, error)
	List(ctx context.Context, f ListFilter) ([]Role, int64, error)
	Update(ctx context.Context, r *Role) error
	Delete(ctx context.Context, id uuid.UUID) error

	Matrix(ctx context.Context, roleID uuid.UUID) ([]MatrixRow, error)
	ReplaceMatrix(ctx context.Context, roleID uuid.UUID, rows []RoleMenu) error
	Permissions(ctx context.Context, roleID uuid.UUID) ([]PermissionRow, error)
	Sidebar(ctx context.Context, roleID uuid.UUID) ([]SidebarRow, error)
	CountRoleMenusByMenu(ctx context.Context, menuID uuid.UUID) (int64, error)
	// GrantFull memberi akses penuh pada menu ke role sistem dengan kode tertentu.
	GrantFull(ctx context.Context, systemRoleCode string, menuID uuid.UUID) error
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) Create(ctx context.Context, role *Role) error {
	if role.ID == uuid.Nil {
		role.ID = uuid.New()
	}
	err := database.Conn(ctx, r.db).Create(role).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) FindByID(ctx context.Context, id uuid.UUID) (*Role, error) {
	var role Role
	err := database.Conn(ctx, r.db).First(&role, "id = ?", id).Error
	return one(&role, err)
}

func (r *gormRepository) FindByIDs(ctx context.Context, ids []uuid.UUID) ([]Role, error) {
	roles := []Role{}
	if len(ids) == 0 {
		return roles, nil
	}
	err := database.Conn(ctx, r.db).Where("id IN ?", ids).Find(&roles).Error
	return roles, err
}

func (r *gormRepository) FindSystemByCode(ctx context.Context, code string) (*Role, error) {
	var role Role
	err := database.Conn(ctx, r.db).First(&role, "code = ? AND school_id IS NULL", code).Error
	return one(&role, err)
}

func (r *gormRepository) CodeExists(ctx context.Context, schoolID *uuid.UUID, code string, excludeID uuid.UUID) (bool, error) {
	q := database.Conn(ctx, r.db).Model(&Role{}).Where("code = ?", code)
	if schoolID == nil {
		q = q.Where("school_id IS NULL")
	} else {
		q = q.Where("school_id = ?", *schoolID)
	}
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Role, int64, error) {
	q := database.Conn(ctx, r.db).Model(&Role{})
	if !f.AllSchools {
		if f.SchoolID != nil {
			q = q.Where("(school_id IS NULL OR school_id = ?)", *f.SchoolID)
		} else {
			q = q.Where("school_id IS NULL")
		}
	}
	if len(f.ExcludeCodes) > 0 {
		q = q.Where("NOT (school_id IS NULL AND code IN ?)", f.ExcludeCodes)
	}
	if f.Search != "" {
		pattern := pagination.ContainsPattern(f.Search)
		q = q.Where("(name ILIKE ? OR code ILIKE ?)", pattern, pattern)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	roles := []Role{}
	if total == 0 {
		return roles, 0, nil
	}
	err := q.Order("school_id NULLS FIRST").Order("name").Order("id").
		Offset(f.Offset).Limit(f.Limit).Find(&roles).Error
	return roles, total, err
}

func (r *gormRepository) Update(ctx context.Context, role *Role) error {
	res := database.Conn(ctx, r.db).Model(role).
		Select("code", "name", "description", "is_active", "updated_at").
		Updates(role)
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

// Delete menghapus permanen. FK user_roles (RESTRICT) menolak bila role masih dipakai;
// baris role_menus ikut terhapus (CASCADE).
func (r *gormRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res := database.Conn(ctx, r.db).Delete(&Role{}, "id = ?", id)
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

func (r *gormRepository) Matrix(ctx context.Context, roleID uuid.UUID) ([]MatrixRow, error) {
	rows := []MatrixRow{}
	err := database.Conn(ctx, r.db).Raw(`
		SELECT m.id AS menu_id, m.code, m.name, m.parent_id, m.sort_order,
		       COALESCE(rm.can_view,   false) AS can_view,
		       COALESCE(rm.can_create, false) AS can_create,
		       COALESCE(rm.can_update, false) AS can_update,
		       COALESCE(rm.can_delete, false) AS can_delete
		FROM menus m
		LEFT JOIN role_menus rm ON rm.menu_id = m.id AND rm.role_id = ?
		WHERE m.type = 'page' AND m.is_active
		ORDER BY m.sort_order, m.name`, roleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ReplaceMatrix(ctx context.Context, roleID uuid.UUID, rows []RoleMenu) error {
	return database.Conn(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", roleID).Delete(&RoleMenu{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		now := time.Now()
		for i := range rows {
			rows[i].RoleID = roleID
			rows[i].CreatedAt = now
			rows[i].UpdatedAt = now
		}
		return tx.Create(&rows).Error
	})
}

func (r *gormRepository) Permissions(ctx context.Context, roleID uuid.UUID) ([]PermissionRow, error) {
	rows := []PermissionRow{}
	err := database.Conn(ctx, r.db).Raw(`
		SELECT m.code, rm.can_view, rm.can_create, rm.can_update, rm.can_delete
		FROM role_menus rm
		JOIN roles r ON r.id = rm.role_id AND r.is_active
		JOIN menus m ON m.id = rm.menu_id AND m.is_active
		WHERE rm.role_id = ?`, roleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Sidebar(ctx context.Context, roleID uuid.UUID) ([]SidebarRow, error) {
	rows := []SidebarRow{}
	err := database.Conn(ctx, r.db).Raw(`
		WITH RECURSIVE allowed AS (
		    SELECT rm.menu_id
		    FROM role_menus rm
		    JOIN roles r ON r.id = rm.role_id AND r.is_active
		    WHERE rm.role_id = ? AND rm.can_view
		),
		visible AS (
		    SELECT m.*
		    FROM menus m
		    JOIN allowed a ON a.menu_id = m.id
		    WHERE m.is_active
		    UNION
		    SELECT p.*
		    FROM menus p
		    JOIN visible v ON v.parent_id = p.id
		    WHERE p.is_active
		)
		SELECT id, parent_id, code, name, type, path, icon, sort_order, product
		FROM visible
		ORDER BY sort_order, name`, roleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) CountRoleMenusByMenu(ctx context.Context, menuID uuid.UUID) (int64, error) {
	var count int64
	err := database.Conn(ctx, r.db).Model(&RoleMenu{}).Where("menu_id = ?", menuID).Count(&count).Error
	return count, err
}

func (r *gormRepository) GrantFull(ctx context.Context, systemRoleCode string, menuID uuid.UUID) error {
	return database.Conn(ctx, r.db).Exec(`
		INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
		SELECT id, ?, true, true, true, true FROM roles WHERE code = ? AND school_id IS NULL
		ON CONFLICT (role_id, menu_id) DO UPDATE
		SET can_view = true, can_create = true, can_update = true, can_delete = true`,
		menuID, systemRoleCode).Error
}

func one(role *Role, err error) (*Role, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return role, nil
}
