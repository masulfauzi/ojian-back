package role

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)

// SchoolChecker adalah kebutuhan modul role terhadap data sekolah (disambungkan di modules.go).
type SchoolChecker interface {
	SchoolExists(ctx context.Context, id uuid.UUID) (bool, error)
}

// Service berisi logika bisnis role dan pengaturan hak akses. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo    Repository
	access  *AccessService
	schools SchoolChecker
	audit   audit.Recorder
	tx      Transactor
}

func NewService(repo Repository, access *AccessService, schools SchoolChecker) *Service {
	return &Service{repo: repo, access: access, schools: schools}
}

// List: user platform melihat semua role (atau role sistem + sekolah tertentu bila difilter);
// user sekolah melihat role sistem (tanpa super_admin) + role kustom sekolahnya.
func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]RoleResponse, pagination.Meta, error) {
	p := pagination.New(q.Page, q.Limit)
	f := ListFilter{Search: strings.TrimSpace(q.Search), Offset: p.Offset(), Limit: p.Limit}
	if actor.IsPlatform() {
		f.SchoolID = q.SchoolID
		f.AllSchools = q.SchoolID == nil
	} else {
		f.SchoolID = actor.SchoolID
		f.ExcludeCodes = []string{identity.RoleSuperAdmin}
	}
	roles, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items := make([]RoleResponse, 0, len(roles))
	for i := range roles {
		items = append(items, toResponse(&roles[i]))
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) GetByID(ctx context.Context, actor identity.Identity, id uuid.UUID) (*RoleResponse, error) {
	r, err := s.findVisible(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	res := toResponse(r)
	return &res, nil
}

// Create membuat role kustom milik sebuah sekolah. Role sistem hanya dibuat lewat migrasi.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req RoleRequest) (*RoleResponse, error) {
	schoolID := actor.SchoolID
	if actor.IsPlatform() {
		if req.SchoolID == nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "wajib diisi untuk role kustom"}})
		}
		exists, err := s.schools.SchoolExists(ctx, *req.SchoolID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !exists {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "sekolah tidak ditemukan"}})
		}
		schoolID = req.SchoolID
	} else if req.SchoolID != nil && *req.SchoolID != *actor.SchoolID {
		return nil, apperror.Forbidden("Anda hanya dapat membuat role untuk sekolah Anda sendiri")
	}

	r := &Role{SchoolID: schoolID, IsActive: true}
	if err := s.apply(ctx, r, req); err != nil {
		return nil, err
	}
	err := s.atomic(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, r); err != nil {
			return err
		}
		return s.record(ctx, r, "role.create", roleSnapshot(r))
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(r)
	return &res, nil
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, id uuid.UUID, req RoleRequest) (*RoleResponse, error) {
	r, err := s.findManageable(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if r.IsSystem && normalizeCode(req.Code) != r.Code {
		return nil, apperror.BadRequest("Kode role sistem tidak dapat diubah")
	}
	if r.Code == identity.RoleSuperAdmin && req.IsActive != nil && !*req.IsActive {
		return nil, apperror.BadRequest("Role super_admin tidak dapat dinonaktifkan")
	}
	before := roleSnapshot(r)
	if err := s.apply(ctx, r, req); err != nil {
		return nil, err
	}
	if req.IsActive != nil {
		r.IsActive = *req.IsActive
	}
	err = s.atomic(ctx, func(ctx context.Context) error {
		if err := s.repo.Update(ctx, r); err != nil {
			return err
		}
		return s.record(ctx, r, "role.update", audit.Diff(before, roleSnapshot(r)))
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	s.access.InvalidateRole(r.ID)
	res := toResponse(r)
	return &res, nil
}

// Delete menghapus permanen. Role sistem dan role yang masih dipakai user ditolak.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	r, err := s.findManageable(ctx, actor, id)
	if err != nil {
		return err
	}
	if r.IsSystem {
		return apperror.BadRequest("Role sistem tidak dapat dihapus")
	}
	err = s.atomic(ctx, func(ctx context.Context) error {
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, r, "role.delete", roleSnapshot(r))
	})
	if err != nil {
		return mapRepoError(err)
	}
	s.access.InvalidateRole(id)
	return nil
}

// Matrix mengembalikan semua halaman aktif beserta hak role tersebut (query 6.3).
func (s *Service) Matrix(ctx context.Context, actor identity.Identity, id uuid.UUID) ([]MatrixItem, error) {
	if _, err := s.findVisible(ctx, actor, id); err != nil {
		return nil, err
	}
	rows, err := s.repo.Matrix(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	items := make([]MatrixItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, MatrixItem{
			MenuID: row.MenuID, Code: row.Code, Name: row.Name, ParentID: row.ParentID, SortOrder: row.SortOrder,
			Permission: Permission{CanView: row.CanView, CanCreate: row.CanCreate, CanUpdate: row.CanUpdate, CanDelete: row.CanDelete},
		})
	}
	return items, nil
}

// UpdateMatrix menyimpan matriks hak akses (replace all dalam satu transaksi).
// Pemberi hanya boleh memberi hak yang dimiliki role aktifnya sendiri.
func (s *Service) UpdateMatrix(ctx context.Context, actor identity.Identity, id uuid.UUID, req UpdateMatrixRequest) ([]MatrixItem, error) {
	r, err := s.findManageable(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if r.Code == identity.RoleSuperAdmin && r.SchoolID == nil {
		return nil, apperror.BadRequest("Hak akses super_admin selalu penuh dan tidak dapat diubah")
	}

	pages, err := s.repo.Matrix(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	pageCodes := make(map[uuid.UUID]string, len(pages))
	for _, p := range pages {
		pageCodes[p.MenuID] = p.Code
	}
	granter, err := s.access.Permissions(ctx, actor.RoleID)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	rows := make([]RoleMenu, 0, len(req.Items))
	seen := map[uuid.UUID]bool{}
	for i, it := range req.Items {
		code, ok := pageCodes[it.MenuID]
		if !ok {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field:   fieldName(i),
				Message: "menu tidak ditemukan, tidak aktif, atau bertipe group",
			}})
		}
		if seen[it.MenuID] {
			return nil, apperror.Validation([]apperror.FieldError{{Field: fieldName(i), Message: "menu muncul lebih dari sekali"}})
		}
		seen[it.MenuID] = true
		if !it.hasAny() {
			continue
		}
		if (it.CanCreate || it.CanUpdate || it.CanDelete) && !it.CanView {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field:   fieldName(i),
				Message: "can_view wajib true bila can_create, can_update, atau can_delete true",
			}})
		}
		if !granter[code].covers(it.Permission) {
			return nil, apperror.Forbidden("Anda tidak dapat memberi hak akses yang tidak Anda miliki pada menu " + code)
		}
		rows = append(rows, RoleMenu{
			MenuID: it.MenuID, CanView: it.CanView, CanCreate: it.CanCreate,
			CanUpdate: it.CanUpdate, CanDelete: it.CanDelete,
		})
	}

	change := audit.Diff(currentMatrix(pages), newMatrix(rows, pageCodes))
	err = s.atomic(ctx, func(ctx context.Context) error {
		if err := s.repo.ReplaceMatrix(ctx, id, rows); err != nil {
			return err
		}
		if change.Empty() {
			return nil
		}
		return s.record(ctx, r, "role.permissions_update", change)
	})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	s.access.InvalidateRole(id)
	return s.Matrix(ctx, actor, id)
}

// findVisible: role sistem terlihat oleh semua (kecuali super_admin bagi user sekolah),
// role kustom hanya oleh sekolahnya dan user platform.
func (s *Service) findVisible(ctx context.Context, actor identity.Identity, id uuid.UUID) (*Role, error) {
	r, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if r.SchoolID == nil {
		if r.Code == identity.RoleSuperAdmin && !actor.IsPlatform() {
			return nil, apperror.NotFound("Role tidak ditemukan")
		}
		return r, nil
	}
	if !actor.CanAccessSchool(r.SchoolID) {
		return nil, apperror.NotFound("Role tidak ditemukan")
	}
	return r, nil
}

// findManageable: role sistem hanya dapat diubah oleh user platform karena dipakai semua sekolah.
func (s *Service) findManageable(ctx context.Context, actor identity.Identity, id uuid.UUID) (*Role, error) {
	r, err := s.findVisible(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if r.SchoolID == nil && !actor.IsPlatform() {
		return nil, apperror.Forbidden("Role sistem hanya dapat diubah oleh pengguna platform")
	}
	return r, nil
}

func (s *Service) apply(ctx context.Context, r *Role, req RoleRequest) error {
	code := normalizeCode(req.Code)
	if !codePattern.MatchString(code) {
		return apperror.Validation([]apperror.FieldError{
			{Field: "code", Message: "harus diawali huruf kecil, lalu huruf kecil, angka, atau garis bawah (2-50 karakter)"},
		})
	}
	if !r.IsSystem && slices.Contains(identity.SystemRoleCodes, code) {
		return apperror.Conflict("Kode role tidak boleh sama dengan kode role sistem")
	}
	if code != r.Code {
		exists, err := s.repo.CodeExists(ctx, r.SchoolID, code, r.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Kode role sudah digunakan")
		}
	}
	r.Code = code
	r.Name = strings.TrimSpace(req.Name)
	if d := strings.TrimSpace(req.Description); d != "" {
		r.Description = &d
	} else {
		r.Description = nil
	}
	return nil
}

func normalizeCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

func fieldName(i int) string {
	return "items[" + strconv.Itoa(i) + "].menu_id"
}

func mapRepoError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Role tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Kode role sudah digunakan")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Role masih dipakai oleh pengguna, cabut role dari pengguna terlebih dahulu")
	default:
		return apperror.Internal(err)
	}
}
