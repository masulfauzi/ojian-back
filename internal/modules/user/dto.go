package user

import (
	"time"

	"github.com/google/uuid"
)

type CreateUserRequest struct {
	// SchoolID: nil = pengguna platform (hanya untuk super_admin). Admin sekolah selalu
	// membuat user di sekolahnya sendiri.
	SchoolID *uuid.UUID `json:"school_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name     string     `json:"name" validate:"required,min=2,max=150" example:"Budi Santoso"`
	// Username unik global. Siswa wajib memakai NISN 10 digit; guru boleh NIP atau nama login lain.
	Username string `json:"username" validate:"required,min=3,max=50" example:"0012345678"`
	// Email unik global; wajib untuk admin (super_admin, school_admin) karena admin login dengan email.
	Email     string      `json:"email" validate:"omitempty,email,max=255" example:"budi@example.com"`
	Password  string      `json:"password" validate:"required,password" example:"rahasia123"`
	Phone     string      `json:"phone" validate:"omitempty,max=30" example:"081234567890"`
	AvatarURL string      `json:"avatar_url" validate:"omitempty,url,max=2000" example:"https://example.com/avatar.png"`
	RoleIDs   []uuid.UUID `json:"role_ids" validate:"required,min=1" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// DefaultRoleID opsional; bila kosong role pertama menjadi default.
	DefaultRoleID *uuid.UUID `json:"default_role_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// RegisterAdminInput adalah data admin sekolah dari pendaftaran mandiri sekolah.
type RegisterAdminInput struct {
	Name     string
	Username string
	Email    string
	Phone    string
	Password string
}

// StudentAccountInput adalah data akun siswa yang dikelola modul student. Username = NISN.
type StudentAccountInput struct {
	Name     string
	NISN     string
	Email    string
	Password string
}

// UpdateUserRequest dipakai oleh PUT sehingga field wajib selalu dikirim.
type UpdateUserRequest struct {
	SchoolID      *uuid.UUID  `json:"school_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name          string      `json:"name" validate:"required,min=2,max=150" example:"Budi Santoso"`
	Username      string      `json:"username" validate:"required,min=3,max=50" example:"0012345678"`
	Email         string      `json:"email" validate:"omitempty,email,max=255" example:"budi@example.com"`
	Phone         string      `json:"phone" validate:"omitempty,max=30" example:"081234567890"`
	AvatarURL     string      `json:"avatar_url" validate:"omitempty,url,max=2000" example:"https://example.com/avatar.png"`
	IsActive      *bool       `json:"is_active" validate:"required" example:"true"`
	RoleIDs       []uuid.UUID `json:"role_ids" validate:"required,min=1" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	DefaultRoleID *uuid.UUID  `json:"default_role_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// ListQuery adalah parameter list yang sudah dinormalisasi oleh handler.
type ListQuery struct {
	Page     int
	Limit    int
	Search   string
	SchoolID *uuid.UUID
	RoleID   *uuid.UUID
	IsActive *bool
}

// TeacherOption adalah pilihan guru untuk form dan filter; sengaja tanpa email, telepon, dan role.
type TeacherOption struct {
	ID       uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name     string    `json:"name" example:"Budi Santoso"`
	Username string    `json:"username" example:"198501012010012001"`
}

type UserRoleResponse struct {
	ID        uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string    `json:"code" example:"student"`
	Name      string    `json:"name" example:"Siswa"`
	IsDefault bool      `json:"is_default" example:"true"`
}

type UserResponse struct {
	ID                 uuid.UUID          `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID           *uuid.UUID         `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name               string             `json:"name" example:"Budi Santoso"`
	Username           string             `json:"username" example:"0012345678"`
	Email              *string            `json:"email" example:"budi@example.com"`
	Phone              *string            `json:"phone" example:"081234567890"`
	AvatarURL          *string            `json:"avatar_url" example:"https://example.com/avatar.png"`
	IsActive           bool               `json:"is_active" example:"true"`
	MustChangePassword bool               `json:"must_change_password" example:"true"`
	LastLoginAt        *time.Time         `json:"last_login_at" example:"2025-01-15T08:00:00Z"`
	CreatedAt          time.Time          `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt          time.Time          `json:"updated_at" example:"2025-01-15T08:00:00Z"`
	Roles              []UserRoleResponse `json:"roles"`
}

func toResponse(u *User, roles []UserRoleResponse) UserResponse {
	if roles == nil {
		roles = []UserRoleResponse{}
	}
	return UserResponse{
		ID:                 u.ID,
		SchoolID:           u.SchoolID,
		Name:               u.Name,
		Username:           u.Username,
		Email:              u.Email,
		Phone:              u.Phone,
		AvatarURL:          u.AvatarURL,
		IsActive:           u.IsActive,
		MustChangePassword: u.MustChangePassword,
		LastLoginAt:        u.LastLoginAt,
		CreatedAt:          u.CreatedAt,
		UpdatedAt:          u.UpdatedAt,
		Roles:              roles,
	}
}
