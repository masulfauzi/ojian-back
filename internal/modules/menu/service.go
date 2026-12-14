package menu

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{1,49}$`)

// AccessManager adalah kebutuhan modul menu terhadap hak akses role (disambungkan di modules.go).
type AccessManager interface {
	// CountRoleMenus menghitung baris role_menus yang memakai menu ini.
	CountRoleMenus(ctx context.Context, menuID uuid.UUID) (int64, error)
	// GrantSuperAdmin memberi super_admin akses penuh pada halaman baru.
	GrantSuperAdmin(ctx context.Context, menuID uuid.UUID) error
	// InvalidateAll menghapus seluruh cache hak akses (menu memengaruhi semua role).
	InvalidateAll()
}

// Service berisi logika bisnis menu. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo   Repository
	access AccessManager
}

func NewService(repo Repository, access AccessManager) *Service {
	return &Service{repo: repo, access: access}
}

// Tree mengembalikan seluruh menu (termasuk yang nonaktif) dalam bentuk pohon.
func (s *Service) Tree(ctx context.Context) ([]MenuResponse, error) {
	menus, err := s.repo.FindAll(ctx)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return buildTree(menus), nil
}

func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (*MenuResponse, error) {
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(m)
	return &res, nil
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req MenuRequest) (*MenuResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	m := &Menu{ID: uuid.New(), IsActive: true}
	if err := s.apply(ctx, m, req, true); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, m); err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.grantSuperAdmin(ctx, m); err != nil {
		return nil, err
	}
	s.access.InvalidateAll()
	res := toResponse(m)
	return &res, nil
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, id uuid.UUID, req MenuRequest) (*MenuResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if m.IsSystem && normalizeCode(req.Code) != m.Code {
		return nil, apperror.BadRequest("Kode menu sistem tidak dapat diubah")
	}
	if m.Type == TypePage && req.Type == TypeGroup {
		// Grup tidak boleh diberi hak akses langsung.
		count, err := s.access.CountRoleMenus(ctx, m.ID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if count > 0 {
			return nil, apperror.Conflict("Menu masih dipakai di hak akses role; cabut hak aksesnya sebelum mengubah menjadi grup")
		}
	}
	if err := s.apply(ctx, m, req, false); err != nil {
		return nil, err
	}
	if req.IsActive != nil {
		m.IsActive = *req.IsActive
	}
	if err := s.repo.Update(ctx, m); err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.grantSuperAdmin(ctx, m); err != nil {
		return nil, err
	}
	s.access.InvalidateAll()
	res := toResponse(m)
	return &res, nil
}

// Delete menghapus permanen. Menu sistem dan menu yang masih punya anak ditolak.
// Baris role_menus terkait ikut terhapus (ON DELETE CASCADE).
func (s *Service) Delete(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	if err := requirePlatform(actor); err != nil {
		return err
	}
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return mapRepoError(err)
	}
	if m.IsSystem {
		return apperror.BadRequest("Menu sistem tidak dapat dihapus")
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapRepoError(err)
	}
	s.access.InvalidateAll()
	return nil
}

// Reorder mengubah induk dan urutan beberapa menu sekaligus. Seluruh struktur hasil akhir
// divalidasi sebelum disimpan.
func (s *Service) Reorder(ctx context.Context, actor identity.Identity, req ReorderRequest) error {
	if err := requirePlatform(actor); err != nil {
		return err
	}
	menus, err := s.repo.FindAll(ctx)
	if err != nil {
		return apperror.Internal(err)
	}
	byID := make(map[uuid.UUID]*Menu, len(menus))
	for i := range menus {
		byID[menus[i].ID] = &menus[i]
	}
	seen := map[uuid.UUID]bool{}
	for _, it := range req.Items {
		m, ok := byID[it.ID]
		if !ok {
			return apperror.NotFound("Menu " + it.ID.String() + " tidak ditemukan")
		}
		if seen[it.ID] {
			return apperror.BadRequest("Menu " + it.ID.String() + " muncul lebih dari sekali")
		}
		seen[it.ID] = true
		m.ParentID = it.ParentID
		m.SortOrder = it.SortOrder
	}
	if err := validateStructure(byID); err != nil {
		return err
	}
	if err := s.repo.Reorder(ctx, req.Items); err != nil {
		return mapRepoError(err)
	}
	s.access.InvalidateAll()
	return nil
}

// apply menormalkan request, mengisi entity, lalu memvalidasi struktur pohon hasil akhirnya.
func (s *Service) apply(ctx context.Context, m *Menu, req MenuRequest, isNew bool) error {
	code := normalizeCode(req.Code)
	if !codePattern.MatchString(code) {
		return apperror.Validation([]apperror.FieldError{
			{Field: "code", Message: "harus diawali huruf kecil, lalu huruf kecil, angka, titik, garis bawah, atau tanda hubung (2-50 karakter)"},
		})
	}
	prod := strings.TrimSpace(req.Product)
	switch {
	case prod == "" && isNew:
		prod = product.Core
	case prod == "":
		prod = m.Product
	case !product.Valid(prod):
		return apperror.Validation([]apperror.FieldError{{Field: "product", Message: "harus salah satu dari core, admin, learning, exam"}})
	}
	path := strings.TrimSpace(req.Path)
	switch req.Type {
	case TypePage:
		if path == "" {
			return apperror.Validation([]apperror.FieldError{{Field: "path", Message: "wajib diisi untuk menu bertipe page"}})
		}
	case TypeGroup:
		path = ""
	}
	if !isNew && m.Type == TypeGroup && req.Type == TypePage {
		count, err := s.repo.CountChildren(ctx, m.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if count > 0 {
			return apperror.Conflict("Grup masih memiliki anak sehingga tidak dapat diubah menjadi page")
		}
	}
	if code != m.Code {
		exists, err := s.repo.CodeExists(ctx, code, m.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Kode menu sudah digunakan")
		}
	}

	m.ParentID = req.ParentID
	m.Code = code
	m.Name = strings.TrimSpace(req.Name)
	m.Type = req.Type
	m.Path = optional(path)
	m.Icon = optional(req.Icon)
	m.SortOrder = req.SortOrder
	m.Product = prod

	all, err := s.repo.FindAll(ctx)
	if err != nil {
		return apperror.Internal(err)
	}
	byID := make(map[uuid.UUID]*Menu, len(all)+1)
	for i := range all {
		byID[all[i].ID] = &all[i]
	}
	byID[m.ID] = m
	return validateStructure(byID)
}

// validateStructure memastikan: induk ada dan bertipe group, tidak ada siklus, dan kedalaman
// pohon tidak melebihi MaxDepth.
func validateStructure(byID map[uuid.UUID]*Menu) error {
	for _, m := range byID {
		if m.ParentID == nil {
			continue
		}
		parent, ok := byID[*m.ParentID]
		if !ok {
			return apperror.Validation([]apperror.FieldError{{Field: "parent_id", Message: "menu induk tidak ditemukan"}})
		}
		if parent.Type != TypeGroup {
			return apperror.Validation([]apperror.FieldError{{Field: "parent_id", Message: "menu induk harus bertipe group"}})
		}
		depth := 1
		visited := map[uuid.UUID]bool{m.ID: true}
		for cur := m; cur.ParentID != nil; {
			if visited[*cur.ParentID] {
				return apperror.Validation([]apperror.FieldError{{Field: "parent_id", Message: "menu induk tidak boleh turunan menu itu sendiri"}})
			}
			visited[*cur.ParentID] = true
			cur = byID[*cur.ParentID]
			if cur == nil {
				break
			}
			depth++
		}
		if depth > MaxDepth {
			return apperror.Validation([]apperror.FieldError{{Field: "parent_id", Message: "kedalaman menu maksimal 2 tingkat"}})
		}
	}
	return nil
}

// grantSuperAdmin memastikan super_admin selalu punya akses penuh ke setiap halaman
// (hak akses super_admin tidak dapat diatur lewat matriks).
func (s *Service) grantSuperAdmin(ctx context.Context, m *Menu) error {
	if m.Type != TypePage {
		return nil
	}
	if err := s.access.GrantSuperAdmin(ctx, m.ID); err != nil {
		return apperror.Internal(err)
	}
	return nil
}

func requirePlatform(actor identity.Identity) error {
	if !actor.IsPlatform() {
		return apperror.Forbidden("Menu hanya dapat dikelola oleh pengguna platform")
	}
	return nil
}

func normalizeCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

func optional(s string) *string {
	v := strings.TrimSpace(s)
	if v == "" {
		return nil
	}
	return &v
}

func mapRepoError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Menu tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Kode menu sudah digunakan")
	case errors.Is(err, ErrHasChildren):
		return apperror.Conflict("Menu masih memiliki anak, pindahkan atau hapus anaknya terlebih dahulu")
	default:
		return apperror.Internal(err)
	}
}
