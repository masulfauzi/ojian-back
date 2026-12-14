package attendance

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// ---- siswa ----

type WindowView struct {
	OpensAt     string `json:"opens_at" example:"05:30"`
	OnTimeUntil string `json:"on_time_until" example:"07:00"`
	ClosesAt    string `json:"closes_at" example:"09:00"`
}

type RecordView struct {
	Date           date.Date  `json:"date" swaggertype:"string" example:"2026-10-19"`
	Status         string     `json:"status" example:"late"`
	Source         string     `json:"source" example:"selfie"`
	CheckedInAt    *time.Time `json:"checked_in_at" example:"2026-10-19T07:12:03+07:00"`
	LateMinutes    *int16     `json:"late_minutes" example:"12"`
	WithinGeofence *bool      `json:"within_geofence" example:"true"`
}

type LeaveView struct {
	ID        uuid.UUID `json:"id" example:"4c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	LeaveType string    `json:"leave_type" example:"sick"`
	StartDate date.Date `json:"start_date" swaggertype:"string" example:"2026-10-19"`
	EndDate   date.Date `json:"end_date" swaggertype:"string" example:"2026-10-21"`
}

// TodayResponse: state = not_school_day | not_open | open | closed | done.
type TodayResponse struct {
	Date          date.Date   `json:"date" swaggertype:"string" example:"2026-10-19"`
	IsSchoolDay   bool        `json:"is_school_day" example:"true"`
	State         string      `json:"state" example:"open"`
	Window        WindowView  `json:"window"`
	RequireSelfie bool        `json:"require_selfie" example:"true"`
	GeofenceMode  string      `json:"geofence_mode" example:"enforce"`
	ServerTime    time.Time   `json:"server_time" example:"2026-10-19T06:45:00+07:00"`
	Record        *RecordView `json:"record"`
	Leave         *LeaveView  `json:"leave"`
}

// CheckInInput diisi handler dari multipart.
type CheckInInput struct {
	Latitude, Longitude, Accuracy *float64
	Selfie                        []byte
	SelfieSize                    int64
	IP, UserAgent                 string
}

type CheckInResponse struct {
	Date             date.Date `json:"date" swaggertype:"string" example:"2026-10-19"`
	Status           string    `json:"status" example:"late"`
	LateMinutes      *int16    `json:"late_minutes" example:"12"`
	CheckedInAt      time.Time `json:"checked_in_at" example:"2026-10-19T07:12:03+07:00"`
	WithinGeofence   *bool     `json:"within_geofence" example:"true"`
	AlreadyCheckedIn bool      `json:"already_checked_in" example:"false"`
}

type MonthlySummary struct {
	SchoolDays        int     `json:"school_days" example:"15"`
	Present           int     `json:"present" example:"10"`
	Late              int     `json:"late" example:"2"`
	Excused           int     `json:"excused" example:"1"`
	Sick              int     `json:"sick" example:"1"`
	Absent            int     `json:"absent" example:"1"`
	AttendancePercent float64 `json:"attendance_percent" example:"80"`
}

type MonthlyDay struct {
	Date date.Date `json:"date" swaggertype:"string" example:"2026-10-01"`
	// Status null: hari ini dan belum presensi.
	Status      *string    `json:"status" example:"present"`
	Source      *string    `json:"source" example:"selfie"`
	CheckedInAt *time.Time `json:"checked_in_at" example:"2026-10-01T06:41:10+07:00"`
	LateMinutes *int16     `json:"late_minutes" example:"10"`
}

type MonthlyResponse struct {
	Month   string         `json:"month" example:"2026-10"`
	Student *StudentView   `json:"student,omitempty"`
	Summary MonthlySummary `json:"summary"`
	Days    []MonthlyDay   `json:"days"`
}

type StudentView struct {
	ID        uuid.UUID `json:"id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"Siti Aminah"`
	NIS       string    `json:"nis" example:"2026001"`
	ClassName string    `json:"class_name" example:"X-1"`
}

// ---- admin ----

type RecordsQuery struct {
	SchoolID *uuid.UUID
	Date     string
	ClassID  *uuid.UUID
	// Status: present | late | excused | sick | absent | none (belum presensi).
	Status string
	Search string
	Page   int
	Limit  int
}

type DailyItem struct {
	StudentID      uuid.UUID  `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	NIS            string     `json:"nis" example:"2026001"`
	Name           string     `json:"name" example:"Siti Aminah"`
	ClassID        uuid.UUID  `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName      string     `json:"class_name" example:"X-1"`
	Status         *string    `json:"status" example:"present"`
	Source         *string    `json:"source" example:"selfie"`
	CheckedInAt    *time.Time `json:"checked_in_at" example:"2026-10-19T06:41:10+07:00"`
	LateMinutes    *int16     `json:"late_minutes" example:"0"`
	WithinGeofence *bool      `json:"within_geofence" example:"true"`
	HasSelfie      bool       `json:"has_selfie" example:"true"`
}

// CorrectionRequest: koreksi atau tambah presensi manual (source = admin).
type CorrectionRequest struct {
	Status string `json:"status" validate:"required,oneof=present late excused sick absent" example:"late"`
	// LateMinutes wajib (minimal 1) bila status late.
	LateMinutes *int16 `json:"late_minutes" validate:"omitempty,min=1,max=1440" example:"15"`
	Note        string `json:"note" validate:"omitempty,max=1000" example:"Ponsel rusak, presensi dicatat manual"`
	Reason      string `json:"reason" validate:"required,min=3,max=1000" example:"Konfirmasi wali kelas"`
}

type DeleteRequest struct {
	Reason string `json:"reason" validate:"required,min=3,max=1000" example:"Salah input"`
}

type SignedURLResponse struct {
	URL       string    `json:"url" example:"http://localhost:9000/exam-media/selfie/...&X-Amz-Signature=..."`
	ExpiresAt time.Time `json:"expires_at" example:"2026-10-19T07:20:00Z"`
}

type UnassignedItem struct {
	StudentID uuid.UUID `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	NIS       string    `json:"nis" example:"2026001"`
	NISN      string    `json:"nisn" example:"0012345678"`
	Name      string    `json:"name" example:"Siti Aminah"`
}

type ClassSummary struct {
	ClassID   uuid.UUID `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName string    `json:"class_name" example:"X-1"`
	Total     int       `json:"total" example:"32"`
	Present   int       `json:"present" example:"25"`
	Late      int       `json:"late" example:"3"`
	Excused   int       `json:"excused" example:"1"`
	Sick      int       `json:"sick" example:"1"`
	Absent    int       `json:"absent" example:"0"`
	NotYet    int       `json:"not_yet" example:"2"`
}

type SummaryResponse struct {
	Date        date.Date      `json:"date" swaggertype:"string" example:"2026-10-19"`
	IsSchoolDay bool           `json:"is_school_day" example:"true"`
	Classes     []ClassSummary `json:"classes"`
}

type ClassReportItem struct {
	StudentID         uuid.UUID `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	NIS               string    `json:"nis" example:"2026001"`
	Name              string    `json:"name" example:"Siti Aminah"`
	Present           int       `json:"present" example:"10"`
	Late              int       `json:"late" example:"2"`
	Excused           int       `json:"excused" example:"1"`
	Sick              int       `json:"sick" example:"1"`
	Absent            int       `json:"absent" example:"1"`
	SchoolDays        int       `json:"school_days" example:"15"`
	AttendancePercent float64   `json:"attendance_percent" example:"80"`
}

type ClassReportResponse struct {
	Month     string            `json:"month" example:"2026-10"`
	ClassID   uuid.UUID         `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName string            `json:"class_name" example:"X-1"`
	Students  []ClassReportItem `json:"students"`
}

type SettingsRequest struct {
	SchoolID           *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	WorkDays           []int16    `json:"work_days" validate:"required,min=1,max=7" example:"1,2,3,4,5"`
	OpensAt            string     `json:"opens_at" validate:"required" example:"05:30"`
	OnTimeUntil        string     `json:"on_time_until" validate:"required" example:"07:00"`
	ClosesAt           string     `json:"closes_at" validate:"required" example:"09:00"`
	RequireSelfie      bool       `json:"require_selfie" example:"true"`
	GeofenceMode       string     `json:"geofence_mode" validate:"required,oneof=off flag enforce" example:"enforce"`
	Latitude           *float64   `json:"latitude" validate:"omitempty,min=-90,max=90" example:"-6.200000"`
	Longitude          *float64   `json:"longitude" validate:"omitempty,min=-180,max=180" example:"106.816666"`
	GeofenceRadiusM    *int       `json:"geofence_radius_m" validate:"omitempty,min=10,max=5000" example:"150"`
	MaxGPSAccuracyM    int16      `json:"max_gps_accuracy_m" validate:"required,min=10,max=1000" example:"100"`
	SelfieRetentionDay int16      `json:"selfie_retention_days" validate:"required,min=7,max=365" example:"30"`
	LeaveProofRequired bool       `json:"leave_proof_required" example:"true"`
	LeaveMaxDays       int16      `json:"leave_max_days" validate:"required,min=1,max=90" example:"14"`
	LeaveBackdateDays  *int16     `json:"leave_backdate_days" validate:"required,min=0,max=30" example:"3"`
}

type SettingsResponse struct {
	SchoolID            uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Timezone            string    `json:"timezone" example:"Asia/Jakarta"`
	WorkDays            []int16   `json:"work_days" example:"1,2,3,4,5"`
	OpensAt             string    `json:"opens_at" example:"05:30"`
	OnTimeUntil         string    `json:"on_time_until" example:"07:00"`
	ClosesAt            string    `json:"closes_at" example:"09:00"`
	RequireSelfie       bool      `json:"require_selfie" example:"true"`
	GeofenceMode        string    `json:"geofence_mode" example:"off"`
	Latitude            *float64  `json:"latitude" example:"-6.200000"`
	Longitude           *float64  `json:"longitude" example:"106.816666"`
	GeofenceRadiusM     *int      `json:"geofence_radius_m" example:"150"`
	MaxGPSAccuracyM     int16     `json:"max_gps_accuracy_m" example:"100"`
	SelfieRetentionDays int16     `json:"selfie_retention_days" example:"30"`
	LeaveProofRequired  bool      `json:"leave_proof_required" example:"true"`
	LeaveMaxDays        int16     `json:"leave_max_days" example:"14"`
	LeaveBackdateDays   int16     `json:"leave_backdate_days" example:"3"`
	UpdatedAt           time.Time `json:"updated_at" example:"2026-10-01T08:00:00+07:00"`
}

// ---- untuk modul leave (lewat adapter) ----

// ApplyLeaveInput mewujudkan izin yang disetujui menjadi baris presensi.
type ApplyLeaveInput struct {
	SchoolID  uuid.UUID
	LeaveID   uuid.UUID
	StudentID uuid.UUID
	LeaveType string // permission | sick
	StartDate date.Date
	EndDate   date.Date
	ActorID   uuid.UUID
}

// RevokeLeaveInput membatalkan dampak izin yang sudah disetujui.
type RevokeLeaveInput struct {
	SchoolID  uuid.UUID
	LeaveID   uuid.UUID
	StudentID uuid.UUID
	ActorID   uuid.UUID
	Reason    string
}

// LeaveSettings adalah aturan pengajuan izin untuk modul leave.
type LeaveSettings struct {
	ProofRequired bool
	MaxDays       int
	BackdateDays  int
	Timezone      string
}
