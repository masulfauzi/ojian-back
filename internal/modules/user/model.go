package user

import (
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	RoleAdmin   = "admin"
	RoleTeacher = "teacher"
	RoleStudent = "student"
)

// User adalah entity GORM untuk tabel users. Jangan pernah dikirim langsung sebagai response;
// gunakan DTO (lihat dto.go).
type User struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	Name         string
	Email        string
	PasswordHash string `json:"-"`
	Role         string
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    gorm.DeletedAt
}

func (User) TableName() string { return "users" }

// IsValidRole memeriksa apakah role dikenal aplikasi.
func IsValidRole(role string) bool {
	return slices.Contains([]string{RoleAdmin, RoleTeacher, RoleStudent}, role)
}
