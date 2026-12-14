package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

var (
	// ErrUserNotFound dikembalikan implementasi UserFinder bila user tidak ada.
	ErrUserNotFound = errors.New("user tidak ditemukan")
	// ErrSchoolNotFound dikembalikan implementasi SchoolFinder bila sekolah tidak ada.
	ErrSchoolNotFound = errors.New("sekolah tidak ditemukan")
)

// Account adalah data user yang dibutuhkan modul auth.
type Account struct {
	ID                 uuid.UUID
	SchoolID           *uuid.UUID
	Name               string
	Username           string
	Email              *string
	PasswordHash       string
	IsActive           bool
	MustChangePassword bool
	LastLoginAt        *time.Time
	CreatedAt          time.Time
}

// AccountRole adalah role yang dimiliki user.
type AccountRole struct {
	ID        uuid.UUID
	Code      string
	Name      string
	IsDefault bool
	IsActive  bool
}

type School struct {
	ID       uuid.UUID
	Code     string
	Name     string
	IsActive bool
}

// UserFinder adalah kebutuhan modul auth terhadap penyimpanan user. Modul auth tidak
// mengimpor modul lain; implementasinya disambungkan di internal/app/modules.go.
type UserFinder interface {
	FindByEmail(ctx context.Context, email string) (*Account, error)
	// FindByUsername mencari username unik global (tidak peka huruf besar/kecil).
	FindByUsername(ctx context.Context, username string) (*Account, error)
	FindByID(ctx context.Context, id uuid.UUID) (*Account, error)
	Roles(ctx context.Context, userID uuid.UUID) ([]AccountRole, error)
	// UpdatePassword juga mematikan flag must_change_password.
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
	TouchLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error
}

// SchoolFinder adalah kebutuhan modul auth terhadap data sekolah (cek sekolah masih aktif).
type SchoolFinder interface {
	FindByID(ctx context.Context, id uuid.UUID) (*School, error)
}

// SchoolRegistrar adalah kebutuhan modul auth untuk pendaftaran mandiri sekolah. Implementasinya
// (di internal/app) membuat sekolah dan admin sekolahnya dalam satu transaksi, dengan validasi
// milik modul school dan user. Error yang dikembalikan sudah berupa *apperror.Error.
type SchoolRegistrar interface {
	NPSNRegistered(ctx context.Context, npsn string) (bool, error)
	// RegisterSchool mengembalikan ID user admin sekolah yang dibuat.
	RegisterSchool(ctx context.Context, req RegisterSchoolRequest) (uuid.UUID, error)
}

// AccessProvider menyediakan menu sidebar dan hak akses per role.
type AccessProvider interface {
	MenuTree(ctx context.Context, roleID uuid.UUID) ([]SidebarMenu, error)
	Permissions(ctx context.Context, roleID uuid.UUID) (map[string]Permission, error)
}

// ProductChecker memeriksa status produk sekolah (modul billing) untuk gembok menu.
type ProductChecker interface {
	IsActive(ctx context.Context, schoolID uuid.UUID, product string) (bool, error)
}

const msgInvalidCredentials = "Login atau password salah"

// npsnPattern: Nomor Pokok Sekolah Nasional, 8 digit.
var npsnPattern = regexp.MustCompile(`^[0-9]{8}$`)

// Service berisi logika autentikasi. Tidak mengenal Fiber maupun GORM.
type Service struct {
	users      UserFinder
	schools    SchoolFinder
	access     AccessProvider
	registrar  SchoolRegistrar
	products   ProductChecker
	tokens     *TokenManager
	bcryptCost int
	now        func() time.Time
	// dummyHash dipakai saat user tidak ditemukan agar waktu respons login setara.
	dummyHash []byte
	// audit, sessions, dan impersonationTTL dipasang lewat UseAudit.
	audit            audit.Recorder
	sessions         ImpersonationSessions
	impersonationTTL time.Duration
}

func NewService(users UserFinder, schools SchoolFinder, access AccessProvider, registrar SchoolRegistrar,
	products ProductChecker, tokens *TokenManager, bcryptCost int) *Service {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcryptCost)
	return &Service{
		users: users, schools: schools, access: access, registrar: registrar, products: products, tokens: tokens,
		bcryptCost: bcryptCost, now: time.Now, dummyHash: dummy,
		audit: audit.Nop{}, impersonationTTL: DefaultImpersonationTTL,
	}
}

// session adalah hasil validasi akun: akun aktif, sekolah aktif, dan role aktifnya.
type session struct {
	account *Account
	school  *School
	roles   []AccountRole
}

// Login selalu dimulai dari role default.
func (s *Service) Login(ctx context.Context, req LoginRequest) (*AuthResponse, error) {
	account, err := s.findForLogin(ctx, req.Login)
	if errors.Is(err, ErrUserNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(req.Password))
		return nil, apperror.Unauthorized(msgInvalidCredentials)
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(req.Password)) != nil {
		return nil, apperror.Unauthorized(msgInvalidCredentials)
	}
	sess, err := s.validate(ctx, account)
	if err != nil {
		return nil, err
	}
	role, _ := pickRole(sess.roles, nil)

	now := s.now()
	if err := s.users.TouchLastLogin(ctx, account.ID, now); err != nil {
		return nil, apperror.Internal(err)
	}
	account.LastLoginAt = &now
	return s.issue(sess, role, false)
}

// CheckNPSN memeriksa apakah NPSN sudah terdaftar (dipakai form registrasi sebelum submit).
func (s *Service) CheckNPSN(ctx context.Context, npsn string) (*NPSNCheckResponse, error) {
	npsn = strings.TrimSpace(npsn)
	if !npsnPattern.MatchString(npsn) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "npsn", Message: "harus 8 digit angka"}})
	}
	registered, err := s.registrar.NPSNRegistered(ctx, npsn)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &NPSNCheckResponse{NPSN: npsn, Registered: registered}, nil
}

// RegisterSchool mendaftarkan sekolah baru beserta admin sekolahnya (satu NPSN hanya sekali),
// lalu langsung login sebagai admin sekolah tersebut.
func (s *Service) RegisterSchool(ctx context.Context, req RegisterSchoolRequest) (*AuthResponse, error) {
	req.NPSN = strings.TrimSpace(req.NPSN)
	registered, err := s.registrar.NPSNRegistered(ctx, req.NPSN)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if registered {
		return nil, apperror.Conflict("NPSN sudah terdaftar. Hubungi admin sekolah Anda atau administrator platform")
	}

	userID, err := s.registrar.RegisterSchool(ctx, req)
	if err != nil {
		if _, ok := apperror.As(err); ok {
			return nil, err
		}
		return nil, apperror.Internal(err)
	}

	sess, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if err := s.users.TouchLastLogin(ctx, userID, now); err != nil {
		return nil, apperror.Internal(err)
	}
	sess.account.LastLoginAt = &now
	role, _ := pickRole(sess.roles, nil)
	return s.issue(sess, role, false)
}

// Refresh mempertahankan role aktif selama masih valid, bila tidak jatuh ke role default.
func (s *Service) Refresh(ctx context.Context, req RefreshRequest) (*AuthResponse, error) {
	claims, err := s.tokens.Parse(req.RefreshToken, TokenTypeRefresh)
	if err != nil {
		return nil, apperror.Unauthorized("Refresh token tidak valid atau sudah kedaluwarsa")
	}
	id := claims.Identity()
	sess, err := s.load(ctx, id.UserID)
	if err != nil {
		return nil, err
	}
	role, found := pickRole(sess.roles, &id.RoleID)
	return s.issue(sess, role, !found)
}

// SwitchRole mengganti role aktif ke role lain milik user, lalu menerbitkan pasangan token baru.
func (s *Service) SwitchRole(ctx context.Context, actor identity.Identity, req SwitchRoleRequest) (*AuthResponse, error) {
	if actor.IsImpersonated() {
		// Ganti role menerbitkan refresh token: akan memperpanjang sesi impersonasi.
		return nil, apperror.ImpersonationForbidden("Tidak dapat mengganti role selama impersonasi")
	}
	sess, err := s.load(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	role, found := pickRole(sess.roles, &req.RoleID)
	if !found {
		return nil, apperror.Forbidden("Role tidak dimiliki atau tidak aktif")
	}
	return s.issue(sess, role, false)
}

func (s *Service) Me(ctx context.Context, actor identity.Identity) (*SessionResponse, error) {
	sess, err := s.load(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	role, found := pickRole(sess.roles, &actor.RoleID)
	if !found {
		return nil, apperror.RoleNotActive("Role aktif sudah tidak berlaku, silakan refresh token")
	}
	res := buildSession(sess, role)
	if actor.IsImpersonated() {
		res.Impersonation = &ImpersonationInfo{ImpersonatorID: *actor.ImpersonatorID, SessionID: actor.ImpersonationID}
	}
	return &res, nil
}

func (s *Service) Menus(ctx context.Context, actor identity.Identity) ([]SidebarMenu, error) {
	menus, err := s.access.MenuTree(ctx, actor.RoleID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if menus == nil {
		menus = []SidebarMenu{}
	}
	if actor.IsPlatform() || s.products == nil {
		return menus, nil
	}
	active := map[string]bool{}
	var lockErr error
	var mark func(items []SidebarMenu)
	mark = func(items []SidebarMenu) {
		for i := range items {
			p := items[i].Product
			if p != "" && lockErr == nil {
				ok, seen := active[p]
				if !seen {
					ok, lockErr = s.products.IsActive(ctx, *actor.SchoolID, p)
					active[p] = ok
				}
				items[i].Locked = !ok
			}
			mark(items[i].Children)
		}
	}
	mark(menus)
	if lockErr != nil {
		return nil, apperror.Internal(lockErr)
	}
	return menus, nil
}

func (s *Service) Permissions(ctx context.Context, actor identity.Identity) (map[string]Permission, error) {
	perms, err := s.access.Permissions(ctx, actor.RoleID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return perms, nil
}

func (s *Service) ChangePassword(ctx context.Context, actor identity.Identity, req ChangePasswordRequest) error {
	if actor.IsImpersonated() {
		return apperror.ImpersonationForbidden("Tidak dapat mengganti password selama impersonasi")
	}
	if req.NewPassword == req.OldPassword {
		return apperror.Validation([]apperror.FieldError{
			{Field: "new_password", Message: "tidak boleh sama dengan password lama"},
		})
	}
	sess, err := s.load(ctx, actor.UserID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(sess.account.PasswordHash), []byte(req.OldPassword)) != nil {
		return apperror.BadRequest("Password lama salah")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), s.bcryptCost)
	if err != nil {
		return apperror.Internal(err)
	}
	if err := s.users.UpdatePassword(ctx, actor.UserID, string(hash)); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return apperror.Unauthorized("User tidak ditemukan atau tidak aktif")
		}
		return apperror.Internal(err)
	}
	return nil
}

// findForLogin mencari akun dengan email (bila login berisi '@') atau username global
// (NISN untuk siswa).
func (s *Service) findForLogin(ctx context.Context, login string) (*Account, error) {
	login = strings.TrimSpace(login)
	if strings.Contains(login, "@") {
		return s.users.FindByEmail(ctx, strings.ToLower(login))
	}
	return s.users.FindByUsername(ctx, login)
}

// load mengambil akun berdasarkan ID lalu memvalidasinya (dipakai setelah login).
func (s *Service) load(ctx context.Context, userID uuid.UUID) (*session, error) {
	account, err := s.users.FindByID(ctx, userID)
	if errors.Is(err, ErrUserNotFound) {
		return nil, apperror.Unauthorized("User tidak ditemukan atau tidak aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return s.validate(ctx, account)
}

// validate memastikan akun aktif, sekolahnya aktif, dan punya minimal satu role aktif.
func (s *Service) validate(ctx context.Context, account *Account) (*session, error) {
	if !account.IsActive {
		return nil, apperror.Unauthorized("Akun tidak aktif")
	}
	sess := &session{account: account}
	if account.SchoolID != nil {
		school, err := s.schools.FindByID(ctx, *account.SchoolID)
		if errors.Is(err, ErrSchoolNotFound) {
			return nil, apperror.Unauthorized("Sekolah tidak ditemukan atau tidak aktif")
		}
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !school.IsActive {
			return nil, apperror.Unauthorized("Sekolah tidak ditemukan atau tidak aktif")
		}
		sess.school = school
	}
	roles, err := s.users.Roles(ctx, account.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, r := range roles {
		if r.IsActive {
			sess.roles = append(sess.roles, r)
		}
	}
	if len(sess.roles) == 0 {
		return nil, apperror.Forbidden("Akun belum memiliki role aktif, hubungi administrator")
	}
	return sess, nil
}

// pickRole memilih role preferred bila dimiliki; bila tidak, role default (atau role pertama).
// found bernilai true bila preferred ditemukan.
func pickRole(roles []AccountRole, preferred *uuid.UUID) (AccountRole, bool) {
	if preferred != nil {
		for _, r := range roles {
			if r.ID == *preferred {
				return r, true
			}
		}
	}
	for _, r := range roles {
		if r.IsDefault {
			return r, false
		}
	}
	return roles[0], false
}

func (s *Service) issue(sess *session, role AccountRole, roleChanged bool) (*AuthResponse, error) {
	a := sess.account
	access, accessExp, err := s.tokens.Generate(a.ID, a.SchoolID, role.ID, TokenTypeAccess)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	refresh, refreshExp, err := s.tokens.Generate(a.ID, a.SchoolID, role.ID, TokenTypeRefresh)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &AuthResponse{
		AccessToken:           access,
		AccessTokenExpiresAt:  accessExp,
		RefreshToken:          refresh,
		RefreshTokenExpiresAt: refreshExp,
		TokenType:             "Bearer",
		RoleChanged:           roleChanged,
		SessionResponse:       buildSession(sess, role),
	}, nil
}

func buildSession(sess *session, active AccountRole) SessionResponse {
	a := sess.account
	info := UserInfo{
		ID:                 a.ID,
		Name:               a.Name,
		Username:           a.Username,
		Email:              a.Email,
		MustChangePassword: a.MustChangePassword,
		LastLoginAt:        a.LastLoginAt,
		CreatedAt:          a.CreatedAt,
	}
	if sess.school != nil {
		info.School = &SchoolBrief{ID: sess.school.ID, Code: sess.school.Code, Name: sess.school.Name}
	}
	roles := make([]RoleResponse, 0, len(sess.roles))
	for _, r := range sess.roles {
		roles = append(roles, toRoleResponse(r))
	}
	return SessionResponse{User: info, ActiveRole: toRoleResponse(active), Roles: roles}
}

func toRoleResponse(r AccountRole) RoleResponse {
	return RoleResponse{ID: r.ID, Code: r.Code, Name: r.Name, IsDefault: r.IsDefault}
}
