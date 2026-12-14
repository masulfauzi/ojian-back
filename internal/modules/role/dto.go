package role

import (
	"time"

	"github.com/google/uuid"
)

// RoleRequest dipakai untuk create dan update (PUT).
type RoleRequest struct {
	// SchoolID wajib untuk pengguna platform saat membuat role kustom; untuk admin sekolah
	// selalu diisi otomatis dengan sekolahnya. Diabaikan saat update.
	SchoolID    *uuid.UUID `json:"school_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code        string     `json:"code" validate:"required,min=2,max=50" example:"wali_kelas"`
	Name        string     `json:"name" validate:"required,min=2,max=100" example:"Wali Kelas"`
	Description string     `json:"description" validate:"omitempty,max=1000" example:"Guru yang menjadi wali kelas"`
	// IsActive hanya dipakai saat update; saat create role selalu aktif.
	IsActive *bool `json:"is_active" example:"true"`
}

type ListQuery struct {
	Page     int
	Limit    int
	Search   string
	SchoolID *uuid.UUID
}

type RoleResponse struct {
	ID          uuid.UUID  `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID    *uuid.UUID `json:"school_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code        string     `json:"code" example:"wali_kelas"`
	Name        string     `json:"name" example:"Wali Kelas"`
	Description *string    `json:"description" example:"Guru yang menjadi wali kelas"`
	IsSystem    bool       `json:"is_system" example:"false"`
	IsActive    bool       `json:"is_active" example:"true"`
	CreatedAt   time.Time  `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt   time.Time  `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

func toResponse(r *Role) RoleResponse {
	return RoleResponse{
		ID:          r.ID,
		SchoolID:    r.SchoolID,
		Code:        r.Code,
		Name:        r.Name,
		Description: r.Description,
		IsSystem:    r.IsSystem,
		IsActive:    r.IsActive,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

// Permission adalah hak akses pada satu menu.
type Permission struct {
	CanView   bool `json:"can_view" example:"true"`
	CanCreate bool `json:"can_create" example:"true"`
	CanUpdate bool `json:"can_update" example:"false"`
	CanDelete bool `json:"can_delete" example:"false"`
}

func (p Permission) hasAny() bool { return p.CanView || p.CanCreate || p.CanUpdate || p.CanDelete }

// covers bernilai true bila p memiliki semua hak yang ada di other.
func (p Permission) covers(other Permission) bool {
	return (p.CanView || !other.CanView) && (p.CanCreate || !other.CanCreate) &&
		(p.CanUpdate || !other.CanUpdate) && (p.CanDelete || !other.CanDelete)
}

// MatrixItem adalah satu baris matriks hak akses (satu halaman).
type MatrixItem struct {
	MenuID    uuid.UUID  `json:"menu_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string     `json:"code" example:"users"`
	Name      string     `json:"name" example:"Pengguna"`
	ParentID  *uuid.UUID `json:"parent_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SortOrder int        `json:"sort_order" example:"20"`
	Permission
}

type MatrixItemRequest struct {
	MenuID uuid.UUID `json:"menu_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Permission
}

// UpdateMatrixRequest menggantikan seluruh hak akses role (replace all).
type UpdateMatrixRequest struct {
	Items []MatrixItemRequest `json:"items" validate:"dive"`
}

// SidebarMenu adalah node pohon menu sidebar untuk role aktif.
type SidebarMenu struct {
	ID        uuid.UUID     `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ParentID  *uuid.UUID    `json:"parent_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string        `json:"code" example:"users"`
	Name      string        `json:"name" example:"Pengguna"`
	Type      string        `json:"type" example:"page"`
	Path      *string       `json:"path" example:"/users"`
	Icon      *string       `json:"icon" example:"pi pi-users"`
	SortOrder int           `json:"sort_order" example:"20"`
	Product   string        `json:"product" enums:"core,admin,learning,exam" example:"core"`
	Children  []SidebarMenu `json:"children,omitempty"`
}

// RoleInfo adalah ringkasan role yang di-cache untuk validasi role aktif.
type RoleInfo struct {
	ID       uuid.UUID
	SchoolID *uuid.UUID
	Code     string
	Name     string
	IsSystem bool
	IsActive bool
}

func toInfo(r *Role) RoleInfo {
	return RoleInfo{ID: r.ID, SchoolID: r.SchoolID, Code: r.Code, Name: r.Name, IsSystem: r.IsSystem, IsActive: r.IsActive}
}
