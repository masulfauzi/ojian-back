package menu

import (
	"time"

	"github.com/google/uuid"
)

// MenuRequest dipakai untuk create dan update (PUT).
type MenuRequest struct {
	ParentID  *uuid.UUID `json:"parent_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string     `json:"code" validate:"required,min=2,max=50" example:"question_bank"`
	Name      string     `json:"name" validate:"required,min=2,max=100" example:"Bank Soal"`
	Type      string     `json:"type" validate:"required,oneof=group page" example:"page"`
	Path      string     `json:"path" validate:"omitempty,max=255" example:"/question-bank"`
	Icon      string     `json:"icon" validate:"omitempty,max=50" example:"pi pi-book"`
	SortOrder int        `json:"sort_order" validate:"min=0" example:"10"`
	// Product: core|admin|learning|exam. Kosong = core saat create, tidak berubah saat update.
	Product string `json:"product" validate:"omitempty,oneof=core admin learning exam" example:"exam"`
	// IsActive hanya dipakai saat update; saat create menu selalu aktif.
	IsActive *bool `json:"is_active" example:"true"`
}

type ReorderItem struct {
	ID        uuid.UUID  `json:"id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ParentID  *uuid.UUID `json:"parent_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SortOrder int        `json:"sort_order" validate:"min=0" example:"10"`
}

type ReorderRequest struct {
	Items []ReorderItem `json:"items" validate:"required,min=1,dive"`
}

type MenuResponse struct {
	ID        uuid.UUID      `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ParentID  *uuid.UUID     `json:"parent_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string         `json:"code" example:"users"`
	Name      string         `json:"name" example:"Pengguna"`
	Type      string         `json:"type" example:"page"`
	Path      *string        `json:"path" example:"/users"`
	Icon      *string        `json:"icon" example:"pi pi-users"`
	SortOrder int            `json:"sort_order" example:"20"`
	IsActive  bool           `json:"is_active" example:"true"`
	IsSystem  bool           `json:"is_system" example:"true"`
	Product   string         `json:"product" enums:"core,admin,learning,exam" example:"core"`
	CreatedAt time.Time      `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt time.Time      `json:"updated_at" example:"2025-01-15T08:00:00Z"`
	Children  []MenuResponse `json:"children,omitempty"`
}

func toResponse(m *Menu) MenuResponse {
	return MenuResponse{
		ID:        m.ID,
		ParentID:  m.ParentID,
		Code:      m.Code,
		Name:      m.Name,
		Type:      m.Type,
		Path:      m.Path,
		Icon:      m.Icon,
		SortOrder: m.SortOrder,
		IsActive:  m.IsActive,
		IsSystem:  m.IsSystem,
		Product:   m.Product,
		CreatedAt: m.CreatedAt,
		UpdatedAt: m.UpdatedAt,
	}
}

// buildTree menyusun daftar menu (sudah terurut) menjadi pohon. Menu yang induknya tidak ada
// di daftar ditempatkan di akar agar tetap terlihat oleh admin.
func buildTree(menus []Menu) []MenuResponse {
	present := make(map[uuid.UUID]bool, len(menus))
	for _, m := range menus {
		present[m.ID] = true
	}
	children := map[uuid.UUID][]Menu{}
	var roots []Menu
	for _, m := range menus {
		if m.ParentID != nil && present[*m.ParentID] {
			children[*m.ParentID] = append(children[*m.ParentID], m)
		} else {
			roots = append(roots, m)
		}
	}
	var build func(items []Menu) []MenuResponse
	build = func(items []Menu) []MenuResponse {
		out := make([]MenuResponse, 0, len(items))
		for i := range items {
			res := toResponse(&items[i])
			if kids := children[items[i].ID]; len(kids) > 0 {
				res.Children = build(kids)
			}
			out = append(out, res)
		}
		return out
	}
	return build(roots)
}
