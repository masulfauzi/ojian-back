// Package identity mendefinisikan identitas user yang sedang login. Paket ini tidak bergantung
// pada Fiber sehingga boleh dipakai di lapisan service.
package identity

import (
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

// Kode role sistem (dibuat oleh migrasi 000008 dan 000055). Dipakai lintas modul untuk aturan hak akses.
const (
	RoleSuperAdmin  = "super_admin"
	RoleSchoolAdmin = "school_admin"
	RoleTeacher     = "teacher"
	RoleStudent     = "student"
	// RolePrincipal (Kepala Sekolah) dan RoleVicePrincipalCurriculum (Wakasek Kurikulum).
	RolePrincipal               = "principal"
	RoleVicePrincipalCurriculum = "vice_principal_curriculum"
)

// SystemRoleCodes berisi kode role sistem yang tidak boleh dipakai role kustom sekolah.
var SystemRoleCodes = []string{RoleSuperAdmin, RoleSchoolAdmin, RoleTeacher, RoleStudent, RolePrincipal,
	RoleVicePrincipalCurriculum}

// Identity adalah user yang sudah terautentikasi beserta role aktifnya.
type Identity struct {
	UserID uuid.UUID
	// SchoolID nil berarti user level platform.
	SchoolID *uuid.UUID
	RoleID   uuid.UUID
	RoleCode string
	// ImpersonatorID berisi pengguna platform yang sedang menyamar sebagai user ini (claim imp);
	// nil untuk login biasa. ImpersonationID adalah ID sesi impersonasi (jti token).
	ImpersonatorID  *uuid.UUID
	ImpersonationID *uuid.UUID
}

// IsImpersonated bernilai true bila request dijalankan pengguna platform yang menyamar.
func (i Identity) IsImpersonated() bool { return i.ImpersonatorID != nil }

// IsPlatform bernilai true untuk user tanpa sekolah (level platform).
func (i Identity) IsPlatform() bool { return i.SchoolID == nil }

// IsSuperAdmin bernilai true bila role aktif adalah super_admin.
func (i Identity) IsSuperAdmin() bool { return i.RoleCode == RoleSuperAdmin }

// IsPrincipal bernilai true bila role aktif adalah Kepala Sekolah: melihat data seluruh sekolah tanpa
// hak mengelolanya.
func (i Identity) IsPrincipal() bool { return i.RoleCode == RolePrincipal }

// CanAccessSchool memeriksa apakah user boleh mengakses data milik sekolah tertentu.
// User platform boleh mengakses semua sekolah; user sekolah hanya sekolahnya sendiri.
func (i Identity) CanAccessSchool(schoolID *uuid.UUID) bool {
	if i.IsPlatform() {
		return true
	}
	return schoolID != nil && *schoolID == *i.SchoolID
}

// SchoolScope menentukan sekolah yang menjadi konteks operasi data sekolah (akademik, siswa, dst).
// User sekolah selalu memakai sekolahnya sendiri; permintaan ke sekolah lain dijawab 404.
// User platform wajib menyebutkan school_id secara eksplisit.
func (i Identity) SchoolScope(requested *uuid.UUID) (uuid.UUID, error) {
	if !i.IsPlatform() {
		if requested != nil && *requested != *i.SchoolID {
			return uuid.Nil, apperror.NotFound("Sekolah tidak ditemukan")
		}
		return *i.SchoolID, nil
	}
	if requested == nil || *requested == uuid.Nil {
		return uuid.Nil, apperror.Validation([]apperror.FieldError{
			{Field: "school_id", Message: "wajib diisi untuk pengguna platform"},
		})
	}
	return *requested, nil
}
