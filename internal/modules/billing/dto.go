package billing

import (
	"time"

	"github.com/google/uuid"
)

// ---- paket ----

// PlanRequest dipakai untuk membuat dan mengubah paket. Produk dan mode penagihan tidak bisa diubah.
type PlanRequest struct {
	Product     string  `json:"product" validate:"required,oneof=admin learning exam" example:"learning"`
	Code        string  `json:"code" validate:"required,min=2,max=50" example:"learning-semester"`
	Name        string  `json:"name" validate:"required,min=3,max=150" example:"Pembelajaran per Semester"`
	Description *string `json:"description" validate:"omitempty,max=2000" example:"Per siswa aktif per semester"`
	Price       float64 `json:"price" validate:"gte=0" example:"4000"`
	Limits      Limits  `json:"limits"`
	IsActive    *bool   `json:"is_active" example:"true"`
}

type PlanResponse struct {
	ID          uuid.UUID `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Product     string    `json:"product" example:"learning"`
	Code        string    `json:"code" example:"learning-semester"`
	Name        string    `json:"name" example:"Pembelajaran per Semester"`
	Description *string   `json:"description" example:"Per siswa aktif per semester"`
	// BillingMode: semester (admin, learning) | per_participant (exam).
	BillingMode string    `json:"billing_mode" example:"semester"`
	Price       float64   `json:"price" example:"4000"`
	Limits      Limits    `json:"limits"`
	IsActive    bool      `json:"is_active" example:"true"`
	CreatedAt   time.Time `json:"created_at" example:"2026-12-01T08:00:00Z"`
	UpdatedAt   time.Time `json:"updated_at" example:"2026-12-01T08:00:00Z"`
}

// ---- status produk & entitlement ----

// ProductStatusResponse adalah status satu produk untuk sekolah.
type ProductStatusResponse struct {
	Product string `json:"product" example:"learning"`
	// Active: write diizinkan. Bila false, modul produk read-only (lihat tetap bisa).
	Active bool `json:"active" example:"true"`
	// State: active | trial | grace | expired | none | per_event (ujian) | free (core).
	State      string     `json:"state" example:"trial"`
	ValidUntil *time.Time `json:"valid_until" example:"2027-01-13T08:00:00+07:00"`
	GraceUntil *time.Time `json:"grace_until" example:"2027-01-18T00:00:00+07:00"`
	// Entitlement yang sedang berlaku (bila ada).
	Current *EntitlementResponse `json:"current,omitempty"`
	// Pending: langganan semester aktif yang menunggu pembayaran (bila ada).
	Pending *EntitlementResponse `json:"pending,omitempty"`
	// Ujian: jatah trial event gratis yang belum dipakai dan batas pesertanya.
	ExamTrialAvailable       bool `json:"exam_trial_available,omitempty" example:"true"`
	ExamTrialMaxParticipants int  `json:"exam_trial_max_participants,omitempty" example:"50"`
	// Plan: paket aktif produk ini (harga berlaku), bila ada.
	Plan *PlanResponse `json:"plan,omitempty"`
}

type EntitlementResponse struct {
	ID         uuid.UUID  `json:"id" example:"2d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID   uuid.UUID  `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolName string     `json:"school_name" example:"SMA Negeri 1 Jakarta"`
	Product    string     `json:"product" example:"learning"`
	PlanID     *uuid.UUID `json:"plan_id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	PlanName   *string    `json:"plan_name" example:"Pembelajaran per Semester"`
	SemesterID *uuid.UUID `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// SemesterLabel mis. "Ganjil 2026/2027".
	SemesterLabel *string    `json:"semester_label" example:"Ganjil 2026/2027"`
	ValidFrom     time.Time  `json:"valid_from" example:"2026-07-13T00:00:00+07:00"`
	ValidUntil    *time.Time `json:"valid_until" example:"2026-12-20T00:00:00+07:00"`
	// Status: pending | active | expired | cancelled.
	Status string `json:"status" example:"active"`
	// Source: payment | manual | trial.
	Source    string     `json:"source" example:"payment"`
	InvoiceID *uuid.UUID `json:"invoice_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Notes     *string    `json:"notes" example:"Kompensasi gangguan layanan"`
	CreatedAt time.Time  `json:"created_at" example:"2026-07-01T08:00:00+07:00"`
}

// SubscriptionRequest: sekolah mengajukan langganan semester untuk produk administrasi/pembelajaran.
type SubscriptionRequest struct {
	Product string `json:"product" validate:"required,oneof=admin learning" example:"learning"`
	// SemesterID: kosong = semester aktif sekolah.
	SemesterID *uuid.UUID `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type SubscriptionResponse struct {
	Entitlement EntitlementResponse `json:"entitlement"`
	Invoice     InvoiceResponse     `json:"invoice"`
}

// GrantRequest: pengguna platform memberi hak pakai manual (kompensasi, pilot, dll.).
// Isi semester_id ATAU valid_from + valid_until (YYYY-MM-DD, zona waktu sekolah, inklusif).
type GrantRequest struct {
	SchoolID   uuid.UUID  `json:"school_id" validate:"required" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Product    string     `json:"product" validate:"required,oneof=admin learning" example:"learning"`
	SemesterID *uuid.UUID `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ValidFrom  string     `json:"valid_from" validate:"omitempty,datetime=2006-01-02" example:"2026-07-13"`
	ValidUntil string     `json:"valid_until" validate:"omitempty,datetime=2006-01-02" example:"2026-12-19"`
	Notes      string     `json:"notes" validate:"omitempty,max=1000" example:"Sekolah pilot"`
}

type CancelEntitlementRequest struct {
	Reason string `json:"reason" validate:"omitempty,max=1000" example:"Salah input"`
}

// ---- invoice ----

type InvoiceResponse struct {
	ID         uuid.UUID `json:"id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID   uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolName string    `json:"school_name" example:"SMA Negeri 1 Jakarta"`
	Number     string    `json:"number" example:"INV/2026/12/0001"`
	// Kind: subscription | exam_event | exam_event_addon.
	Kind string `json:"kind" example:"exam_event"`
	// RefID: entitlement (subscription) atau event ujian.
	RefID     uuid.UUID `json:"ref_id" example:"9e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Quantity  int       `json:"quantity" example:"412"`
	UnitPrice float64   `json:"unit_price" example:"2000"`
	Amount    float64   `json:"amount" example:"824000"`
	// Status: unpaid | paid | void.
	Status      string     `json:"status" example:"unpaid"`
	IssuedAt    time.Time  `json:"issued_at" example:"2026-12-01T08:00:00+07:00"`
	DueAt       time.Time  `json:"due_at" example:"2026-12-15T08:00:00+07:00"`
	PaidAt      *time.Time `json:"paid_at" example:"2026-12-03T10:00:00+07:00"`
	PaidBy      *uuid.UUID `json:"paid_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Provider    *string    `json:"provider" example:"manual"`
	ProviderRef *string    `json:"provider_ref" example:"TRF-20261203-001"`
	VoidedAt    *time.Time `json:"voided_at" example:"2026-12-04T10:00:00+07:00"`
	VoidReason  *string    `json:"void_reason" example:"Event dibatalkan"`
	Notes       *string    `json:"notes" example:"Transfer BRI"`
	Items       []Item     `json:"items"`
}

// MarkPaidRequest: konfirmasi pembayaran manual oleh pengguna platform. Idempoten: invoice yang
// sudah lunas dikembalikan apa adanya.
type MarkPaidRequest struct {
	// ProviderRef: nomor bukti transfer (opsional, unik bila diisi).
	ProviderRef string `json:"provider_ref" validate:"omitempty,max=100" example:"TRF-20261203-001"`
	// PaidAt: waktu bayar (RFC3339); kosong = sekarang.
	PaidAt *time.Time `json:"paid_at" example:"2026-12-03T10:00:00+07:00"`
	Notes  string     `json:"notes" validate:"omitempty,max=1000" example:"Transfer BRI a.n. Bendahara"`
}

type VoidRequest struct {
	Reason string `json:"reason" validate:"required,min=3,max=1000" example:"Salah hitung peserta"`
}

type InvoiceQuery struct {
	Page     int
	Limit    int
	SchoolID *uuid.UUID
	Status   string
	Kind     string
	// ExamEventID: hanya invoice event ujian ini (awal dan peserta tambahan).
	ExamEventID *uuid.UUID
	Search      string
	From        string
	To          string
}

type EntitlementQuery struct {
	Page     int
	Limit    int
	SchoolID *uuid.UUID
	Product  string
	Status   string
}

// ---- untuk modul examevent lewat adapter ----

// EventInvoiceInput adalah tagihan awal event ujian.
type EventInvoiceInput struct {
	SchoolID            uuid.UUID
	EventID             uuid.UUID
	EventName           string
	Participants        int
	PricePerParticipant float64
}

// IssuedInvoice: hasil penerbitan invoice event. Paid = true bila langsung lunas (jatah trial).
type IssuedInvoice struct {
	ID        uuid.UUID
	Number    string
	UnitPrice float64
	Amount    float64
	Paid      bool
}

// AddonStudent adalah siswa yang diminta menjadi peserta tambahan.
type AddonStudent struct {
	ID   uuid.UUID
	Name string
	NIS  string
}

type AddonInvoiceInput struct {
	SchoolID            uuid.UUID
	EventID             uuid.UUID
	EventName           string
	PricePerParticipant float64
	Students            []AddonStudent
}

// PaymentInstructionsRequest mengganti instruksi pembayaran manual (transfer bank).
type PaymentInstructionsRequest struct {
	BankName            string  `json:"bank_name" validate:"required,max=100" example:"BANK BRI"`
	AccountNumber       string  `json:"account_number" validate:"required,max=50" example:"0123-01-000123-30-1"`
	AccountHolder       string  `json:"account_holder" validate:"required,max=150" example:"PT Mulang Indonesia"`
	ConfirmationContact string  `json:"confirmation_contact" validate:"required,max=50" example:"0812-3456-7890"`
	ConfirmationEmail   *string `json:"confirmation_email" validate:"omitempty,max=150" example:"tagihan@mulang.id"`
	Notes               *string `json:"notes" validate:"omitempty,max=2000" example:"Cantumkan nomor invoice pada berita transfer."`
}

// PaymentInstructionsResponse adalah instruksi pembayaran manual. updated_by hanya untuk pengguna platform.
type PaymentInstructionsResponse struct {
	BankName            string     `json:"bank_name" example:"BANK BRI"`
	AccountNumber       string     `json:"account_number" example:"0123-01-000123-30-1"`
	AccountHolder       string     `json:"account_holder" example:"PT Mulang Indonesia"`
	ConfirmationContact string     `json:"confirmation_contact" example:"0812-3456-7890"`
	ConfirmationEmail   *string    `json:"confirmation_email" example:"tagihan@mulang.id"`
	Notes               *string    `json:"notes" example:"Cantumkan nomor invoice pada berita transfer."`
	UpdatedBy           *uuid.UUID `json:"updated_by,omitempty" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	UpdatedAt           time.Time  `json:"updated_at" example:"2026-12-14T08:00:00Z"`
}
