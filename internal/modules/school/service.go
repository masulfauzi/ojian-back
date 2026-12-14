package school

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var codePattern = regexp.MustCompile(`^[a-z0-9-]{3,30}$`)

// UserCounter adalah kebutuhan modul school terhadap data user (disambungkan di modules.go).
type UserCounter interface {
	CountUsersBySchool(ctx context.Context, schoolID uuid.UUID) (int64, error)
}

// Service berisi logika bisnis sekolah. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo  Repository
	users UserCounter
}

func NewService(repo Repository, users UserCounter) *Service {
	return &Service{repo: repo, users: users}
}

// List: user platform melihat semua sekolah, user sekolah hanya sekolahnya sendiri.
func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]SchoolResponse, pagination.Meta, error) {
	p := pagination.New(q.Page, q.Limit)
	schools, total, err := s.repo.List(ctx, ListFilter{
		OnlyID:         actor.SchoolID,
		Search:         strings.TrimSpace(q.Search),
		EducationLevel: q.EducationLevel,
		IsActive:       q.IsActive,
		Offset:         p.Offset(),
		Limit:          p.Limit,
	})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items := make([]SchoolResponse, 0, len(schools))
	for i := range schools {
		items = append(items, toResponse(&schools[i]))
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) GetByID(ctx context.Context, actor identity.Identity, id uuid.UUID) (*SchoolResponse, error) {
	sc, err := s.find(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	res := toResponse(sc)
	return &res, nil
}

// Create hanya untuk user platform.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req SchoolRequest) (*SchoolResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Hanya pengguna platform yang dapat menambah sekolah")
	}
	sc := &School{IsActive: true}
	if err := s.apply(ctx, sc, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, sc); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sc)
	return &res, nil
}

// Register membuat sekolah dari pendaftaran mandiri (tanpa aktor login). Sekolah langsung aktif.
// Validasi dan cek keunikan sama dengan Create. Dipanggil di dalam transaksi registrasi.
func (s *Service) Register(ctx context.Context, req SchoolRequest) (*SchoolResponse, error) {
	sc := &School{IsActive: true}
	if err := s.apply(ctx, sc, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, sc); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sc)
	return &res, nil
}

// NPSNRegistered memeriksa apakah NPSN sudah dipakai sekolah lain (yang belum dihapus).
func (s *Service) NPSNRegistered(ctx context.Context, npsn string) (bool, error) {
	exists, err := s.repo.NPSNExists(ctx, strings.TrimSpace(npsn), uuid.Nil)
	if err != nil {
		return false, apperror.Internal(err)
	}
	return exists, nil
}

// Update: user platform boleh mengubah semua sekolah, admin sekolah hanya sekolahnya sendiri
// dan tidak boleh mengubah kode maupun status aktif sekolahnya.
func (s *Service) Update(ctx context.Context, actor identity.Identity, id uuid.UUID, req SchoolRequest) (*SchoolResponse, error) {
	sc, err := s.find(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !actor.IsPlatform() {
		if NormalizeCode(req.Code) != sc.Code || (req.IsActive != nil && *req.IsActive != sc.IsActive) {
			return nil, apperror.Forbidden("Kode dan status sekolah hanya dapat diubah oleh pengguna platform")
		}
	}
	if err := s.apply(ctx, sc, req); err != nil {
		return nil, err
	}
	if req.IsActive != nil {
		sc.IsActive = *req.IsActive
	}
	if err := s.repo.Update(ctx, sc); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sc)
	return &res, nil
}

// Delete (soft delete) hanya untuk user platform dan ditolak bila sekolah masih memiliki user.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	if !actor.IsPlatform() {
		return apperror.Forbidden("Hanya pengguna platform yang dapat menghapus sekolah")
	}
	if _, err := s.find(ctx, actor, id); err != nil {
		return err
	}
	count, err := s.users.CountUsersBySchool(ctx, id)
	if err != nil {
		return apperror.Internal(err)
	}
	if count > 0 {
		return apperror.Conflict("Sekolah masih memiliki pengguna, hapus atau pindahkan pengguna terlebih dahulu")
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapRepoError(err)
	}
	return nil
}

// find mengambil sekolah dan menyembunyikan (404) sekolah lain dari user sekolah.
func (s *Service) find(ctx context.Context, actor identity.Identity, id uuid.UUID) (*School, error) {
	if !actor.CanAccessSchool(&id) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	sc, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return sc, nil
}

// apply menormalkan request, memeriksa keunikan, lalu mengisi entity.
func (s *Service) apply(ctx context.Context, sc *School, req SchoolRequest) error {
	code := NormalizeCode(req.Code)
	if !codePattern.MatchString(code) {
		return apperror.Validation([]apperror.FieldError{
			{Field: "code", Message: "hanya boleh huruf kecil, angka, dan tanda hubung (3-30 karakter)"},
		})
	}
	npsn := optional(req.NPSN)

	if code != sc.Code {
		exists, err := s.repo.CodeExists(ctx, code, sc.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Kode sekolah sudah digunakan")
		}
	}
	if npsn != nil && (sc.NPSN == nil || *npsn != *sc.NPSN) {
		exists, err := s.repo.NPSNExists(ctx, *npsn, sc.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("NPSN sudah digunakan")
		}
	}

	sc.Code = code
	sc.NPSN = npsn
	sc.Name = strings.TrimSpace(req.Name)
	sc.EducationLevel = req.EducationLevel
	sc.Ownership = optional(req.Ownership)
	sc.Address = optional(req.Address)
	sc.City = optional(req.City)
	sc.Province = optional(req.Province)
	sc.PostalCode = optional(req.PostalCode)
	sc.Phone = optional(req.Phone)
	if email := optional(req.Email); email != nil {
		lower := strings.ToLower(*email)
		sc.Email = &lower
	} else {
		sc.Email = nil
	}
	sc.LogoURL = optional(req.LogoURL)
	tz, err := NormalizeTimezone(req.Timezone)
	if err != nil {
		return err
	}
	sc.Timezone = tz
	return nil
}

// DefaultTimezone dipakai bila zona waktu tidak diisi (WIB).
const DefaultTimezone = "Asia/Jakarta"

// NormalizeTimezone memvalidasi nama zona waktu IANA; kosong menjadi Asia/Jakarta.
func NormalizeTimezone(tz string) (string, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return DefaultTimezone, nil
	}
	if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
		return "", apperror.Validation([]apperror.FieldError{{Field: "timezone", Message: "zona waktu tidak dikenal (contoh: Asia/Jakarta, Asia/Makassar, Asia/Jayapura)"}})
	}
	return tz, nil
}

// NormalizeCode membuang spasi dan mengubah kode sekolah menjadi huruf kecil.
func NormalizeCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

// optional membuang spasi; string kosong dianggap tidak diisi (nil).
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
		return apperror.NotFound("Sekolah tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Kode atau NPSN sekolah sudah digunakan")
	default:
		return apperror.Internal(err)
	}
}
