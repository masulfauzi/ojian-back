package subject

import (
	"time"

	"github.com/google/uuid"
)

type CreateSubjectRequest struct {
	// SchoolID wajib untuk pengguna platform; diabaikan untuk user sekolah.
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code     string     `json:"code" validate:"required,min=1,max=30" example:"MTK"`
	Name     string     `json:"name" validate:"required,min=2,max=150" example:"Matematika"`
}

type UpdateSubjectRequest struct {
	Code     string `json:"code" validate:"required,min=1,max=30" example:"MTK"`
	Name     string `json:"name" validate:"required,min=2,max=150" example:"Matematika"`
	IsActive *bool  `json:"is_active" validate:"required" example:"true"`
}

type ListQuery struct {
	Page     int
	Limit    int
	SchoolID *uuid.UUID
	Search   string
	IsActive *bool
}

type SubjectResponse struct {
	ID        uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID  uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code      string    `json:"code" example:"MTK"`
	Name      string    `json:"name" example:"Matematika"`
	IsActive  bool      `json:"is_active" example:"true"`
	CreatedAt time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

func toResponse(s *Subject) SubjectResponse {
	return SubjectResponse{ID: s.ID, SchoolID: s.SchoolID, Code: s.Code, Name: s.Name, IsActive: s.IsActive,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}
