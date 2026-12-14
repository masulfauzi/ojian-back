package platform

import (
	"time"

	"github.com/google/uuid"
)

// SchoolQuery adalah filter daftar sekolah dari query string.
type SchoolQuery struct {
	Search    string
	IsActive  *bool
	Product   string
	Trial     string
	HasUnpaid *bool
	Sort      string
	Page      int
	Limit     int
}

// ProductStatus adalah produk berbayar yang aktif saat ini beserta masa berlakunya.
type ProductStatus struct {
	Product    string     `json:"product" example:"learning"`
	Source     string     `json:"source" example:"payment"` // payment | manual | trial
	ValidFrom  time.Time  `json:"valid_from" example:"2026-07-13T00:00:00+07:00"`
	ValidUntil *time.Time `json:"valid_until" example:"2026-12-20T00:00:00+07:00"`
	DaysLeft   *int       `json:"days_left" example:"6"`
}

// TrialStatus: trial administrasi + pembelajaran saat pendaftaran, dan jatah event ujian gratis.
type TrialStatus struct {
	Status             string     `json:"status" example:"active"` // active | expired | none
	EndsAt             *time.Time `json:"ends_at" example:"2026-12-20T00:00:00+07:00"`
	ExamTrialAvailable bool       `json:"exam_trial_available" example:"true"`
}

// SchoolSummary adalah satu baris daftar sekolah konsol platform.
type SchoolSummary struct {
	ID             uuid.UUID       `json:"id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code           string          `json:"code" example:"sman1-jkt"`
	NPSN           *string         `json:"npsn" example:"20100001"`
	Name           string          `json:"name" example:"SMA Negeri 1 Jakarta"`
	EducationLevel string          `json:"education_level" example:"SMA"`
	City           *string         `json:"city" example:"Jakarta Pusat"`
	Province       *string         `json:"province" example:"DKI Jakarta"`
	IsActive       bool            `json:"is_active" example:"true"`
	CreatedAt      time.Time       `json:"created_at" example:"2026-07-01T08:00:00Z"`
	Products       []ProductStatus `json:"products"`
	Trial          TrialStatus     `json:"trial"`
	Students       int             `json:"students" example:"640"`
	Teachers       int             `json:"teachers" example:"48"`
	// LastActivityAt: login terakhir pengguna sekolah mana pun.
	LastActivityAt *time.Time `json:"last_activity_at" example:"2026-12-14T07:12:00Z"`
	UnpaidInvoices int        `json:"unpaid_invoices" example:"1"`
	UnpaidTotal    float64    `json:"unpaid_total" example:"400000"`
}

// EntitlementItem adalah satu entitlement (riwayat sekolah atau langganan yang akan berakhir).
type EntitlementItem struct {
	ID            uuid.UUID  `json:"id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID      uuid.UUID  `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolName    string     `json:"school_name" example:"SMA Negeri 1 Jakarta"`
	Product       string     `json:"product" example:"admin"`
	Source        string     `json:"source" example:"payment"`
	Status        string     `json:"status" example:"active"`
	ValidFrom     time.Time  `json:"valid_from" example:"2026-07-13T00:00:00+07:00"`
	ValidUntil    *time.Time `json:"valid_until" example:"2026-12-20T00:00:00+07:00"`
	PlanName      *string    `json:"plan_name" example:"Administrasi per Semester"`
	InvoiceNumber *string    `json:"invoice_number" example:"INV/2026/07/0001"`
	Notes         *string    `json:"notes" example:"Kompensasi gangguan"`
}

type InvoiceItem struct {
	ID       uuid.UUID  `json:"id" example:"7b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Number   string     `json:"number" example:"INV/2026/07/0001"`
	Kind     string     `json:"kind" example:"subscription"`
	Product  string     `json:"product" example:"learning"`
	Amount   float64    `json:"amount" example:"400000"`
	Status   string     `json:"status" example:"unpaid"`
	IssuedAt time.Time  `json:"issued_at" example:"2026-07-13T08:00:00Z"`
	DueAt    time.Time  `json:"due_at" example:"2026-07-27T08:00:00Z"`
	PaidAt   *time.Time `json:"paid_at" example:"2026-07-14T08:00:00Z"`
}

type EventItem struct {
	ID               uuid.UUID `json:"id" example:"8b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID         uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolName       string    `json:"school_name" example:"SMA Negeri 1 Jakarta"`
	Name             string    `json:"name" example:"PAS Ganjil 2026"`
	Category         string    `json:"category" example:"final"`
	Status           string    `json:"status" example:"active"`
	StartsOn         string    `json:"starts_on" example:"2026-12-07"`
	EndsOn           string    `json:"ends_on" example:"2026-12-12"`
	Participants     int       `json:"participants" example:"640"`
	PaidParticipants int       `json:"paid_participants" example:"640"`
}

// EventsSummary: jumlah event per status (tanpa event legacy) dan event terbaru.
type EventsSummary struct {
	ByStatus map[string]int `json:"by_status"`
	Recent   []EventItem    `json:"recent"`
}

// UsageResponse: pemakaian sekolah pada tahun kalender berjalan (WIB).
type UsageResponse struct {
	Year               int     `json:"year" example:"2026"`
	ActiveStudents     int     `json:"active_students" example:"640"`
	Teachers           int     `json:"teachers" example:"48"`
	Users              int     `json:"users" example:"700"`
	EventsThisYear     int     `json:"events_this_year" example:"2"`
	ParticipantsBilled int     `json:"participants_billed" example:"1280"`
	PaidThisYear       float64 `json:"paid_this_year" example:"3560000"`
}

// SchoolDetail adalah detail sekolah konsol platform.
type SchoolDetail struct {
	SchoolSummary
	Timezone     string            `json:"timezone" example:"Asia/Jakarta"`
	Entitlements []EntitlementItem `json:"entitlements"`
	// Invoices: 50 invoice terbaru.
	Invoices   []InvoiceItem `json:"invoices"`
	ExamEvents EventsSummary `json:"exam_events"`
	Usage      UsageResponse `json:"usage"`
}

// UpdateSchoolRequest mengaktifkan atau menonaktifkan sekolah (sekolah nonaktif tidak dapat login).
type UpdateSchoolRequest struct {
	IsActive *bool  `json:"is_active" validate:"required" example:"false"`
	Reason   string `json:"reason" validate:"omitempty,max=500" example:"Permintaan kepala sekolah"`
}

type SchoolCounts struct {
	Total    int `json:"total" example:"25"`
	Active   int `json:"active" example:"24"`
	Inactive int `json:"inactive" example:"1"`
	// Trial: sekolah dengan trial administrasi/pembelajaran yang masih berjalan.
	Trial int `json:"trial" example:"6"`
}

// PayingCounts: sekolah berbayar per produk. Administrasi/pembelajaran: langganan berbayar yang aktif
// saat ini; ujian: punya invoice event lunas (> Rp0) di semester berjalan.
type PayingCounts struct {
	Admin    int `json:"admin" example:"10"`
	Learning int `json:"learning" example:"8"`
	Exam     int `json:"exam" example:"12"`
}

type Revenue struct {
	// MonthStart dan SemesterStart (WIB): semester Januari–Juni atau Juli–Desember.
	MonthStart        time.Time          `json:"month_start" example:"2026-12-01T00:00:00+07:00"`
	SemesterStart     time.Time          `json:"semester_start" example:"2026-07-01T00:00:00+07:00"`
	Month             float64            `json:"month" example:"2500000"`
	Semester          float64            `json:"semester" example:"18000000"`
	MonthByProduct    map[string]float64 `json:"month_by_product"`
	SemesterByProduct map[string]float64 `json:"semester_by_product"`
}

type Unpaid struct {
	Count        int     `json:"count" example:"4"`
	Total        float64 `json:"total" example:"1600000"`
	OverdueCount int     `json:"overdue_count" example:"1"`
	OverdueTotal float64 `json:"overdue_total" example:"400000"`
}

type ExamActivity struct {
	ActiveNow int `json:"active_now" example:"3"`
	// Upcoming: event aktif/menunggu pembayaran yang mulai dalam 30 hari ke depan.
	Upcoming int `json:"upcoming" example:"5"`
	// ParticipantsNext: peserta berbayar event aktif yang berjalan atau mulai dalam 30 hari ke depan.
	ParticipantsNext int `json:"participants_next" example:"4200"`
}

// Dashboard adalah ringkasan konsol platform.
type Dashboard struct {
	GeneratedAt time.Time    `json:"generated_at" example:"2026-12-14T08:00:00Z"`
	Schools     SchoolCounts `json:"schools"`
	Paying      PayingCounts `json:"paying"`
	Revenue     Revenue      `json:"revenue"`
	Unpaid      Unpaid       `json:"unpaid"`
	Exams       ExamActivity `json:"exams"`
	// Expiring: langganan aktif yang berakhir dalam 30 hari ke depan (termasuk trial).
	Expiring []EntitlementItem `json:"expiring"`
}

// ExamCalendar: event lintas sekolah dan perkiraan beban harian/per jam.
type ExamCalendar struct {
	From     string        `json:"from" example:"2026-12-14"`
	To       string        `json:"to" example:"2027-01-13"`
	Timezone string        `json:"timezone" example:"Asia/Jakarta"`
	Events   []EventItem   `json:"events"`
	Days     []DayForecast `json:"days"`
	// Peak: hari dan jam dengan perkiraan peserta serentak terbesar dalam rentang (nil bila kosong).
	Peak *Peak `json:"peak"`
}

type Peak struct {
	Date         string    `json:"date" example:"2026-12-15"`
	Hour         time.Time `json:"hour" example:"2026-12-15T07:00:00+07:00"`
	Participants int       `json:"participants" example:"620"`
}
