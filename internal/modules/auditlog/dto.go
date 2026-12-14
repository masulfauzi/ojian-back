package auditlog

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ScopePlatform: hanya aksi level platform (tanpa sekolah), mis. perubahan paket harga.
const ScopePlatform = "platform"

// Query adalah filter daftar audit log dari query string.
type Query struct {
	SchoolID       *uuid.UUID
	Scope          string
	ActorUserID    *uuid.UUID
	ImpersonatorID *uuid.UUID
	EntityType     string
	EntityID       string
	Action         string
	ActionPrefix   string
	From, To       string
	Page, Limit    int
}

// LogResponse adalah satu entri audit log.
type LogResponse struct {
	ID                 uuid.UUID  `json:"id" example:"7f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID           *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolName         *string    `json:"school_name" example:"SMA Negeri 1 Jakarta"`
	ActorUserID        *uuid.UUID `json:"actor_user_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ActorName          *string    `json:"actor_name" example:"Admin Sekolah"`
	ActorRole          string     `json:"actor_role" example:"school_admin"`
	ImpersonatorUserID *uuid.UUID `json:"impersonator_user_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ImpersonatorName   *string    `json:"impersonator_name" example:"Tim Dukungan"`
	Action             string     `json:"action" example:"invoice.mark_paid"`
	EntityType         string     `json:"entity_type" example:"invoice"`
	EntityID           *string    `json:"entity_id" example:"9f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// Changes: ringkasan perubahan, atau {before, after} berisi field yang berubah saja.
	Changes   json.RawMessage `json:"changes" swaggertype:"object"`
	IP        *string         `json:"ip" example:"203.0.113.7"`
	UserAgent *string         `json:"user_agent" example:"Mozilla/5.0"`
	RequestID *string         `json:"request_id" example:"b3d1c7e2-1f0a-4a5b-9c8d-7e6f5a4b3c2d"`
	CreatedAt time.Time       `json:"created_at" example:"2025-01-15T08:00:00Z"`
}
