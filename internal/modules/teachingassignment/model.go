package teachingassignment

import (
	"time"

	"github.com/google/uuid"
)

// Peran guru pada satu mapel-kelas.
const (
	RoleMain = "main" // guru utama (paling banyak satu per mapel-kelas per semester)
	RoleTeam = "team" // team teaching
)

// Allocation adalah alokasi JP per minggu satu mapel pada satu tingkat (struktur kurikulum).
type Allocation struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	GradeLevel     int16
	SubjectID      uuid.UUID `gorm:"type:uuid"`
	HoursPerWeek   int16
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Allocation) TableName() string { return "curriculum_allocations" }

// AllocationRow adalah alokasi beserta kode dan nama mapel.
type AllocationRow struct {
	Allocation
	SubjectCode string
	SubjectName string
}

// Assignment adalah satu tugas mengajar: guru × kelas × mapel × JP/minggu pada satu semester.
type Assignment struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	SemesterID     uuid.UUID `gorm:"type:uuid"`
	TeacherID      uuid.UUID `gorm:"type:uuid"`
	ClassID        uuid.UUID `gorm:"type:uuid"`
	SubjectID      uuid.UUID `gorm:"type:uuid"`
	HoursPerWeek   int16
	Role           string
	Notes          *string
	CreatedBy      uuid.UUID  `gorm:"type:uuid"`
	UpdatedBy      *uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Assignment) TableName() string { return "teaching_assignments" }

// AssignmentRow adalah tugas mengajar beserta nama guru, kelas, dan mapel.
type AssignmentRow struct {
	Assignment
	TeacherName     string
	TeacherUsername string
	ClassName       string
	GradeLevel      int16
	SubjectCode     string
	SubjectName     string
}

// DutyType adalah preset tugas tambahan sekolah dengan ekuivalensi JP bawaan.
type DutyType struct {
	ID                     uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID               uuid.UUID `gorm:"type:uuid"`
	Name                   string
	DefaultEquivalentHours float64
	IsActive               bool
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (DutyType) TableName() string { return "duty_types" }

// Duty adalah tugas tambahan guru pada satu semester.
type Duty struct {
	ID              uuid.UUID  `gorm:"type:uuid;primaryKey"`
	SchoolID        uuid.UUID  `gorm:"type:uuid"`
	SemesterID      uuid.UUID  `gorm:"type:uuid"`
	TeacherID       uuid.UUID  `gorm:"type:uuid"`
	DutyTypeID      *uuid.UUID `gorm:"type:uuid"`
	Name            string
	EquivalentHours float64
	Notes           *string
	CreatedBy       uuid.UUID  `gorm:"type:uuid"`
	UpdatedBy       *uuid.UUID `gorm:"type:uuid"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Duty) TableName() string { return "additional_duties" }

// DutyRow adalah tugas tambahan beserta nama guru.
type DutyRow struct {
	Duty
	TeacherName     string
	TeacherUsername string
}

// Settings adalah pengaturan Administrasi sekolah. Bila baris belum ada, dipakai nilai bawaan.
type Settings struct {
	SchoolID       uuid.UUID `gorm:"type:uuid;primaryKey"`
	MinWeeklyHours int16
	MaxWeeklyHours int16
	PrincipalName  *string
	PrincipalNIP   *string `gorm:"column:principal_nip"`
	SKCity         *string `gorm:"column:sk_city"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Settings) TableName() string { return "admin_settings" }

// DefaultSettings mengikuti DEFAULT tabel admin_settings (24 JP batas bawah, 40 JP batas atas).
func DefaultSettings(schoolID uuid.UUID) *Settings {
	return &Settings{SchoolID: schoolID, MinWeeklyHours: 24, MaxWeeklyHours: 40}
}

// ClassInfo adalah kelas pada tahun pelajaran tertentu.
type ClassInfo struct {
	ID             uuid.UUID
	AcademicYearID uuid.UUID
	Name           string
	GradeLevel     int16
}

// SubjectInfo adalah mapel sekolah.
type SubjectInfo struct {
	ID       uuid.UUID
	Code     string
	Name     string
	IsActive bool
}

// TeacherInfo adalah pengguna sekolah; IsTeacher = aktif, belum dihapus, dan ber-role teacher.
type TeacherInfo struct {
	ID        uuid.UUID
	Name      string
	Username  string
	IsTeacher bool
}

// SchoolInfo untuk kop dokumen.
type SchoolInfo struct {
	Name     string
	City     *string
	Timezone string
}

// Pair adalah satu mapel-kelas.
type Pair struct {
	ClassID   uuid.UUID
	SubjectID uuid.UUID
}

// TeacherLoad adalah total beban satu guru pada semester.
type TeacherLoad struct {
	TeacherID     uuid.UUID
	Name          string
	Username      string
	TeachingHours int
	DutyHours     float64
	Assignments   int
	Classes       int
}
