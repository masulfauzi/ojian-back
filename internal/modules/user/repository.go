package user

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
	ErrNotFound  = errors.New("user tidak ditemukan")
	ErrDuplicate = errors.New("email atau username sudah dipakai")
)

// ListFilter adalah kriteria pencarian untuk Repository.List.
type ListFilter struct {
	// AllSchools: semua user (khusus user platform tanpa filter sekolah).
	AllSchools bool
	// SchoolID: hanya user sekolah ini (nil & !AllSchools = hanya user platform).
	SchoolID *uuid.UUID
	RoleID   *uuid.UUID
	IsActive *bool
	Search   string
	Offset   int
	Limit    int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel users dan user_roles.
type Repository interface {
	CreateWithRoles(ctx context.Context, u *User, roles []UserRole) error
	FindByID(ctx context.Context, id uuid.UUID) (*User, error)
	FindByEmail(ctx context.Context, email string) (*User, error)
	// FindByUsername mencari username (unik global, tidak peka huruf besar/kecil).
	FindByUsername(ctx context.Context, username string) (*User, error)
	EmailExists(ctx context.Context, email string, excludeID uuid.UUID) (bool, error)
	UsernameExists(ctx context.Context, username string, excludeID uuid.UUID) (bool, error)
	List(ctx context.Context, f ListFilter) ([]User, int64, error)
	// UpdateWithRoles memperbarui data user dan mengganti seluruh role-nya dalam satu transaksi.
	UpdateWithRoles(ctx context.Context, u *User, roles []UserRole) error
	// UpdatePassword mengganti hash password dan mematikan flag must_change_password.
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
	TouchLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error
	// UpdateProfile memperbarui nama, username, dan email saja (role tidak berubah).
	UpdateProfile(ctx context.Context, u *User) error
	SetActive(ctx context.Context, id uuid.UUID, active bool) error
	// Delete melakukan soft delete dan mencabut semua role user.
	Delete(ctx context.Context, id uuid.UUID) error

	RolesOf(ctx context.Context, userIDs []uuid.UUID) ([]UserRole, error)
	CountBySchool(ctx context.Context, schoolID uuid.UUID) (int64, error)
	CountActiveUsersWithRole(ctx context.Context, roleID uuid.UUID) (int64, error)
	// ActiveWithRole: user aktif satu sekolah yang memegang role tertentu, urut nama.
	ActiveWithRole(ctx context.Context, schoolID, roleID uuid.UUID) ([]TeacherOption, error)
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

func (r *gormRepository) CreateWithRoles(ctx context.Context, u *User, roles []UserRole) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(u).Error; err != nil {
			return err
		}
		return insertRoles(tx, u.ID, roles)
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) FindByID(ctx context.Context, id uuid.UUID) (*User, error) {
	var u User
	err := r.conn(ctx).First(&u, "id = ?", id).Error
	return one(&u, err)
}

func (r *gormRepository) FindByEmail(ctx context.Context, email string) (*User, error) {
	var u User
	err := r.conn(ctx).First(&u, "email = ?", email).Error
	return one(&u, err)
}

func (r *gormRepository) FindByUsername(ctx context.Context, username string) (*User, error) {
	var u User
	err := r.conn(ctx).First(&u, "lower(username) = ?", strings.ToLower(username)).Error
	return one(&u, err)
}

func (r *gormRepository) EmailExists(ctx context.Context, email string, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&User{}).Where("email = ?", email)
	return count(q, excludeID)
}

func (r *gormRepository) UsernameExists(ctx context.Context, username string, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&User{}).Where("lower(username) = ?", strings.ToLower(username))
	return count(q, excludeID)
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]User, int64, error) {
	q := r.conn(ctx).Model(&User{})
	if !f.AllSchools {
		q = scopeSchool(q, f.SchoolID)
	}
	if f.RoleID != nil {
		q = q.Where("EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = users.id AND ur.role_id = ?)", *f.RoleID)
	}
	if f.IsActive != nil {
		q = q.Where("is_active = ?", *f.IsActive)
	}
	if f.Search != "" {
		pattern := pagination.ContainsPattern(f.Search)
		q = q.Where("(name ILIKE ? OR username ILIKE ? OR email ILIKE ?)", pattern, pattern, pattern)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	users := []User{}
	if total == 0 {
		return users, 0, nil
	}
	err := q.Order("created_at DESC").Order("id").Offset(f.Offset).Limit(f.Limit).Find(&users).Error
	return users, total, err
}

func (r *gormRepository) UpdateWithRoles(ctx context.Context, u *User, roles []UserRole) error {
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		u.UpdatedAt = time.Now()
		res := tx.Model(u).
			Select("school_id", "name", "username", "email", "phone", "avatar_url", "is_active", "updated_at").
			Updates(u)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		if err := tx.Where("user_id = ?", u.ID).Delete(&UserRole{}).Error; err != nil {
			return err
		}
		return insertRoles(tx, u.ID, roles)
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrDuplicate
	}
	return err
}

func (r *gormRepository) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	res := r.conn(ctx).Model(&User{}).Where("id = ?", id).Updates(map[string]any{
		"password_hash":        passwordHash,
		"must_change_password": false,
		"updated_at":           time.Now(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) TouchLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	// UpdateColumn agar updated_at dari GORM tidak ikut berubah (trigger DB tetap berjalan).
	return r.conn(ctx).Model(&User{}).Where("id = ?", id).UpdateColumn("last_login_at", at).Error
}

func (r *gormRepository) UpdateProfile(ctx context.Context, u *User) error {
	u.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(u).Select("name", "username", "email", "updated_at").Updates(u)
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

func (r *gormRepository) SetActive(ctx context.Context, id uuid.UUID, active bool) error {
	res := r.conn(ctx).Model(&User{}).Where("id = ?", id).
		Updates(map[string]any{"is_active": active, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Delete(&User{}, "id = ?", id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		// Role dicabut agar user yang sudah dihapus tidak menahan penghapusan role.
		return tx.Where("user_id = ?", id).Delete(&UserRole{}).Error
	})
}

func (r *gormRepository) RolesOf(ctx context.Context, userIDs []uuid.UUID) ([]UserRole, error) {
	roles := []UserRole{}
	if len(userIDs) == 0 {
		return roles, nil
	}
	err := r.conn(ctx).Where("user_id IN ?", userIDs).
		Order("is_default DESC").Order("created_at").Find(&roles).Error
	return roles, err
}

func (r *gormRepository) CountBySchool(ctx context.Context, schoolID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&User{}).Where("school_id = ?", schoolID).Count(&n).Error
	return n, err
}

func (r *gormRepository) CountActiveUsersWithRole(ctx context.Context, roleID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&User{}).
		Where("is_active").
		Where("EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = users.id AND ur.role_id = ?)", roleID).
		Count(&n).Error
	return n, err
}

func (r *gormRepository) ActiveWithRole(ctx context.Context, schoolID, roleID uuid.UUID) ([]TeacherOption, error) {
	out := []TeacherOption{}
	err := r.conn(ctx).Model(&User{}).Select("id", "name", "username").
		Where("school_id = ? AND is_active", schoolID).
		Where("EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = users.id AND ur.role_id = ?)", roleID).
		Order("name").Order("id").Scan(&out).Error
	return out, err
}

func insertRoles(tx *gorm.DB, userID uuid.UUID, roles []UserRole) error {
	if len(roles) == 0 {
		return nil
	}
	now := time.Now()
	for i := range roles {
		roles[i].UserID = userID
		roles[i].CreatedAt = now
	}
	return tx.Create(&roles).Error
}

// scopeSchool membatasi query ke sekolah tertentu, atau ke user platform bila schoolID nil.
func scopeSchool(q *gorm.DB, schoolID *uuid.UUID) *gorm.DB {
	if schoolID == nil {
		return q.Where("school_id IS NULL")
	}
	return q.Where("school_id = ?", *schoolID)
}

func count(q *gorm.DB, excludeID uuid.UUID) (bool, error) {
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func one(u *User, err error) (*User, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}
