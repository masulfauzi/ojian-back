package user

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/cache"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,50}$`)
	// nisnPattern: Nomor Induk Siswa Nasional, 10 digit. Dipakai sebagai username siswa.
	nisnPattern = regexp.MustCompile(`^[0-9]{10}$`)
)

// MembershipTTL adalah umur cache keanggotaan role per user.
const MembershipTTL = time.Minute

// RoleRef adalah data role yang dibutuhkan modul user.
type RoleRef struct {
	ID       uuid.UUID
	SchoolID *uuid.UUID
	Code     string
	Name     string
	IsActive bool
}

// RoleLookup adalah kebutuhan modul user terhadap data role (disambungkan di modules.go).
type RoleLookup interface {
	FindRoles(ctx context.Context, ids []uuid.UUID) ([]RoleRef, error)
	FindSystemRole(ctx context.Context, code string) (*RoleRef, error)
}

// SchoolChecker adalah kebutuhan modul user terhadap data sekolah (disambungkan di modules.go).
type SchoolChecker interface {
	SchoolExists(ctx context.Context, id uuid.UUID) (bool, error)
}

// Service berisi logika bisnis manajemen user. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo       Repository
	roles      RoleLookup
	schools    SchoolChecker
	bcryptCost int
	// memberships: user_id → role_id milik user aktif (kosong bila user nonaktif/terhapus).
	memberships *cache.Cache[uuid.UUID, []uuid.UUID]
	audit       audit.Recorder
	tx          Transactor
}

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// UseAudit memasang pencatat audit perubahan role/status user dan transaksinya (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder, tx Transactor) {
	s.audit = audit.OrNop(rec)
	s.tx = tx
}

// accessSnapshot: role (kode, default ditandai *) dan status aktif user, untuk audit.
func accessSnapshot(roles []UserRole, active bool) map[string]any {
	ids := make([]string, 0, len(roles))
	for _, r := range roles {
		id := r.RoleID.String()
		if r.IsDefault {
			id += "*"
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return map[string]any{"role_ids": ids, "is_active": active}
}

func NewService(repo Repository, roles RoleLookup, schools SchoolChecker, bcryptCost int) *Service {
	return &Service{
		repo:        repo,
		roles:       roles,
		schools:     schools,
		bcryptCost:  bcryptCost,
		memberships: cache.New[uuid.UUID, []uuid.UUID](MembershipTTL),
	}
}

// userInput adalah field bersama request create dan update.
type userInput struct {
	SchoolID      *uuid.UUID
	Name          string
	Username      string
	Email         string
	Phone         string
	AvatarURL     string
	RoleIDs       []uuid.UUID
	DefaultRoleID *uuid.UUID
}

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]UserResponse, pagination.Meta, error) {
	p := pagination.New(q.Page, q.Limit)
	f := ListFilter{
		RoleID:   q.RoleID,
		IsActive: q.IsActive,
		Search:   strings.TrimSpace(q.Search),
		Offset:   p.Offset(),
		Limit:    p.Limit,
	}
	if actor.IsPlatform() {
		f.SchoolID = q.SchoolID
		f.AllSchools = q.SchoolID == nil
	} else {
		f.SchoolID = actor.SchoolID
	}
	users, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items, err := s.toResponses(ctx, users)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	return items, pagination.NewMeta(p, total), nil
}

// TeacherOptions mengembalikan seluruh guru aktif satu sekolah (user aktif dengan role sistem teacher).
// Tanpa paginasi: barisnya kecil dan jumlahnya terbatas pada guru satu sekolah.
func (s *Service) TeacherOptions(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) ([]TeacherOption, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	teacher, err := s.roles.FindSystemRole(ctx, identity.RoleTeacher)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !teacher.IsActive {
		return []TeacherOption{}, nil
	}
	items, err := s.repo.ActiveWithRole(ctx, schoolID, teacher.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return items, nil
}

func (s *Service) GetByID(ctx context.Context, actor identity.Identity, id uuid.UUID) (*UserResponse, error) {
	u, err := s.find(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	return s.toResponse(ctx, u)
}

// Create membuat user beserta role-nya. Akun buatan admin wajib mengganti password saat login.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateUserRequest) (*UserResponse, error) {
	return s.create(ctx, actor, req, true)
}

// RegisterSchoolAdmin membuat admin sekolah dari pendaftaran mandiri sekolah. Aturan validasi
// sama dengan Create (username/email unik, admin wajib email). Password dipilih sendiri sehingga
// tidak wajib diganti. Dipanggil di dalam transaksi registrasi.
func (s *Service) RegisterSchoolAdmin(ctx context.Context, schoolID uuid.UUID, in RegisterAdminInput) (*UserResponse, error) {
	role, err := s.roles.FindSystemRole(ctx, identity.RoleSchoolAdmin)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	// Aktor sistem: admin sekolah dari sekolah yang baru dibuat.
	actor := identity.Identity{SchoolID: &schoolID, RoleID: role.ID, RoleCode: identity.RoleSchoolAdmin}
	return s.create(ctx, actor, CreateUserRequest{
		SchoolID: &schoolID,
		Name:     in.Name,
		Username: in.Username,
		Email:    in.Email,
		Password: in.Password,
		Phone:    in.Phone,
		RoleIDs:  []uuid.UUID{role.ID},
	}, false)
}

// ---- akun siswa (dipanggil modul student lewat adapter; tanpa aturan aktor) ----

// CreateStudentAccount membuat akun siswa: username = NISN, role student sebagai default, dan
// wajib ganti password saat login pertama. Aturan validasi sama dengan Create.
func (s *Service) CreateStudentAccount(ctx context.Context, schoolID uuid.UUID, in StudentAccountInput) (uuid.UUID, error) {
	if err := s.ensureNISNFree(ctx, in.NISN, uuid.Nil); err != nil {
		return uuid.Nil, err
	}
	role, err := s.roles.FindSystemRole(ctx, identity.RoleStudent)
	if err != nil {
		return uuid.Nil, apperror.Internal(err)
	}
	actor := identity.Identity{SchoolID: &schoolID, RoleCode: identity.RoleSchoolAdmin}
	res, err := s.create(ctx, actor, CreateUserRequest{
		SchoolID: &schoolID,
		Name:     in.Name,
		Username: in.NISN,
		Email:    in.Email,
		Password: in.Password,
		RoleIDs:  []uuid.UUID{role.ID},
	}, true)
	if err != nil {
		return uuid.Nil, err
	}
	return res.ID, nil
}

// UpdateStudentAccount menyamakan nama, username (NISN), dan email akun siswa.
func (s *Service) UpdateStudentAccount(ctx context.Context, userID uuid.UUID, in StudentAccountInput) error {
	u, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return mapRepoError(err)
	}
	nisn := strings.TrimSpace(in.NISN)
	if !nisnPattern.MatchString(nisn) {
		return apperror.Validation([]apperror.FieldError{{Field: "nisn", Message: "harus 10 digit angka"}})
	}
	if !strings.EqualFold(nisn, u.Username) {
		if err := s.ensureNISNFree(ctx, nisn, u.ID); err != nil {
			return err
		}
	}
	email := optional(NormalizeEmail(in.Email))
	if email != nil && (u.Email == nil || *email != *u.Email) {
		exists, err := s.repo.EmailExists(ctx, *email, u.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Email sudah digunakan")
		}
	}
	u.Name, u.Username, u.Email = strings.TrimSpace(in.Name), nisn, email
	if err := s.repo.UpdateProfile(ctx, u); err != nil {
		return mapRepoError(err)
	}
	return nil
}

// SetAccountActive mengaktifkan/menonaktifkan akun (dipakai saat status siswa berubah).
func (s *Service) SetAccountActive(ctx context.Context, userID uuid.UUID, active bool) error {
	if err := s.repo.SetActive(ctx, userID, active); err != nil {
		return mapRepoError(err)
	}
	s.memberships.Delete(userID)
	return nil
}

// DeleteAccount melakukan soft delete akun (dipakai saat siswa dihapus).
func (s *Service) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	if err := s.repo.Delete(ctx, userID); err != nil {
		return mapRepoError(err)
	}
	s.memberships.Delete(userID)
	return nil
}

func (s *Service) ensureNISNFree(ctx context.Context, nisn string, excludeID uuid.UUID) error {
	exists, err := s.repo.UsernameExists(ctx, strings.TrimSpace(nisn), excludeID)
	if err != nil {
		return apperror.Internal(err)
	}
	if exists {
		return apperror.Conflict("NISN " + strings.TrimSpace(nisn) + " sudah dipakai akun lain")
	}
	return nil
}

func (s *Service) create(ctx context.Context, actor identity.Identity, req CreateUserRequest, mustChangePassword bool) (*UserResponse, error) {
	in := userInput{
		SchoolID: req.SchoolID, Name: req.Name, Username: req.Username, Email: req.Email,
		Phone: req.Phone, AvatarURL: req.AvatarURL, RoleIDs: req.RoleIDs, DefaultRoleID: req.DefaultRoleID,
	}
	u := &User{IsActive: true, MustChangePassword: mustChangePassword}
	roles, err := s.apply(ctx, actor, u, in, nil)
	if err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), s.bcryptCost)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	u.PasswordHash = string(hash)
	if err := s.repo.CreateWithRoles(ctx, u, roles); err != nil {
		return nil, mapRepoError(err)
	}
	return s.toResponse(ctx, u)
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, id uuid.UUID, req UpdateUserRequest) (*UserResponse, error) {
	u, err := s.find(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.RolesOf(ctx, []uuid.UUID{u.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	active := req.IsActive != nil && *req.IsActive
	if actor.UserID == u.ID && !active {
		return nil, apperror.BadRequest("Anda tidak dapat menonaktifkan akun Anda sendiri")
	}

	in := userInput{
		SchoolID: req.SchoolID, Name: req.Name, Username: req.Username, Email: req.Email,
		Phone: req.Phone, AvatarURL: req.AvatarURL, RoleIDs: req.RoleIDs, DefaultRoleID: req.DefaultRoleID,
	}
	wasActive := u.IsActive
	roles, err := s.apply(ctx, actor, u, in, current)
	if err != nil {
		return nil, err
	}

	// Jangan sampai terkunci: super_admin aktif terakhir tidak boleh kehilangan akses.
	if wasActive {
		keepsSuperAdmin, err := s.hasSuperAdmin(ctx, roleIDs(roles))
		if err != nil {
			return nil, err
		}
		if !keepsSuperAdmin || !active {
			if err := s.ensureNotLastSuperAdmin(ctx, current); err != nil {
				return nil, err
			}
		}
	}

	change := audit.Diff(accessSnapshot(current, wasActive), accessSnapshot(roles, active))
	u.IsActive = active
	err = s.atomic(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdateWithRoles(ctx, u, roles); err != nil {
			return err
		}
		if change.Empty() {
			return nil
		}
		return audit.OrNop(s.audit).Record(ctx, audit.Entry{SchoolID: u.SchoolID, Action: "user.access_update", EntityType: "user",
			EntityID: audit.ID(u.ID), Changes: change})
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	s.memberships.Delete(u.ID)
	return s.toResponse(ctx, u)
}

func (s *Service) atomic(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.tx == nil {
		return fn(ctx)
	}
	return s.tx.Do(ctx, fn)
}

// Delete melakukan soft delete. User tidak dapat menghapus dirinya sendiri maupun super_admin terakhir.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	if actor.UserID == id {
		return apperror.BadRequest("Anda tidak dapat menghapus akun Anda sendiri")
	}
	u, err := s.find(ctx, actor, id)
	if err != nil {
		return err
	}
	if u.IsActive {
		current, err := s.repo.RolesOf(ctx, []uuid.UUID{u.ID})
		if err != nil {
			return apperror.Internal(err)
		}
		if err := s.ensureNotLastSuperAdmin(ctx, current); err != nil {
			return err
		}
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapRepoError(err)
	}
	s.memberships.Delete(id)
	return nil
}

// HasRole memeriksa (dengan cache) apakah user aktif memiliki role tertentu.
func (s *Service) HasRole(ctx context.Context, userID, roleID uuid.UUID) (bool, error) {
	ids, ok := s.memberships.Get(userID)
	if !ok {
		ids = []uuid.UUID{}
		u, err := s.repo.FindByID(ctx, userID)
		switch {
		case errors.Is(err, ErrNotFound):
		case err != nil:
			return false, err
		case u.IsActive:
			rows, err := s.repo.RolesOf(ctx, []uuid.UUID{userID})
			if err != nil {
				return false, err
			}
			ids = roleIDs(rows)
		}
		s.memberships.Set(userID, ids)
	}
	return slices.Contains(ids, roleID), nil
}

// CountUsersBySchool dipakai modul school sebelum menghapus sekolah.
func (s *Service) CountUsersBySchool(ctx context.Context, schoolID uuid.UUID) (int64, error) {
	return s.repo.CountBySchool(ctx, schoolID)
}

// apply memvalidasi input (lingkup sekolah, keunikan, aturan role) lalu mengisi entity.
// Mengembalikan daftar user_roles baru.
func (s *Service) apply(ctx context.Context, actor identity.Identity, u *User, in userInput, current []UserRole) ([]UserRole, error) {
	schoolID, err := s.resolveSchool(ctx, actor, u, in.SchoolID)
	if err != nil {
		return nil, err
	}

	username := strings.TrimSpace(in.Username)
	if !usernamePattern.MatchString(username) {
		return nil, apperror.Validation([]apperror.FieldError{
			{Field: "username", Message: "hanya boleh huruf, angka, titik, garis bawah, atau tanda hubung (3-50 karakter)"},
		})
	}
	exists, err := s.repo.UsernameExists(ctx, username, u.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if exists {
		return nil, apperror.Conflict("Username sudah digunakan")
	}

	email := optional(NormalizeEmail(in.Email))
	if email != nil {
		exists, err := s.repo.EmailExists(ctx, *email, u.ID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if exists {
			return nil, apperror.Conflict("Email sudah digunakan")
		}
	}

	roles, codes, err := s.buildRoles(ctx, actor, schoolID, in.RoleIDs, in.DefaultRoleID, current)
	if err != nil {
		return nil, err
	}
	if err := checkLoginIdentity(codes, username, email); err != nil {
		return nil, err
	}

	u.SchoolID = schoolID
	u.Name = strings.TrimSpace(in.Name)
	u.Username = username
	u.Email = email
	u.Phone = optional(in.Phone)
	u.AvatarURL = optional(in.AvatarURL)
	return roles, nil
}

// resolveSchool: admin sekolah selalu memakai sekolahnya sendiri; user platform bebas memilih.
func (s *Service) resolveSchool(ctx context.Context, actor identity.Identity, u *User, requested *uuid.UUID) (*uuid.UUID, error) {
	if !actor.IsPlatform() {
		if requested != nil && *requested != *actor.SchoolID {
			return nil, apperror.Forbidden("Anda hanya dapat mengelola pengguna di sekolah Anda sendiri")
		}
		return actor.SchoolID, nil
	}
	if requested == nil {
		return nil, nil
	}
	if u.SchoolID == nil || *u.SchoolID != *requested {
		exists, err := s.schools.SchoolExists(ctx, *requested)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !exists {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "sekolah tidak ditemukan"}})
		}
	}
	return requested, nil
}

// checkLoginIdentity menegakkan identitas login per role: siswa login dengan NISN (username
// 10 digit), admin login dengan email sehingga email wajib diisi.
func checkLoginIdentity(roleCodes []string, username string, email *string) error {
	if slices.Contains(roleCodes, identity.RoleStudent) && !nisnPattern.MatchString(username) {
		return apperror.Validation([]apperror.FieldError{{Field: "username", Message: "siswa wajib memakai NISN 10 digit"}})
	}
	isAdmin := slices.Contains(roleCodes, identity.RoleSuperAdmin) || slices.Contains(roleCodes, identity.RoleSchoolAdmin)
	if isAdmin && email == nil {
		return apperror.Validation([]apperror.FieldError{{Field: "email", Message: "wajib diisi untuk admin (admin login dengan email)"}})
	}
	return nil
}

// buildRoles menerapkan aturan pemberian role dan menentukan role default. Mengembalikan juga
// kode role sistem yang diberikan (role kustom sekolah tidak ikut) untuk aturan identitas login.
func (s *Service) buildRoles(ctx context.Context, actor identity.Identity, schoolID *uuid.UUID,
	ids []uuid.UUID, defaultID *uuid.UUID, current []UserRole) ([]UserRole, []string, error) {
	ids = dedupe(ids)
	refs, err := s.roles.FindRoles(ctx, ids)
	if err != nil {
		return nil, nil, apperror.Internal(err)
	}
	byID := make(map[uuid.UUID]RoleRef, len(refs))
	for _, r := range refs {
		byID[r.ID] = r
	}

	var codes []string
	had := map[uuid.UUID]bool{}
	for _, cr := range current {
		had[cr.RoleID] = true
	}
	for _, id := range ids {
		ref, ok := byID[id]
		if !ok {
			return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "role_ids", Message: "role " + id.String() + " tidak ditemukan"}})
		}
		if ref.SchoolID == nil {
			codes = append(codes, ref.Code)
		}
		if !ref.IsActive && !had[id] {
			return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "role_ids", Message: "role " + ref.Code + " tidak aktif"}})
		}
		if ref.Code == identity.RoleSuperAdmin && ref.SchoolID == nil {
			if !actor.IsSuperAdmin() {
				return nil, nil, apperror.Forbidden("Role super_admin hanya dapat diberikan oleh super_admin")
			}
			if schoolID != nil {
				return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "role_ids", Message: "role super_admin hanya untuk pengguna platform (tanpa sekolah)"}})
			}
			continue
		}
		if schoolID == nil {
			return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "pengguna tanpa sekolah hanya boleh memiliki role super_admin"}})
		}
		if ref.SchoolID != nil && *ref.SchoolID != *schoolID {
			return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "role_ids", Message: "role " + ref.Code + " milik sekolah lain"}})
		}
	}

	// Role default: pilihan eksplisit → default lama bila masih ada → role pertama.
	def := ids[0]
	for _, cr := range current {
		if cr.IsDefault && slices.Contains(ids, cr.RoleID) {
			def = cr.RoleID
		}
	}
	if defaultID != nil {
		if !slices.Contains(ids, *defaultID) {
			return nil, nil, apperror.Validation([]apperror.FieldError{{Field: "default_role_id", Message: "harus salah satu dari role_ids"}})
		}
		def = *defaultID
	}

	roles := make([]UserRole, 0, len(ids))
	for _, id := range ids {
		roles = append(roles, UserRole{RoleID: id, IsDefault: id == def})
	}
	return roles, codes, nil
}

func (s *Service) hasSuperAdmin(ctx context.Context, ids []uuid.UUID) (bool, error) {
	sa, err := s.roles.FindSystemRole(ctx, identity.RoleSuperAdmin)
	if err != nil {
		return false, apperror.Internal(err)
	}
	return slices.Contains(ids, sa.ID), nil
}

// ensureNotLastSuperAdmin menolak perubahan bila user (dengan role current) adalah super_admin
// aktif terakhir.
func (s *Service) ensureNotLastSuperAdmin(ctx context.Context, current []UserRole) error {
	isSA, err := s.hasSuperAdmin(ctx, roleIDs(current))
	if err != nil || !isSA {
		return err
	}
	sa, err := s.roles.FindSystemRole(ctx, identity.RoleSuperAdmin)
	if err != nil {
		return apperror.Internal(err)
	}
	n, err := s.repo.CountActiveUsersWithRole(ctx, sa.ID)
	if err != nil {
		return apperror.Internal(err)
	}
	if n <= 1 {
		return apperror.BadRequest("Tidak dapat menghapus, menonaktifkan, atau mencabut role super_admin aktif terakhir")
	}
	return nil
}

// find mengambil user dan menyembunyikan (404) user di luar sekolah aktor.
func (s *Service) find(ctx context.Context, actor identity.Identity, id uuid.UUID) (*User, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if !actor.CanAccessSchool(u.SchoolID) {
		return nil, apperror.NotFound("User tidak ditemukan")
	}
	return u, nil
}

func (s *Service) toResponse(ctx context.Context, u *User) (*UserResponse, error) {
	items, err := s.toResponses(ctx, []User{*u})
	if err != nil {
		return nil, err
	}
	return &items[0], nil
}

func (s *Service) toResponses(ctx context.Context, users []User) ([]UserResponse, error) {
	ids := make([]uuid.UUID, 0, len(users))
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	rows, err := s.repo.RolesOf(ctx, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	refs, err := s.roles.FindRoles(ctx, dedupe(roleIDs(rows)))
	if err != nil {
		return nil, apperror.Internal(err)
	}
	refByID := make(map[uuid.UUID]RoleRef, len(refs))
	for _, r := range refs {
		refByID[r.ID] = r
	}
	byUser := map[uuid.UUID][]UserRoleResponse{}
	for _, row := range rows {
		ref := refByID[row.RoleID]
		byUser[row.UserID] = append(byUser[row.UserID], UserRoleResponse{
			ID: row.RoleID, Code: ref.Code, Name: ref.Name, IsDefault: row.IsDefault,
		})
	}
	items := make([]UserResponse, 0, len(users))
	for i := range users {
		items = append(items, toResponse(&users[i], byUser[users[i].ID]))
	}
	return items, nil
}

// NormalizeEmail membuang spasi dan mengubah email menjadi huruf kecil.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func roleIDs(rows []UserRole) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.RoleID)
	}
	return ids
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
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
		return apperror.NotFound("User tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Email atau username sudah digunakan")
	default:
		return apperror.Internal(err)
	}
}
