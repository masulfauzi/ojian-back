package academic

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	TermGanjil int16 = 1
	TermGenap  int16 = 2
)

// AcademicYear adalah entity GORM untuk tabel academic_years. Relasi diambil lewat query
// eksplisit (tanpa asosiasi GORM) karena memakai foreign key gabungan.
type AcademicYear struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID  uuid.UUID `gorm:"type:uuid"`
	Name      string
	StartDate date.Date `gorm:"type:date"`
	EndDate   date.Date `gorm:"type:date"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (AcademicYear) TableName() string { return "academic_years" }

// Semester adalah entity GORM untuk tabel semesters (tepat dua per tahun pelajaran).
type Semester struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	Term           int16
	StartDate      date.Date `gorm:"type:date"`
	EndDate        date.Date `gorm:"type:date"`
	IsActive       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Semester) TableName() string { return "semesters" }

// TermName mengembalikan nama semester dalam Bahasa Indonesia.
func TermName(term int16) string {
	if term == TermGenap {
		return "Genap"
	}
	return "Ganjil"
}
