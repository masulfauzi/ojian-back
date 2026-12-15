package journal

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Journal adalah satu sesi mengajar. DayOfWeek adalah kolom turunan (baca-saja).
type Journal struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	SemesterID     uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	TeacherID      uuid.UUID `gorm:"type:uuid"`
	ClassID        uuid.UUID `gorm:"type:uuid"`
	SubjectID      uuid.UUID `gorm:"type:uuid"`
	JournalDate    date.Date `gorm:"type:date"`
	DayOfWeek      int16     `gorm:"->"`
	PeriodFrom     int16
	PeriodTo       int16
	Topic          string
	Notes          *string
	CreatedBy      uuid.UUID  `gorm:"type:uuid"`
	UpdatedBy      *uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Journal) TableName() string { return "teaching_journals" }

// Row adalah jurnal beserta nama kelas, mapel, dan guru.
type Row struct {
	Journal
	ClassName   string
	SubjectName string
	TeacherName string
}

// Settings adalah pengaturan jurnal sekolah. Bila baris belum ada, dipakai nilai bawaan.
type Settings struct {
	SchoolID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	MaxPeriod              int16
	EditWindowDays         int16
	ScheduleMinOccurrences int16
	PrincipalName          *string
	PrincipalNIP           *string `gorm:"column:principal_nip"`
	ReportCity             *string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (Settings) TableName() string { return "journal_settings" }

// DefaultSettings mengikuti DEFAULT pada tabel journal_settings.
func DefaultSettings(schoolID uuid.UUID) *Settings {
	return &Settings{SchoolID: schoolID, MaxPeriod: 12, EditWindowDays: 14, ScheduleMinOccurrences: 2}
}

// AttendanceCount adalah ringkasan kehadiran kelas pada tanggal jurnal (presensi pagi).
type AttendanceCount struct {
	JournalID uuid.UUID
	Total     int
	Present   int
	Late      int
	Excused   int
	Sick      int
	Absent    int
	NotYet    int
}

// StudentRow adalah siswa kelas beserta status presensi pagi pada tanggal jurnal.
type StudentRow struct {
	StudentID   uuid.UUID
	NIS         string `gorm:"column:nis"`
	Name        string
	Status      *string
	Source      *string
	CheckedInAt *time.Time
	LateMinutes *int16
	// NotRequired: siswa belum wajib presensi pada tanggal jurnal (lihat enrolment.RequiredSince).
	NotRequired bool
}

// SummaryRow adalah agregat jurnal (per bulan atau per kelas+mapel).
type SummaryRow struct {
	Key         string // bulan "YYYY-MM" atau kosong
	ClassID     uuid.UUID
	ClassName   string
	SubjectID   uuid.UUID
	SubjectName string
	TeacherID   uuid.UUID
	TeacherName string
	Meetings    int
	Periods     int
}

// SchoolInfo untuk zona waktu dan kop laporan.
type SchoolInfo struct {
	Name     string
	Timezone string
}
