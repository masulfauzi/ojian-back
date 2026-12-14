package journal

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type JournalRequest struct {
	JournalDate string    `json:"journal_date" validate:"required,datetime=2006-01-02" example:"2026-10-19"`
	PeriodFrom  int16     `json:"period_from" validate:"required" example:"1"`
	PeriodTo    int16     `json:"period_to" validate:"required" example:"2"`
	ClassID     uuid.UUID `json:"class_id" validate:"required" example:"00000000-0000-0000-0000-000000000001"`
	SubjectID   uuid.UUID `json:"subject_id" validate:"required" example:"00000000-0000-0000-0000-000000000002"`
	Topic       string    `json:"topic" validate:"required,max=4000" example:"Pengantar basis data relasional: tabel, baris, dan kunci utama."`
	Notes       string    `json:"notes" validate:"omitempty,max=4000" example:"Praktikum dilanjutkan pertemuan berikutnya."`
}

// SemesterRef menyertai setiap daftar agar frontend tahu data milik semester mana.
type SemesterRef struct {
	ID           uuid.UUID `json:"id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Term         int16     `json:"term" example:"1"`
	AcademicYear string    `json:"academic_year" example:"2026/2027"`
	StartDate    date.Date `json:"start_date" swaggertype:"string" example:"2026-07-13"`
	EndDate      date.Date `json:"end_date" swaggertype:"string" example:"2026-12-19"`
	IsActive     bool      `json:"is_active" example:"true"`
}

type Ref struct {
	ID   uuid.UUID `json:"id" example:"00000000-0000-0000-0000-000000000001"`
	Name string    `json:"name" example:"XI RPL 1"`
}

type AttendanceSummary struct {
	Total   int `json:"total" example:"32"`
	Present int `json:"present" example:"28"`
	Late    int `json:"late" example:"2"`
	Excused int `json:"excused" example:"1"`
	Sick    int `json:"sick" example:"1"`
	Absent  int `json:"absent" example:"0"`
	NotYet  int `json:"not_yet" example:"0"`
}

type JournalResponse struct {
	ID          uuid.UUID `json:"id" example:"7e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	JournalDate date.Date `json:"journal_date" swaggertype:"string" example:"2026-10-19"`
	DayOfWeek   int16     `json:"day_of_week" example:"1"`
	DayName     string    `json:"day_name" example:"Senin"`
	PeriodFrom  int16     `json:"period_from" example:"1"`
	PeriodTo    int16     `json:"period_to" example:"2"`
	Periods     int       `json:"periods" example:"2"`
	Class       Ref       `json:"class"`
	Subject     Ref       `json:"subject"`
	Teacher     *Ref      `json:"teacher,omitempty"`
	Topic       string    `json:"topic" example:"Pengantar basis data relasional"`
	Notes       *string   `json:"notes" example:"Praktikum dilanjutkan"`
	// Editable: masih dalam jendela edit (edit_window_days).
	Editable          bool               `json:"editable" example:"true"`
	AttendanceSummary *AttendanceSummary `json:"attendance_summary,omitempty"`
	// OutsideAssignment: kelas-mapel tidak ada di pembagian tugas mengajar guru pada semester itu.
	// Hanya diperiksa bila produk Administrasi aktif dan guru punya tugas mengajar; tidak memblokir.
	OutsideAssignment bool      `json:"outside_assignment,omitempty" example:"false"`
	Warning           string    `json:"warning,omitempty" example:"Kelas dan mapel ini tidak ada di pembagian tugas mengajar Anda pada semester ini"`
	CreatedAt         time.Time `json:"created_at" example:"2026-10-19T09:00:00+07:00"`
	UpdatedAt         time.Time `json:"updated_at" example:"2026-10-19T09:00:00+07:00"`
}

// ListResponse dikirim sebagai data daftar jurnal (meta paginasi terpisah).
type ListResponse struct {
	Semester SemesterRef       `json:"semester"`
	Items    []JournalResponse `json:"items"`
}

type ListQuery struct {
	SchoolID   *uuid.UUID
	SemesterID string
	Header     string
	Month      string
	From, To   string
	TeacherID  *uuid.UUID
	ClassID    *uuid.UUID
	SubjectID  *uuid.UUID
	Search     string
	// IncludeAttendance: include=attendance_summary.
	IncludeAttendance bool
	Page, Limit       int
}

type StudentItem struct {
	StudentID uuid.UUID `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	NIS       string    `json:"nis" example:"12345"`
	Name      string    `json:"name" example:"Ahmad"`
	// Status: present | late | excused | sick | absent | null (belum presensi).
	Status      *string    `json:"status" example:"present"`
	Source      *string    `json:"source" example:"selfie"`
	CheckedInAt *time.Time `json:"checked_in_at" example:"2026-10-19T06:41:10+07:00"`
	LateMinutes *int16     `json:"late_minutes" example:"0"`
}

// StudentsResponse: kehadiran adalah presensi pagi pada tanggal jurnal, bukan kehadiran per jam pelajaran.
type StudentsResponse struct {
	Journal  JournalResponse   `json:"journal"`
	Summary  AttendanceSummary `json:"summary"`
	Students []StudentItem     `json:"students"`
}

type MonthSummary struct {
	Month    string `json:"month" example:"2026-10"`
	Meetings int    `json:"meetings" example:"12"`
	Periods  int    `json:"periods" example:"24"`
}

type ClassSubjectSummary struct {
	Class    Ref `json:"class"`
	Subject  Ref `json:"subject"`
	Meetings int `json:"meetings" example:"8"`
	Periods  int `json:"periods" example:"16"`
}

type SummaryResponse struct {
	Semester  SemesterRef           `json:"semester"`
	Meetings  int                   `json:"meetings" example:"40"`
	Periods   int                   `json:"periods" example:"80"`
	ByMonth   []MonthSummary        `json:"by_month"`
	ByClasses []ClassSubjectSummary `json:"by_class_subject"`
}

type SettingsRequest struct {
	SchoolID               *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	MaxPeriod              int16      `json:"max_period" validate:"required,min=1,max=20" example:"12"`
	EditWindowDays         *int16     `json:"edit_window_days" validate:"required,min=0,max=120" example:"14"`
	ScheduleMinOccurrences int16      `json:"schedule_min_occurrences" validate:"required,min=1,max=20" example:"2"`
	PrincipalName          string     `json:"principal_name" validate:"omitempty,max=150" example:"Drs. Budi Santoso, M.Pd."`
	PrincipalNIP           string     `json:"principal_nip" validate:"omitempty,max=30" example:"196801011990031001"`
	ReportCity             string     `json:"report_city" validate:"omitempty,max=100" example:"Semarang"`
}

type SettingsResponse struct {
	SchoolID               uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	MaxPeriod              int16     `json:"max_period" example:"12"`
	EditWindowDays         int16     `json:"edit_window_days" example:"14"`
	ScheduleMinOccurrences int16     `json:"schedule_min_occurrences" example:"2"`
	PrincipalName          *string   `json:"principal_name" example:"Drs. Budi Santoso, M.Pd."`
	PrincipalNIP           *string   `json:"principal_nip" example:"196801011990031001"`
	ReportCity             *string   `json:"report_city" example:"Semarang"`
}

// ExportQuery: from/to opsional (harus di dalam semester), include_attendance bawaan true.
type ExportQuery struct {
	SchoolID          *uuid.UUID
	SemesterID        string
	Header            string
	TeacherID         *uuid.UUID
	From, To          string
	IncludeAttendance bool
}

// ExportFile adalah berkas Excel yang siap dikirim.
type ExportFile struct {
	Filename string
	Data     []byte
}

// OptionItem adalah satu kelas-mapel dari pembagian tugas mengajar.
type OptionItem struct {
	Class        Ref    `json:"class"`
	Subject      Ref    `json:"subject"`
	HoursPerWeek int16  `json:"hours_per_week" example:"4"`
	Role         string `json:"role" example:"main" enums:"main,team"`
}

// OptionsResponse: source=assignments (pilihan dari tugas mengajar) atau free (bebas isi).
type OptionsResponse struct {
	Semester SemesterRef  `json:"semester"`
	Source   string       `json:"source" example:"assignments" enums:"assignments,free"`
	Items    []OptionItem `json:"items"`
}
