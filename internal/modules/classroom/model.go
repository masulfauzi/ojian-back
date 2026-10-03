package classroom

import (
	"time"

	"github.com/google/uuid"
)

// Class adalah entity GORM untuk tabel classes (dibuat per tahun pelajaran). Relasi diambil
// lewat query eksplisit karena memakai foreign key gabungan.
type Class struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	Name           string
	GradeLevel     int16
	HomeroomUserID *uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Class) TableName() string { return "classes" }

// ClassStudent adalah entity GORM untuk tabel class_students (keanggotaan kelas per semester).
type ClassStudent struct {
	StudentID      uuid.UUID `gorm:"type:uuid;primaryKey"`
	SemesterID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	ClassID        uuid.UUID `gorm:"type:uuid"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (ClassStudent) TableName() string { return "class_students" }

// ClassRow adalah kelas beserta nama wali kelas dan jumlah siswa pada semester tertentu.
type ClassRow struct {
	Class
	HomeroomName *string
	StudentCount int64
}

// MemberRow adalah siswa dalam kelas pada satu semester (query 6.1).
type MemberRow struct {
	StudentID uuid.UUID
	NIS       string
	NISN      string
	Name      string
	Gender    *string
	Status    string
}

// GradeRange mengembalikan tingkat kelas yang sah untuk jenjang sekolah.
func GradeRange(level string) (min, max int16) {
	switch level {
	case "SD", "MI":
		return 1, 6
	case "SMP", "MTS":
		return 7, 9
	case "SMA", "MA":
		return 10, 12
	case "SMK":
		return 10, 13 // 13 untuk program empat tahun
	default:
		return 1, 13
	}
}
