package user

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// User adalah entity GORM untuk tabel users. SchoolID nil berarti pengguna level platform.
// Jangan pernah dikirim langsung sebagai response; gunakan DTO (lihat dto.go).
type User struct {
	ID                 uuid.UUID  `gorm:"type:uuid;primaryKey"`
	SchoolID           *uuid.UUID `gorm:"type:uuid"`
	Name               string
	Username           string
	Email              *string
	PasswordHash       string `json:"-"`
	Phone              *string
	AvatarURL          *string `gorm:"column:avatar_url"`
	IsActive           bool
	MustChangePassword bool
	LastLoginAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	DeletedAt          gorm.DeletedAt
}

func (User) TableName() string { return "users" }

// UserRole adalah entity GORM untuk tabel user_roles.
type UserRole struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	RoleID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	IsDefault bool
	CreatedAt time.Time
}

func (UserRole) TableName() string { return "user_roles" }
