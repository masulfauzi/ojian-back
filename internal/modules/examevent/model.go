package examevent

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	StatusDraft           = "draft"
	StatusAwaitingPayment = "awaiting_payment"
	StatusActive          = "active"
	StatusClosed          = "closed"
	StatusCancelled       = "cancelled"

	// Alasan pembatalan (exam_events.cancel_reason).
	ReasonCancelledBySchool = "Dibatalkan oleh sekolah"
	ReasonUnpaidExpired     = "Tagihan tidak dibayar sampai tanggal selesai event lewat"

	SourceSnapshot = "snapshot"
	SourceAddition = "addition"

	// MaxSpanDays: ends_on - starts_on paling banyak 30 hari (31 hari kalender inklusif),
	// sama dengan constraint ee_span_check.
	MaxSpanDays = 30
)

// Categories adalah jenis ujian yang boleh dipakai event (ee_category_check).
var Categories = []string{"midterm", "final", "school_exam", "tryout", "other"}

// Event adalah event ujian resmi; semua jadwal ujian berada di dalam satu event.
type Event struct {
	ID                  uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID            uuid.UUID `gorm:"type:uuid"`
	AcademicYearID      uuid.UUID `gorm:"type:uuid"`
	SemesterID          uuid.UUID `gorm:"type:uuid"`
	Name                string
	Category            string
	StartsOn            date.Date `gorm:"type:date"`
	EndsOn              date.Date `gorm:"type:date"`
	Status              string
	IsLegacy            bool
	PricePerParticipant *float64
	PaidParticipants    int
	SubmittedAt         *time.Time
	ActivatedAt         *time.Time
	ClosedAt            *time.Time
	CancelledAt         *time.Time
	CancelReason        *string
	CreatedBy           uuid.UUID `gorm:"type:uuid"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (Event) TableName() string { return "exam_events" }

// EventRow adalah event beserta data tampilan dari tabel lain.
type EventRow struct {
	Event
	AcademicYearName string
	SemesterTerm     int16
	CreatorName      string
	Timezone         string
}

type EventClass struct {
	EventID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	ClassID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
}

func (EventClass) TableName() string { return "exam_event_classes" }

type ClassRef struct {
	ID         uuid.UUID
	Name       string
	GradeLevel int16
}

// Counts adalah ringkasan angka sebuah event.
type Counts struct {
	TargetClasses int
	// ActiveStudents: siswa aktif di kelas sasaran saat ini (dasar tagihan saat diajukan).
	ActiveStudents int
	// Registered: siswa di exam_event_students (snapshot + tambahan).
	Registered int
	// Unregistered: siswa aktif kelas sasaran yang belum menjadi peserta event.
	Unregistered int
	// Schedules: jadwal yang tidak dibatalkan.
	Schedules int
}

// StudentRow adalah peserta event beserta identitas siswa.
type StudentRow struct {
	StudentID uuid.UUID
	Name      string
	NIS       string `gorm:"column:nis"`
	NISN      string `gorm:"column:nisn"`
	ClassID   *uuid.UUID
	ClassName *string
	Source    string
	InvoiceID *uuid.UUID
	CreatedAt time.Time
}

// StudentLabel adalah nama dan NIS siswa (rincian invoice peserta tambahan).
type StudentLabel struct {
	ID   uuid.UUID
	Name string
	NIS  string `gorm:"column:nis"`
}
