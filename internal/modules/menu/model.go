package menu

import (
	"time"

	"github.com/google/uuid"
)

const (
	TypeGroup = "group"
	TypePage  = "page"

	// MaxDepth adalah kedalaman maksimal pohon menu (grup → halaman).
	MaxDepth = 2
)

// Menu adalah entity GORM untuk tabel menus. Menu bersifat global (tidak per sekolah).
type Menu struct {
	ID        uuid.UUID  `gorm:"type:uuid;primaryKey"`
	ParentID  *uuid.UUID `gorm:"type:uuid"`
	Code      string
	Name      string
	Type      string
	Path      *string
	Icon      *string
	SortOrder int
	IsActive  bool
	IsSystem  bool
	// Product: produk SaaS pemilik menu (internal/shared/product).
	Product   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Menu) TableName() string { return "menus" }
