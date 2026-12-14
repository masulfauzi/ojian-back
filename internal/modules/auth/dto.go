package auth

import (
	"time"

	"github.com/google/uuid"
)

// LoginRequest: bila `login` berisi '@' dianggap email (admin); selain itu username yang unik
// global (NISN untuk siswa, NIP atau nama login lain untuk guru).
type LoginRequest struct {
	Login    string `json:"login" validate:"required,max=255" example:"admin@example.com"`
	Password string `json:"password" validate:"required,max=72" example:"rahasia123"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
}

type SwitchRoleRequest struct {
	RoleID uuid.UUID `json:"role_id" validate:"required" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" validate:"required,max=72" example:"rahasia123"`
	NewPassword string `json:"new_password" validate:"required,password" example:"rahasiaBaru456"`
}

type RoleResponse struct {
	ID        uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string    `json:"code" example:"teacher"`
	Name      string    `json:"name" example:"Guru"`
	IsDefault bool      `json:"is_default" example:"true"`
}

type SchoolBrief struct {
	ID   uuid.UUID `json:"id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code string    `json:"code" example:"sman1-jkt"`
	Name string    `json:"name" example:"SMA Negeri 1 Jakarta"`
}

type UserInfo struct {
	ID                 uuid.UUID    `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	School             *SchoolBrief `json:"school"`
	Name               string       `json:"name" example:"Budi Santoso"`
	Username           string       `json:"username" example:"budi"`
	Email              *string      `json:"email" example:"budi@example.com"`
	MustChangePassword bool         `json:"must_change_password" example:"false"`
	LastLoginAt        *time.Time   `json:"last_login_at" example:"2025-01-15T08:00:00Z"`
	CreatedAt          time.Time    `json:"created_at" example:"2025-01-15T08:00:00Z"`
}

// SessionResponse berisi data user, role aktif, dan daftar role yang bisa dipilih.
type SessionResponse struct {
	User       UserInfo       `json:"user"`
	ActiveRole RoleResponse   `json:"active_role"`
	Roles      []RoleResponse `json:"roles"`
	// Impersonation terisi (hanya di /auth/me) bila sesi ini adalah impersonasi oleh pengguna platform.
	Impersonation *ImpersonationInfo `json:"impersonation,omitempty"`
}

// ImpersonationInfo menandai sesi impersonasi (frontend menampilkan banner dan tombol berhenti).
type ImpersonationInfo struct {
	ImpersonatorID uuid.UUID  `json:"impersonator_user_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SessionID      *uuid.UUID `json:"session_id" example:"2f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// ImpersonateRequest: super admin platform menyamar sebagai admin sekolah.
type ImpersonateRequest struct {
	SchoolID uuid.UUID `json:"school_id" validate:"required" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// UserID harus admin sekolah (role school_admin aktif) di sekolah tersebut.
	UserID uuid.UUID `json:"user_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// Reason wajib, dicatat di audit log.
	Reason string `json:"reason" validate:"required,max=500" example:"Membantu sekolah mengatur jadwal ujian (tiket #123)"`
}

type ImpersonatedUser struct {
	ID       uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name     string    `json:"name" example:"Admin Sekolah"`
	Username string    `json:"username" example:"admin-sman1"`
}

// ImpersonationResponse: access token impersonasi (tanpa refresh token; tidak dapat diperpanjang).
type ImpersonationResponse struct {
	AccessToken          string           `json:"access_token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	AccessTokenExpiresAt time.Time        `json:"access_token_expires_at" example:"2025-01-15T08:30:00Z"`
	TokenType            string           `json:"token_type" example:"Bearer"`
	SessionID            uuid.UUID        `json:"session_id" example:"2f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	School               SchoolBrief      `json:"school"`
	User                 ImpersonatedUser `json:"user"`
	Role                 RoleResponse     `json:"role"`
}

// StopImpersonationRequest: session_id wajib bila dipanggil dengan token platform biasa; kosongkan
// bila dipanggil dengan token impersonasi (sesi token itu yang dihentikan).
type StopImpersonationRequest struct {
	SessionID *uuid.UUID `json:"session_id" example:"2f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type StopImpersonationResponse struct {
	SessionID    uuid.UUID `json:"session_id" example:"2f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AlreadyEnded bool      `json:"already_ended" example:"false"`
}

// AuthResponse dikembalikan oleh login, refresh, dan switch-role.
type AuthResponse struct {
	AccessToken           string    `json:"access_token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	AccessTokenExpiresAt  time.Time `json:"access_token_expires_at" example:"2025-01-15T08:15:00Z"`
	RefreshToken          string    `json:"refresh_token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	RefreshTokenExpiresAt time.Time `json:"refresh_token_expires_at" example:"2025-01-22T08:00:00Z"`
	TokenType             string    `json:"token_type" example:"Bearer"`
	// RoleChanged bernilai true bila refresh jatuh ke role default karena role sebelumnya tidak valid.
	RoleChanged bool `json:"role_changed" example:"false"`
	SessionResponse
}

// Permission adalah hak role aktif pada satu menu.
type Permission struct {
	CanView   bool `json:"can_view" example:"true"`
	CanCreate bool `json:"can_create" example:"true"`
	CanUpdate bool `json:"can_update" example:"false"`
	CanDelete bool `json:"can_delete" example:"false"`
}

// SidebarMenu adalah node pohon menu sidebar role aktif.
type SidebarMenu struct {
	ID        uuid.UUID  `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ParentID  *uuid.UUID `json:"parent_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string     `json:"code" example:"users"`
	Name      string     `json:"name" example:"Pengguna"`
	Type      string     `json:"type" example:"page"`
	Path      *string    `json:"path" example:"/users"`
	Icon      *string    `json:"icon" example:"pi pi-users"`
	SortOrder int        `json:"sort_order" example:"20"`
	// Product: produk SaaS pemilik menu (core|admin|learning|exam).
	Product string `json:"product" enums:"core,admin,learning,exam" example:"learning"`
	// Locked: produk belum aktif/kedaluwarsa untuk sekolah ini; halaman read-only (tampilkan gembok
	// dan tombol "Aktifkan"). Selalu false untuk pengguna platform dan produk core/exam.
	Locked   bool          `json:"locked" example:"false"`
	Children []SidebarMenu `json:"children,omitempty"`
}

// RegisterSchoolRequest adalah form pendaftaran mandiri sekolah beserta akun admin sekolahnya.
// Satu NPSN hanya dapat didaftarkan satu kali.
type RegisterSchoolRequest struct {
	NPSN           string `json:"npsn" validate:"required,len=8,numeric" example:"20100001"`
	SchoolName     string `json:"school_name" validate:"required,min=3,max=200" example:"SMA Negeri 1 Jakarta"`
	EducationLevel string `json:"education_level" validate:"required,oneof=SD SMP SMA SMK MI MTS MA LAINNYA" example:"SMA"`
	Ownership      string `json:"ownership" validate:"omitempty,oneof=negeri swasta" example:"negeri"`
	Address        string `json:"address" validate:"omitempty,max=1000" example:"Jl. Budi Utomo No. 7"`
	City           string `json:"city" validate:"omitempty,max=100" example:"Jakarta Pusat"`
	Province       string `json:"province" validate:"omitempty,max=100" example:"DKI Jakarta"`
	PostalCode     string `json:"postal_code" validate:"omitempty,max=10" example:"10710"`
	SchoolPhone    string `json:"school_phone" validate:"omitempty,max=30" example:"021-3456789"`
	SchoolEmail    string `json:"school_email" validate:"omitempty,email,max=255" example:"info@sman1jkt.sch.id"`
	// Timezone (IANA) sekolah; kosong = Asia/Jakarta (WIB).
	Timezone string `json:"timezone" validate:"omitempty,max=40" example:"Asia/Jakarta"`

	AdminName     string `json:"admin_name" validate:"required,min=2,max=150" example:"Budi Santoso"`
	AdminUsername string `json:"admin_username" validate:"required,min=3,max=50" example:"admin.sman1jkt"`
	AdminEmail    string `json:"admin_email" validate:"required,email,max=255" example:"admin@sman1jkt.sch.id"`
	AdminPhone    string `json:"admin_phone" validate:"omitempty,max=30" example:"081234567890"`
	Password      string `json:"password" validate:"required,password" example:"rahasia123"`
}

// NPSNCheckResponse adalah hasil pengecekan apakah NPSN sudah terdaftar.
type NPSNCheckResponse struct {
	NPSN       string `json:"npsn" example:"20100001"`
	Registered bool   `json:"registered" example:"false"`
}
