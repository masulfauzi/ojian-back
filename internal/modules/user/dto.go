package user

import (
	"time"

	"github.com/google/uuid"
)

type CreateUserRequest struct {
	Name     string `json:"name" validate:"required,min=2,max=150" example:"Budi Santoso"`
	Email    string `json:"email" validate:"required,email,max=255" example:"budi@example.com"`
	Password string `json:"password" validate:"required,password" example:"rahasia123"`
	Role     string `json:"role" validate:"required,oneof=admin teacher student" example:"student"`
}

// UpdateUserRequest dipakai oleh PUT sehingga semua field wajib dikirim.
type UpdateUserRequest struct {
	Name     string `json:"name" validate:"required,min=2,max=150" example:"Budi Santoso"`
	Email    string `json:"email" validate:"required,email,max=255" example:"budi@example.com"`
	Role     string `json:"role" validate:"required,oneof=admin teacher student" example:"student"`
	IsActive *bool  `json:"is_active" validate:"required" example:"true"`
}

// ListQuery adalah parameter list yang sudah dinormalisasi oleh handler.
type ListQuery struct {
	Page   int
	Limit  int
	Search string
	Role   string
}

type UserResponse struct {
	ID        uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"Budi Santoso"`
	Email     string    `json:"email" example:"budi@example.com"`
	Role      string    `json:"role" example:"student"`
	IsActive  bool      `json:"is_active" example:"true"`
	CreatedAt time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

func toResponse(u *User) UserResponse {
	return UserResponse{
		ID:        u.ID,
		Name:      u.Name,
		Email:     u.Email,
		Role:      u.Role,
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}
