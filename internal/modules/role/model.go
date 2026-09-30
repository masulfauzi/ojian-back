package role

import (
	"time"

	"github.com/google/uuid"
)

// Role adalah entity GORM untuk tabel roles. SchoolID nil berarti role sistem.
type Role struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey"`
	SchoolID    *uuid.UUID `gorm:"type:uuid"`
	Code        string
	Name        string
	Description *string
	IsSystem    bool
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Role) TableName() string { return "roles" }

// RoleMenu adalah entity GORM untuk tabel role_menus (hak akses role pada satu menu).
type RoleMenu struct {
	RoleID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	MenuID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	CanView   bool
	CanCreate bool
	CanUpdate bool
	CanDelete bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (RoleMenu) TableName() string { return "role_menus" }
