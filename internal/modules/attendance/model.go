package attendance

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	StatusPresent = "present"
	StatusLate    = "late"
	StatusExcused = "excused"
	StatusSick    = "sick"
	StatusAbsent  = "absent"

	SourceSelfie = "selfie"
	SourceLeave  = "leave"
	SourceAdmin  = "admin"
	SourceSystem = "system"

	GeofenceOff     = "off"
	GeofenceFlag    = "flag"
	GeofenceEnforce = "enforce"

	ActionCreate = "create"
	ActionUpdate = "update"
	ActionDelete = "delete"
	ActionLeave  = "leave"
)

// Settings adalah pengaturan presensi satu sekolah (dibuat otomatis oleh trigger saat sekolah dibuat).
type Settings struct {
	SchoolID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	WorkDays            WorkDays  `gorm:"type:smallint[]"`
	OpensAt             TimeOfDay `gorm:"type:time"`
	OnTimeUntil         TimeOfDay `gorm:"type:time"`
	ClosesAt            TimeOfDay `gorm:"type:time"`
	RequireSelfie       bool
	GeofenceMode        string
	Latitude            *float64
	Longitude           *float64
	GeofenceRadiusM     *int  `gorm:"column:geofence_radius_m"`
	MaxGPSAccuracyM     int16 `gorm:"column:max_gps_accuracy_m"`
	SelfieRetentionDays int16
	LeaveProofRequired  bool
	LeaveMaxDays        int16
	LeaveBackdateDays   int16
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (Settings) TableName() string { return "attendance_settings" }

// Record adalah presensi satu siswa pada satu hari sekolah (satu baris per siswa per hari).
type Record struct {
	StudentID      uuid.UUID `gorm:"type:uuid;primaryKey"`
	AttendanceDate date.Date `gorm:"type:date;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	SemesterID     uuid.UUID `gorm:"type:uuid"`
	ClassID        uuid.UUID `gorm:"type:uuid"`
	Status         string
	Source         string
	CheckedInAt    *time.Time
	LateMinutes    *int16
	SelfieMediaID  *uuid.UUID `gorm:"type:uuid"`
	Latitude       *float64
	Longitude      *float64
	AccuracyM      *float64 `gorm:"column:accuracy_m"`
	DistanceM      *int     `gorm:"column:distance_m"`
	WithinGeofence *bool
	IPAddress      *string `gorm:"column:ip_address"`
	UserAgent      *string
	LeaveRequestID *uuid.UUID `gorm:"type:uuid"`
	Note           *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Record) TableName() string { return "attendance_records" }

// Log adalah riwayat perubahan presensi (koreksi admin dan dampak izin).
type Log struct {
	ID             int64     `gorm:"primaryKey;->"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	StudentID      uuid.UUID `gorm:"type:uuid"`
	AttendanceDate date.Date `gorm:"type:date"`
	Action         string
	OldStatus      *string
	NewStatus      *string
	Reason         string
	ChangedBy      uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
}

func (Log) TableName() string { return "attendance_record_logs" }

// StudentRef adalah siswa aktif milik akun yang login.
type StudentRef struct {
	ID       uuid.UUID
	SchoolID uuid.UUID
	UserID   uuid.UUID
	Name     string
	NIS      string `gorm:"column:nis"`
}

// SchoolDay adalah satu hari sekolah beserta semesternya (hasil school_days()).
type SchoolDay struct {
	Date       date.Date `gorm:"column:school_date"`
	SemesterID uuid.UUID `gorm:"column:sem_id"`
}

// ClassRef adalah kelas siswa pada suatu semester.
type ClassRef struct {
	ID             uuid.UUID
	Name           string
	HomeroomUserID *uuid.UUID
	AcademicYearID uuid.UUID
}

// LeaveRef adalah izin yang menghasilkan baris presensi (tabel milik modul leave, hanya dibaca).
type LeaveRef struct {
	ID        uuid.UUID
	LeaveType string
	StartDate date.Date
	EndDate   date.Date
}

// DayRow adalah satu hari sekolah pada rekap bulanan siswa (query 9.6).
type DayRow struct {
	Date        date.Date `gorm:"column:date"`
	Status      *string
	Source      *string
	CheckedInAt *time.Time
	LateMinutes *int16
	// NotRequired: siswa belum wajib presensi hari itu (lihat enrolment.RequiredSince); tanpa baris
	// presensi, hari itu bukan alpa.
	NotRequired bool
}

// DailyRow adalah satu siswa pada daftar presensi harian (query 9.7).
type DailyRow struct {
	StudentID      uuid.UUID
	NIS            string `gorm:"column:nis"`
	Name           string
	ClassID        uuid.UUID
	ClassName      string
	Status         *string
	Source         *string
	CheckedInAt    *time.Time
	LateMinutes    *int16
	WithinGeofence *bool
	HasSelfie      bool
}

// ClassSummaryRow adalah ringkasan hari ini satu kelas (query 9.8).
type ClassSummaryRow struct {
	ClassID   uuid.UUID
	ClassName string
	Total     int
	Present   int
	Late      int
	Excused   int
	Sick      int
	Absent    int
	NotYet    int
}

// ClassReportRow adalah rekap bulanan satu siswa di kelas (query 9.9).
type ClassReportRow struct {
	StudentID  uuid.UUID
	NIS        string `gorm:"column:nis"`
	Name       string
	Present    int
	Late       int
	Excused    int
	Sick       int
	Absent     int
	SchoolDays int
}

// UnassignedRow adalah siswa aktif tanpa kelas pada semester.
type UnassignedRow struct {
	StudentID uuid.UUID
	NIS       string `gorm:"column:nis"`
	NISN      string `gorm:"column:nisn"`
	Name      string
}

// CloseTarget adalah pasangan (sekolah, tanggal) yang perlu ditutup.
type CloseTarget struct {
	SchoolID       uuid.UUID
	AttendanceDate date.Date
}

// LeaveDay adalah hari yang berubah akibat izin (query 9.3 dan 9.4).
type LeaveDay struct {
	AttendanceDate date.Date
	Inserted       bool
	OldStatus      *string
	Closed         bool
	// Required: siswa wajib presensi hari itu (lihat enrolment.RecordRequired); hanya diisi RevokeLeave.
	Required bool
}
