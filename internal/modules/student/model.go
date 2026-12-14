package student

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	StatusActive      = "active"
	StatusGraduated   = "graduated"
	StatusTransferred = "transferred"
	StatusDroppedOut  = "dropped_out"
)

// Student adalah entity GORM untuk tabel students (data kesiswaan). Nama siswa ada di
// users.name; akun login dikelola modul user (lewat interface AccountManager).
type Student struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID        uuid.UUID `gorm:"type:uuid"`
	UserID          uuid.UUID `gorm:"type:uuid"`
	NIS             string    `gorm:"column:nis"`
	NISN            string    `gorm:"column:nisn"`
	Gender          *string
	BirthPlace      *string
	BirthDate       *date.Date `gorm:"type:date"`
	AdmissionDate   *date.Date `gorm:"type:date"`
	Status          string
	StatusChangedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       gorm.DeletedAt
}

func (Student) TableName() string { return "students" }

// StudentRow adalah hasil query list/detail: data siswa + akun (users) + kelas pada semester
// tertentu (bila diminta).
type StudentRow struct {
	Student
	Name          string
	Username      string
	Email         *string
	AccountActive bool
	ClassID       *uuid.UUID
	ClassName     *string
	GradeLevel    *int16
}

// ClassHistoryRow adalah hasil query riwayat kelas (6.3).
type ClassHistoryRow struct {
	AcademicYear string
	SemesterID   uuid.UUID
	Term         int16
	ClassID      uuid.UUID
	ClassName    string
	GradeLevel   int16
}

// IsValidStatus memeriksa status siswa yang dikenal.
func IsValidStatus(s string) bool {
	switch s {
	case StatusActive, StatusGraduated, StatusTransferred, StatusDroppedOut:
		return true
	}
	return false
}
