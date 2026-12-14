package role

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/cache"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
)

// AccessTTL adalah umur cache hak akses dan info role. Perubahan data tetap langsung berlaku
// karena cache role terkait dihapus saat data berubah; TTL hanya jaring pengaman.
const AccessTTL = time.Minute

// AccessService menyediakan hak akses dan menu sidebar per role, dengan cache per role_id.
// Memenuhi middleware.PermissionChecker.
type AccessService struct {
	repo  Repository
	perms *cache.Cache[uuid.UUID, map[string]Permission]
	infos *cache.Cache[uuid.UUID, RoleInfo]
}

func NewAccessService(repo Repository) *AccessService {
	return &AccessService{
		repo:  repo,
		perms: cache.New[uuid.UUID, map[string]Permission](AccessTTL),
		infos: cache.New[uuid.UUID, RoleInfo](AccessTTL),
	}
}

// RoleInfo mengembalikan ringkasan role (dengan cache). Mengembalikan ErrNotFound bila tidak ada.
func (a *AccessService) RoleInfo(ctx context.Context, roleID uuid.UUID) (RoleInfo, error) {
	if info, ok := a.infos.Get(roleID); ok {
		return info, nil
	}
	r, err := a.repo.FindByID(ctx, roleID)
	if err != nil {
		return RoleInfo{}, err
	}
	info := toInfo(r)
	a.infos.Set(roleID, info)
	return info, nil
}

// Permissions mengembalikan hak akses role per kode menu. Role nonaktif tidak punya hak apa pun.
func (a *AccessService) Permissions(ctx context.Context, roleID uuid.UUID) (map[string]Permission, error) {
	if p, ok := a.perms.Get(roleID); ok {
		return p, nil
	}
	rows, err := a.repo.Permissions(ctx, roleID)
	if err != nil {
		return nil, err
	}
	perms := make(map[string]Permission, len(rows))
	for _, row := range rows {
		perms[row.Code] = Permission{
			CanView:   row.CanView,
			CanCreate: row.CanCreate,
			CanUpdate: row.CanUpdate,
			CanDelete: row.CanDelete,
		}
	}
	a.perms.Set(roleID, perms)
	return perms, nil
}

// HasPermission memenuhi middleware.PermissionChecker.
func (a *AccessService) HasPermission(ctx context.Context, roleID uuid.UUID, menuCode string, action middleware.Action) (bool, error) {
	perms, err := a.Permissions(ctx, roleID)
	if err != nil {
		return false, err
	}
	p, ok := perms[menuCode]
	if !ok {
		return false, nil
	}
	switch action {
	case middleware.ActionView:
		return p.CanView, nil
	case middleware.ActionCreate:
		return p.CanCreate, nil
	case middleware.ActionUpdate:
		return p.CanUpdate, nil
	case middleware.ActionDelete:
		return p.CanDelete, nil
	default:
		return false, nil
	}
}

// MenuTree mengembalikan pohon menu sidebar untuk role. Menu anak yang induknya tidak
// terlihat (mis. nonaktif) ikut disembunyikan.
func (a *AccessService) MenuTree(ctx context.Context, roleID uuid.UUID) ([]SidebarMenu, error) {
	rows, err := a.repo.Sidebar(ctx, roleID)
	if err != nil {
		return nil, err
	}
	present := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		present[r.ID] = true
	}
	children := map[uuid.UUID][]SidebarRow{}
	var roots []SidebarRow
	for _, r := range rows {
		switch {
		case r.ParentID == nil:
			roots = append(roots, r)
		case present[*r.ParentID]:
			children[*r.ParentID] = append(children[*r.ParentID], r)
		}
	}
	var build func(items []SidebarRow) []SidebarMenu
	build = func(items []SidebarRow) []SidebarMenu {
		out := make([]SidebarMenu, 0, len(items))
		for _, r := range items {
			node := SidebarMenu{
				ID: r.ID, ParentID: r.ParentID, Code: r.Code, Name: r.Name,
				Type: r.Type, Path: r.Path, Icon: r.Icon, SortOrder: r.SortOrder, Product: r.Product,
			}
			if kids := children[r.ID]; len(kids) > 0 {
				node.Children = build(kids)
			}
			// Grup tanpa anak yang terlihat tidak ditampilkan.
			if node.Type == "group" && len(node.Children) == 0 {
				continue
			}
			out = append(out, node)
		}
		return out
	}
	return build(roots), nil
}

// CountRoleMenus dipakai modul menu (grup tidak boleh diberi hak akses).
func (a *AccessService) CountRoleMenus(ctx context.Context, menuID uuid.UUID) (int64, error) {
	return a.repo.CountRoleMenusByMenu(ctx, menuID)
}

// GrantSuperAdmin memberi akses penuh super_admin pada halaman baru agar selalu bisa dikelola.
func (a *AccessService) GrantSuperAdmin(ctx context.Context, menuID uuid.UUID) error {
	if err := a.repo.GrantFull(ctx, identity.RoleSuperAdmin, menuID); err != nil {
		return err
	}
	a.InvalidateAll()
	return nil
}

// InvalidateRole menghapus cache satu role (dipanggil saat role atau role_menus-nya berubah).
func (a *AccessService) InvalidateRole(roleID uuid.UUID) {
	a.perms.Delete(roleID)
	a.infos.Delete(roleID)
}

// InvalidateAll menghapus seluruh cache (dipanggil saat menu berubah).
func (a *AccessService) InvalidateAll() {
	a.perms.Clear()
	a.infos.Clear()
}

// IsNotFound membantu adapter di luar modul mengenali role yang tidak ada.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
