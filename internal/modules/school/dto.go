package school

import (
	"time"

	"github.com/google/uuid"
)

// SchoolRequest dipakai untuk create dan update (PUT). Field opsional boleh dikosongkan.
type SchoolRequest struct {
	Code           string `json:"code" validate:"required,min=3,max=30" example:"sman1-jkt"`
	NPSN           string `json:"npsn" validate:"omitempty,len=8,numeric" example:"20100001"`
	Name           string `json:"name" validate:"required,min=3,max=200" example:"SMA Negeri 1 Jakarta"`
	EducationLevel string `json:"education_level" validate:"required,oneof=SD SMP SMA SMK MI MTS MA LAINNYA" example:"SMA"`
	Ownership      string `json:"ownership" validate:"omitempty,oneof=negeri swasta" example:"negeri"`
	Address        string `json:"address" validate:"omitempty,max=1000" example:"Jl. Budi Utomo No. 7"`
	City           string `json:"city" validate:"omitempty,max=100" example:"Jakarta Pusat"`
	Province       string `json:"province" validate:"omitempty,max=100" example:"DKI Jakarta"`
	PostalCode     string `json:"postal_code" validate:"omitempty,max=10" example:"10710"`
	Phone          string `json:"phone" validate:"omitempty,max=30" example:"021-3456789"`
	Email          string `json:"email" validate:"omitempty,email,max=255" example:"info@sman1jkt.sch.id"`
	LogoURL        string `json:"logo_url" validate:"omitempty,url,max=2000" example:"https://example.com/logo.png"`
	// Timezone (IANA) untuk tampilan waktu ujian; kosong = Asia/Jakarta (WIB).
	Timezone string `json:"timezone" validate:"omitempty,max=40" example:"Asia/Jakarta"`
	// IsActive hanya dipakai saat update; saat create sekolah selalu aktif.
	IsActive *bool `json:"is_active" example:"true"`
}

type ListQuery struct {
	Page           int
	Limit          int
	Search         string
	EducationLevel string
	IsActive       *bool
}

type SchoolResponse struct {
	ID             uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code           string    `json:"code" example:"sman1-jkt"`
	NPSN           *string   `json:"npsn" example:"20100001"`
	Name           string    `json:"name" example:"SMA Negeri 1 Jakarta"`
	EducationLevel string    `json:"education_level" example:"SMA"`
	Ownership      *string   `json:"ownership" example:"negeri"`
	Address        *string   `json:"address" example:"Jl. Budi Utomo No. 7"`
	City           *string   `json:"city" example:"Jakarta Pusat"`
	Province       *string   `json:"province" example:"DKI Jakarta"`
	PostalCode     *string   `json:"postal_code" example:"10710"`
	Phone          *string   `json:"phone" example:"021-3456789"`
	Email          *string   `json:"email" example:"info@sman1jkt.sch.id"`
	LogoURL        *string   `json:"logo_url" example:"https://example.com/logo.png"`
	Timezone       string    `json:"timezone" example:"Asia/Jakarta"`
	IsActive       bool      `json:"is_active" example:"true"`
	CreatedAt      time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt      time.Time `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

func toResponse(s *School) SchoolResponse {
	return SchoolResponse{
		ID:             s.ID,
		Code:           s.Code,
		NPSN:           s.NPSN,
		Name:           s.Name,
		EducationLevel: s.EducationLevel,
		Ownership:      s.Ownership,
		Address:        s.Address,
		City:           s.City,
		Province:       s.Province,
		PostalCode:     s.PostalCode,
		Phone:          s.Phone,
		Email:          s.Email,
		LogoURL:        s.LogoURL,
		Timezone:       s.Timezone,
		IsActive:       s.IsActive,
		CreatedAt:      s.CreatedAt,
		UpdatedAt:      s.UpdatedAt,
	}
}
