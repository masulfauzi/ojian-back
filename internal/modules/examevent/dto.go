package examevent

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// EventRequest dipakai untuk membuat dan mengubah event. Tanggal YYYY-MM-DD menurut zona waktu
// sekolah; rentang maksimal 31 hari kalender. Tahun pelajaran diambil dari semester.
type EventRequest struct {
	Name       string      `json:"name" validate:"required,min=3,max=200" example:"PAS Ganjil 2026/2027"`
	Category   string      `json:"category" validate:"required,oneof=midterm final school_exam tryout other" example:"final"`
	SemesterID uuid.UUID   `json:"semester_id" validate:"required" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	StartsOn   string      `json:"starts_on" validate:"required,datetime=2006-01-02" example:"2026-11-23"`
	EndsOn     string      `json:"ends_on" validate:"required,datetime=2006-01-02" example:"2026-12-12"`
	ClassIDs   []uuid.UUID `json:"class_ids" validate:"max=300" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type ListQuery struct {
	Page       int
	Limit      int
	SchoolID   *uuid.UUID
	SemesterID *uuid.UUID
	Status     string
	Category   string
	Search     string
}

type ClassResponse struct {
	ID         uuid.UUID `json:"id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name       string    `json:"name" example:"X IPA 1"`
	GradeLevel int16     `json:"grade_level" example:"10"`
}

// SummaryResponse adalah ringkasan event pada detail.
type SummaryResponse struct {
	TargetClasses int `json:"target_classes" example:"12"`
	// ActiveStudents: siswa aktif di kelas sasaran saat ini.
	ActiveStudents int `json:"active_students" example:"412"`
	// RegisteredParticipants: siswa yang terdaftar sebagai peserta event (snapshot + tambahan).
	RegisteredParticipants int `json:"registered_participants" example:"410"`
	PaidParticipants       int `json:"paid_participants" example:"410"`
	// UnregisteredStudents: siswa aktif kelas sasaran yang belum menjadi peserta (perlu tambahan).
	UnregisteredStudents int `json:"unregistered_students" example:"2"`
	Schedules            int `json:"schedules" example:"14"`
	// PricePerParticipant: harga terkunci (setelah diajukan) atau harga berlaku (draft).
	PricePerParticipant float64 `json:"price_per_participant" example:"2500"`
	// EstimatedAmount: draft = siswa aktif × harga berlaku; selain itu = peserta terdaftar × harga terkunci.
	EstimatedAmount float64 `json:"estimated_amount" example:"1030000"`
}

type EventResponse struct {
	ID               uuid.UUID `json:"id" example:"9e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID         uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID   uuid.UUID `json:"academic_year_id" example:"4b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearName string    `json:"academic_year_name" example:"2026/2027"`
	SemesterID       uuid.UUID `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SemesterTerm     int16     `json:"semester_term" example:"1"`
	Name             string    `json:"name" example:"PAS Ganjil 2026/2027"`
	Category         string    `json:"category" example:"final"`
	StartsOn         date.Date `json:"starts_on" swaggertype:"string" example:"2026-11-23"`
	EndsOn           date.Date `json:"ends_on" swaggertype:"string" example:"2026-12-12"`
	Days             int       `json:"days" example:"20"`
	Timezone         string    `json:"timezone" example:"Asia/Jakarta"`
	// Status: draft | awaiting_payment | active | closed | cancelled.
	Status string `json:"status" example:"draft"`
	// IsLegacy: event otomatis untuk jadwal yang dibuat sebelum fitur event.
	IsLegacy            bool       `json:"is_legacy" example:"false"`
	PricePerParticipant *float64   `json:"price_per_participant" example:"2500"`
	PaidParticipants    int        `json:"paid_participants" example:"0"`
	SubmittedAt         *time.Time `json:"submitted_at" example:"2026-11-01T08:00:00+07:00"`
	ActivatedAt         *time.Time `json:"activated_at" example:"2026-11-02T08:00:00+07:00"`
	ClosedAt            *time.Time `json:"closed_at" example:"2026-12-13T00:05:00+07:00"`
	CancelledAt         *time.Time `json:"cancelled_at" example:"2026-11-01T09:00:00+07:00"`
	// CancelReason: alasan pembatalan (oleh sekolah, invoice dibatalkan, atau tidak dibayar).
	CancelReason *string          `json:"cancel_reason" example:"Dibatalkan oleh sekolah"`
	CreatedBy    uuid.UUID        `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatorName  string           `json:"creator_name" example:"Pak Admin"`
	Classes      []ClassResponse  `json:"classes,omitempty"`
	Summary      *SummaryResponse `json:"summary,omitempty"`
	CreatedAt    time.Time        `json:"created_at" example:"2026-10-20T08:00:00+07:00"`
	UpdatedAt    time.Time        `json:"updated_at" example:"2026-10-20T08:00:00+07:00"`
}

type StudentResponse struct {
	StudentID uuid.UUID  `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string     `json:"name" example:"Ahmad Fauzi"`
	NIS       string     `json:"nis" example:"2024001"`
	NISN      string     `json:"nisn" example:"0012345678"`
	ClassID   *uuid.UUID `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName *string    `json:"class_name" example:"X IPA 1"`
	// Source: snapshot (saat diajukan) | addition (tambahan) | legacy.
	Source    string     `json:"source" example:"snapshot"`
	InvoiceID *uuid.UUID `json:"invoice_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedAt time.Time  `json:"created_at" example:"2026-11-01T08:00:00+07:00"`
}

// ---- untuk modul lain (schedule) dan fase penagihan lewat adapter ----

// Info adalah data event yang dibutuhkan modul jadwal.
type Info struct {
	ID             uuid.UUID
	SchoolID       uuid.UUID
	SemesterID     uuid.UUID
	AcademicYearID uuid.UUID
	Name           string
	Status         string
	StartsOn       date.Date
	EndsOn         date.Date
	Timezone       string
	ClassIDs       []uuid.UUID
}

// InvoiceRequest adalah data tagihan event yang diterbitkan saat event diajukan.
type InvoiceRequest struct {
	SchoolID            uuid.UUID
	EventID             uuid.UUID
	EventName           string
	Participants        int
	PricePerParticipant float64
	Amount              float64
}

// IssuedInvoice adalah invoice yang diterbitkan billing. Paid = true bila langsung lunas (jatah trial).
type IssuedInvoice struct {
	ID        uuid.UUID
	Number    string
	UnitPrice float64
	Amount    float64
	Paid      bool
}

// AddonStudent adalah siswa calon peserta tambahan.
type AddonStudent struct {
	ID   uuid.UUID
	Name string
	NIS  string
}

// AddonInvoiceRequest adalah data invoice peserta tambahan.
type AddonInvoiceRequest struct {
	SchoolID            uuid.UUID
	EventID             uuid.UUID
	EventName           string
	PricePerParticipant float64
	Students            []AddonStudent
}

// AddParticipantsRequest: siswa aktif yang belum menjadi peserta event.
type AddParticipantsRequest struct {
	StudentIDs []uuid.UUID `json:"student_ids" validate:"required,min=1,max=500" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// AddonResponse adalah invoice peserta tambahan yang diterbitkan; siswa menjadi peserta setelah lunas.
type AddonResponse struct {
	InvoiceID           uuid.UUID `json:"invoice_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	InvoiceNumber       string    `json:"invoice_number" example:"INV/2026/12/0007"`
	Participants        int       `json:"participants" example:"2"`
	PricePerParticipant float64   `json:"price_per_participant" example:"2000"`
	Amount              float64   `json:"amount" example:"4000"`
}
