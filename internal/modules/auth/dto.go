package auth

import (
	"time"

	"github.com/google/uuid"
)

type LoginRequest struct {
	Email    string `json:"email" validate:"required,email,max=255" example:"admin@example.com"`
	Password string `json:"password" validate:"required,max=72" example:"rahasia123"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" validate:"required,max=72" example:"rahasia123"`
	NewPassword string `json:"new_password" validate:"required,password" example:"rahasiaBaru456"`
}

type TokenResponse struct {
	AccessToken           string    `json:"access_token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	AccessTokenExpiresAt  time.Time `json:"access_token_expires_at" example:"2025-01-15T08:15:00Z"`
	RefreshToken          string    `json:"refresh_token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	RefreshTokenExpiresAt time.Time `json:"refresh_token_expires_at" example:"2025-01-22T08:00:00Z"`
	TokenType             string    `json:"token_type" example:"Bearer"`
}

type MeResponse struct {
	ID        uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"Administrator"`
	Email     string    `json:"email" example:"admin@example.com"`
	Role      string    `json:"role" example:"admin"`
	IsActive  bool      `json:"is_active" example:"true"`
	CreatedAt time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
}

func toMeResponse(a *Account) MeResponse {
	return MeResponse{
		ID:        a.ID,
		Name:      a.Name,
		Email:     a.Email,
		Role:      a.Role,
		IsActive:  a.IsActive,
		CreatedAt: a.CreatedAt,
	}
}
