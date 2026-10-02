package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/USERNAME/exam-api/internal/database"
	"github.com/USERNAME/exam-api/internal/modules/auth"
	"github.com/USERNAME/exam-api/internal/modules/role"
	"github.com/USERNAME/exam-api/internal/modules/school"
	"github.com/USERNAME/exam-api/internal/modules/user"
	"github.com/USERNAME/exam-api/internal/shared/apperror"
)

// Adapter di file ini memenuhi interface kecil yang didefinisikan tiap modul, sehingga modul
// tidak perlu saling import. Setiap adapter hanya menerjemahkan tipe dan sentinel error.

// schoolChecker memenuhi user.SchoolChecker dan role.SchoolChecker.
type schoolChecker struct {
	repo school.Repository
}

func (a schoolChecker) SchoolExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.FindByID(ctx, id)
	if errors.Is(err, school.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// userRoleLookup memenuhi user.RoleLookup.
type userRoleLookup struct {
	repo role.Repository
}

func (a userRoleLookup) FindRoles(ctx context.Context, ids []uuid.UUID) ([]user.RoleRef, error) {
	roles, err := a.repo.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	refs := make([]user.RoleRef, 0, len(roles))
	for _, r := range roles {
		refs = append(refs, user.RoleRef{ID: r.ID, SchoolID: r.SchoolID, Code: r.Code, Name: r.Name, IsActive: r.IsActive})
	}
	return refs, nil
}

func (a userRoleLookup) FindSystemRole(ctx context.Context, code string) (*user.RoleRef, error) {
	r, err := a.repo.FindSystemByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return &user.RoleRef{ID: r.ID, SchoolID: r.SchoolID, Code: r.Code, Name: r.Name, IsActive: r.IsActive}, nil
}

// activeRoleChecker memenuhi middleware.ActiveRoleChecker: role aktif di token harus masih
// dimiliki user aktif (cache keanggotaan di modul user) dan role-nya masih aktif (cache di modul role).
type activeRoleChecker struct {
	users  *user.Service
	access *role.AccessService
}

func (a activeRoleChecker) ActiveRoleCode(ctx context.Context, userID, roleID uuid.UUID) (string, error) {
	notActive := apperror.RoleNotActive("Role aktif sudah tidak berlaku, silakan refresh token")
	has, err := a.users.HasRole(ctx, userID, roleID)
	if err != nil {
		return "", apperror.Internal(err)
	}
	if !has {
		return "", notActive
	}
	info, err := a.access.RoleInfo(ctx, roleID)
	if role.IsNotFound(err) {
		return "", notActive
	}
	if err != nil {
		return "", apperror.Internal(err)
	}
	if !info.IsActive {
		return "", notActive
	}
	return info.Code, nil
}

// authUserFinder memenuhi auth.UserFinder.
type authUserFinder struct {
	users user.Repository
	roles role.Repository
}

func (a authUserFinder) FindByEmail(ctx context.Context, email string) (*auth.Account, error) {
	return toAccount(a.users.FindByEmail(ctx, email))
}

func (a authUserFinder) FindByUsername(ctx context.Context, username string) (*auth.Account, error) {
	return toAccount(a.users.FindByUsername(ctx, username))
}

func (a authUserFinder) FindByID(ctx context.Context, id uuid.UUID) (*auth.Account, error) {
	return toAccount(a.users.FindByID(ctx, id))
}

func (a authUserFinder) Roles(ctx context.Context, userID uuid.UUID) ([]auth.AccountRole, error) {
	rows, err := a.users.RolesOf(ctx, []uuid.UUID{userID})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.RoleID)
	}
	roles, err := a.roles.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]role.Role, len(roles))
	for _, r := range roles {
		byID[r.ID] = r
	}
	out := make([]auth.AccountRole, 0, len(rows))
	for _, row := range rows {
		r, ok := byID[row.RoleID]
		if !ok {
			continue
		}
		out = append(out, auth.AccountRole{ID: r.ID, Code: r.Code, Name: r.Name, IsDefault: row.IsDefault, IsActive: r.IsActive})
	}
	return out, nil
}

func (a authUserFinder) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	err := a.users.UpdatePassword(ctx, id, passwordHash)
	if errors.Is(err, user.ErrNotFound) {
		return auth.ErrUserNotFound
	}
	return err
}

func (a authUserFinder) TouchLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	return a.users.TouchLastLogin(ctx, id, at)
}

func toAccount(u *user.User, err error) (*auth.Account, error) {
	if errors.Is(err, user.ErrNotFound) {
		return nil, auth.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.Account{
		ID:                 u.ID,
		SchoolID:           u.SchoolID,
		Name:               u.Name,
		Username:           u.Username,
		Email:              u.Email,
		PasswordHash:       u.PasswordHash,
		IsActive:           u.IsActive,
		MustChangePassword: u.MustChangePassword,
		LastLoginAt:        u.LastLoginAt,
		CreatedAt:          u.CreatedAt,
	}, nil
}

// authSchoolFinder memenuhi auth.SchoolFinder.
type authSchoolFinder struct {
	repo school.Repository
}

func (a authSchoolFinder) FindByID(ctx context.Context, id uuid.UUID) (*auth.School, error) {
	return toAuthSchool(a.repo.FindByID(ctx, id))
}

func toAuthSchool(s *school.School, err error) (*auth.School, error) {
	if errors.Is(err, school.ErrNotFound) {
		return nil, auth.ErrSchoolNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.School{ID: s.ID, Code: s.Code, Name: s.Name, IsActive: s.IsActive}, nil
}

// authAccessProvider memenuhi auth.AccessProvider.
type authAccessProvider struct {
	access *role.AccessService
}

func (a authAccessProvider) MenuTree(ctx context.Context, roleID uuid.UUID) ([]auth.SidebarMenu, error) {
	menus, err := a.access.MenuTree(ctx, roleID)
	if err != nil {
		return nil, err
	}
	return toSidebar(menus), nil
}

func (a authAccessProvider) Permissions(ctx context.Context, roleID uuid.UUID) (map[string]auth.Permission, error) {
	perms, err := a.access.Permissions(ctx, roleID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]auth.Permission, len(perms))
	for code, p := range perms {
		out[code] = auth.Permission{CanView: p.CanView, CanCreate: p.CanCreate, CanUpdate: p.CanUpdate, CanDelete: p.CanDelete}
	}
	return out, nil
}

func toSidebar(menus []role.SidebarMenu) []auth.SidebarMenu {
	out := make([]auth.SidebarMenu, 0, len(menus))
	for _, m := range menus {
		node := auth.SidebarMenu{
			ID: m.ID, ParentID: m.ParentID, Code: m.Code, Name: m.Name,
			Type: m.Type, Path: m.Path, Icon: m.Icon, SortOrder: m.SortOrder,
		}
		if len(m.Children) > 0 {
			node.Children = toSidebar(m.Children)
		}
		out = append(out, node)
	}
	return out
}

// schoolRegistrar memenuhi auth.SchoolRegistrar: membuat sekolah (modul school) dan admin
// sekolahnya (modul user) dalam satu transaksi, sehingga tidak ada sekolah tanpa admin.
type schoolRegistrar struct {
	tx      database.Transactor
	schools *school.Service
	users   *user.Service
}

func (a schoolRegistrar) NPSNRegistered(ctx context.Context, npsn string) (bool, error) {
	return a.schools.NPSNRegistered(ctx, npsn)
}

func (a schoolRegistrar) RegisterSchool(ctx context.Context, req auth.RegisterSchoolRequest) (uuid.UUID, error) {
	var adminID uuid.UUID
	err := a.tx.Do(ctx, func(ctx context.Context) error {
		sc, err := a.schools.Register(ctx, school.SchoolRequest{
			// Kode sekolah memakai NPSN (unik); bisa diubah super admin kemudian.
			Code:           req.NPSN,
			NPSN:           req.NPSN,
			Name:           req.SchoolName,
			EducationLevel: req.EducationLevel,
			Ownership:      req.Ownership,
			Address:        req.Address,
			City:           req.City,
			Province:       req.Province,
			PostalCode:     req.PostalCode,
			Phone:          req.SchoolPhone,
			Email:          req.SchoolEmail,
		})
		if err != nil {
			return err
		}
		admin, err := a.users.RegisterSchoolAdmin(ctx, sc.ID, user.RegisterAdminInput{
			Name:     req.AdminName,
			Username: req.AdminUsername,
			Email:    req.AdminEmail,
			Phone:    req.AdminPhone,
			Password: req.Password,
		})
		if err != nil {
			return err
		}
		adminID = admin.ID
		return nil
	})
	return adminID, err
}
