package billing

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Status entitlement.
const (
	StatusPending   = "pending"
	StatusActive    = "active"
	StatusExpired   = "expired"
	StatusCancelled = "cancelled"
)

// Sumber entitlement.
const (
	SourcePayment = "payment"
	SourceManual  = "manual"
	SourceTrial   = "trial"
)

// Jenis invoice.
const (
	KindSubscription = "subscription"
	KindExamEvent    = "exam_event"
	KindExamAddon    = "exam_event_addon"
)

// Status invoice.
const (
	InvoiceUnpaid = "unpaid"
	InvoicePaid   = "paid"
	InvoiceVoid   = "void"
)

// Mode penagihan paket.
const (
	ModeSemester       = "semester"
	ModePerParticipant = "per_participant"
)

// Aturan kuantitas paket (plans.limits.quantity).
const (
	// QuantityFlat: tarif tetap per sekolah (kuantitas 1).
	QuantityFlat = "flat"
	// QuantityActiveStudents: jumlah siswa aktif sekolah saat langganan diajukan, minimal min_quantity.
	QuantityActiveStudents = "active_students"
	// QuantityParticipants: jumlah peserta event ujian (snapshot saat diajukan).
	QuantityParticipants = "participants"
)

// Penyedia pembayaran.
const (
	ProviderManual = "manual"
	ProviderTrial  = "trial"
)

// State produk sebuah sekolah (lihat Evaluate).
const (
	StateActive   = "active"    // entitlement berbayar/manual berlaku
	StateTrial    = "trial"     // masa trial berlaku
	StateGrace    = "grace"     // masa tenggang awal semester
	StateExpired  = "expired"   // pernah aktif, sekarang read-only
	StateNone     = "none"      // belum pernah berlangganan (read-only)
	StatePerEvent = "per_event" // ujian: akses melekat pada event yang lunas
	StateFree     = "free"      // core
)

// Limits adalah isi plans.limits.
type Limits struct {
	// Quantity: flat | active_students | participants.
	Quantity string `json:"quantity" enums:"flat,active_students,participants" example:"active_students"`
	// MinQuantity: kuantitas minimum yang ditagih (mis. minimal 100 siswa).
	MinQuantity int `json:"min_quantity,omitempty" example:"100"`
}

// Plan adalah paket harga sebuah produk.
type Plan struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	Product     string
	Code        string
	Name        string
	Description *string
	BillingMode string
	Price       float64
	Limits      database.JSON `gorm:"type:jsonb"`
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Plan) TableName() string { return "plans" }

// Entitlement adalah hak pakai produk sekolah dalam rentang waktu.
type Entitlement struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID   uuid.UUID `gorm:"type:uuid"`
	Product    string
	PlanID     *uuid.UUID `gorm:"type:uuid"`
	SemesterID *uuid.UUID `gorm:"type:uuid"`
	ValidFrom  time.Time
	// ValidUntil eksklusif; nil hanya untuk jatah trial ujian.
	ValidUntil *time.Time
	Status     string
	Source     string
	InvoiceID  *uuid.UUID `gorm:"type:uuid"`
	Notes      *string
	CreatedBy  *uuid.UUID `gorm:"type:uuid"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (Entitlement) TableName() string { return "entitlements" }

// Invoice adalah tagihan ke sekolah.
type Invoice struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID    uuid.UUID `gorm:"type:uuid"`
	Number      string
	Kind        string
	RefID       uuid.UUID `gorm:"type:uuid"`
	Quantity    int
	UnitPrice   float64
	Amount      float64
	Status      string
	IssuedAt    time.Time
	DueAt       time.Time
	PaidAt      *time.Time
	PaidBy      *uuid.UUID `gorm:"type:uuid"`
	Provider    *string
	ProviderRef *string
	VoidedAt    *time.Time
	VoidReason  *string
	Notes       *string
	Items       database.JSON `gorm:"type:jsonb"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Invoice) TableName() string { return "invoices" }

// InvoiceRow adalah invoice beserta data sekolah untuk tampilan dan PDF.
type InvoiceRow struct {
	Invoice
	SchoolName    string
	SchoolCode    string
	SchoolAddress *string
	SchoolCity    *string
	Timezone      string
}

// Item adalah satu baris rincian invoice (kolom items).
type Item struct {
	Description string  `json:"description" example:"Pembelajaran semester Ganjil 2026/2027"`
	Quantity    int     `json:"quantity" example:"412"`
	UnitPrice   float64 `json:"unit_price" example:"4000"`
	Amount      float64 `json:"amount" example:"1648000"`
	// StudentID: siswa peserta tambahan (invoice exam_event_addon).
	StudentID *uuid.UUID `json:"student_id,omitempty" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// SemesterRef adalah semester sekolah beserta zona waktu sekolah.
type SemesterRef struct {
	ID               uuid.UUID
	Term             int16
	AcademicYearName string
	StartDate        date.Date
	EndDate          date.Date
	Timezone         string
}
