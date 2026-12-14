package calendar

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type HolidayRequest struct {
	// SchoolID wajib untuk pengguna platform saat melihat; membuat hanya oleh pengguna sekolah.
	SchoolID  *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string     `json:"name" validate:"required,min=2,max=150" example:"Libur Maulid Nabi"`
	StartDate string     `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-09-04"`
	EndDate   string     `json:"end_date" validate:"required,datetime=2006-01-02" example:"2026-09-04"`
}

type ListQuery struct {
	SchoolID *uuid.UUID
	From     string
	To       string
	Page     int
	Limit    int
}

type HolidayResponse struct {
	ID        uuid.UUID `json:"id" example:"7d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID  uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"Libur Maulid Nabi"`
	StartDate date.Date `json:"start_date" swaggertype:"string" example:"2026-09-04"`
	EndDate   date.Date `json:"end_date" swaggertype:"string" example:"2026-09-04"`
	Days      int       `json:"days" example:"1"`
	CreatedBy uuid.UUID `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedAt time.Time `json:"created_at" example:"2026-08-01T08:00:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-08-01T08:00:00Z"`
}

func toResponse(h *Holiday) HolidayResponse {
	return HolidayResponse{ID: h.ID, SchoolID: h.SchoolID, Name: h.Name, StartDate: h.StartDate, EndDate: h.EndDate,
		Days: int(h.EndDate.Sub(h.StartDate.Time).Hours()/24) + 1, CreatedBy: h.CreatedBy,
		CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt}
}
