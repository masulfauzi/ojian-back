package leave

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type CreateRequest struct {
	LeaveType string      `json:"leave_type" validate:"required,oneof=permission sick" example:"sick"`
	StartDate string      `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-10-20"`
	EndDate   string      `json:"end_date" validate:"required,datetime=2006-01-02" example:"2026-10-22"`
	Reason    string      `json:"reason" validate:"required,max=1000" example:"Demam, sesuai surat dokter terlampir."`
	MediaIDs  []uuid.UUID `json:"media_ids" validate:"max=3" example:"00000000-0000-0000-0000-000000000001"`
}

type DecisionRequest struct {
	Note string `json:"note" validate:"omitempty,max=1000" example:"Surat dokter sesuai"`
}

type ListQuery struct {
	SchoolID *uuid.UUID
	Status   string
	ClassID  *uuid.UUID
	Search   string
	DateFrom string
	DateTo   string
	Page     int
	Limit    int
}

type StudentView struct {
	ID        uuid.UUID `json:"id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"Siti Aminah"`
	NIS       string    `json:"nis" example:"2026001"`
	ClassName *string   `json:"class_name" example:"X-1"`
}

type FileView struct {
	MediaID      uuid.UUID `json:"media_id" example:"00000000-0000-0000-0000-000000000001"`
	OriginalName string    `json:"original_name" example:"surat-dokter.pdf"`
	MimeType     string    `json:"mime_type" example:"application/pdf"`
	SizeBytes    int64     `json:"size_bytes" example:"204800"`
}

type LeaveResponse struct {
	ID           uuid.UUID   `json:"id" example:"4c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Student      StudentView `json:"student"`
	LeaveType    string      `json:"leave_type" example:"sick"`
	StartDate    date.Date   `json:"start_date" swaggertype:"string" example:"2026-10-20"`
	EndDate      date.Date   `json:"end_date" swaggertype:"string" example:"2026-10-22"`
	Days         int         `json:"days" example:"3"`
	Reason       string      `json:"reason" example:"Demam, sesuai surat dokter terlampir."`
	Status       string      `json:"status" example:"pending"`
	Files        []FileView  `json:"files"`
	FileCount    int         `json:"file_count" example:"1"`
	SubmittedAt  time.Time   `json:"submitted_at" example:"2026-10-19T19:00:00+07:00"`
	DecidedBy    *string     `json:"decided_by" example:"Bu Ani (Admin Presensi)"`
	DecidedAt    *time.Time  `json:"decided_at" example:"2026-10-20T07:30:00+07:00"`
	DecisionNote *string     `json:"decision_note" example:"Surat dokter sesuai"`
	CancelledBy  *string     `json:"cancelled_by" example:"Siti Aminah"`
	CancelledAt  *time.Time  `json:"cancelled_at" example:"2026-10-20T07:30:00+07:00"`
	CancelNote   *string     `json:"cancel_note" example:"Salah tanggal"`
	// AppliedDays: jumlah hari presensi yang diwujudkan (hanya pada respons persetujuan).
	AppliedDays *int `json:"applied_days,omitempty" example:"3"`
}

type FileURLResponse struct {
	URL       string    `json:"url" example:"http://localhost:9000/exam-media/...&X-Amz-Signature=..."`
	ExpiresAt time.Time `json:"expires_at" example:"2026-10-20T07:35:00Z"`
}
