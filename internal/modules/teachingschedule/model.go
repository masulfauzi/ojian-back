package teachingschedule

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	SourceGenerated = "generated"
	SourceManual    = "manual"
)

// Schedule adalah satu slot jadwal mengajar pada semester (hari + rentang jam ke).
type Schedule struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	SemesterID     uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	TeacherID      uuid.UUID `gorm:"type:uuid"`
	ClassID        uuid.UUID `gorm:"type:uuid"`
	SubjectID      uuid.UUID `gorm:"type:uuid"`
	DayOfWeek      int16
	PeriodFrom     int16
	PeriodTo       int16
	Source         string
	IsLocked       bool
	Occurrences    *int
	FirstDate      *date.Date `gorm:"type:date"`
	LastDate       *date.Date `gorm:"type:date"`
	GeneratedAt    *time.Time
	CreatedBy      uuid.UUID  `gorm:"type:uuid"`
	UpdatedBy      *uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Schedule) TableName() string { return "teaching_schedules" }

// Row adalah slot beserta nama guru, kelas, dan mapel.
type Row struct {
	Schedule
	TeacherName string
	ClassName   string
	SubjectName string
}

// Names adalah peta nama untuk respons pratinjau.
type Names struct {
	Teachers, Classes, Subjects map[uuid.UUID]string
}
