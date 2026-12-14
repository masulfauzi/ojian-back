package student

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// StudentInput adalah field bersama create dan update.
type StudentInput struct {
	Name          string `json:"name" validate:"required,min=2,max=150" example:"Siti Aminah"`
	NISN          string `json:"nisn" validate:"required,len=10,numeric" example:"0012345678"`
	NIS           string `json:"nis" validate:"required,max=20" example:"2026001"`
	Gender        string `json:"gender" validate:"omitempty,oneof=L P" example:"P"`
	BirthPlace    string `json:"birth_place" validate:"omitempty,max=100" example:"Semarang"`
	BirthDate     string `json:"birth_date" validate:"omitempty,datetime=2006-01-02" example:"2010-05-17"`
	AdmissionDate string `json:"admission_date" validate:"omitempty,datetime=2006-01-02" example:"2026-07-13"`
	Email         string `json:"email" validate:"omitempty,email,max=255" example:"siti@example.com"`
}

// CreateStudentRequest membuat siswa beserta akunnya (username = NISN).
type CreateStudentRequest struct {
	// SchoolID wajib untuk pengguna platform; diabaikan untuk user sekolah.
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	StudentInput
	// Password awal opsional; bila kosong dibuat acak dan dikembalikan sekali di response.
	Password string `json:"password" validate:"omitempty,password" example:"rahasia123"`
	// ClassID opsional: langsung tempatkan siswa di kelas ini pada semester aktif.
	ClassID *uuid.UUID `json:"class_id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type UpdateStudentRequest struct {
	StudentInput
	Status string `json:"status" validate:"required,oneof=active graduated transferred dropped_out" example:"active"`
}

type ListQuery struct {
	Page       int
	Limit      int
	SchoolID   *uuid.UUID
	Search     string
	Status     string
	ClassID    *uuid.UUID
	SemesterID *uuid.UUID
	Unassigned bool
}

type ClassBrief struct {
	ID         uuid.UUID `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name       string    `json:"name" example:"X-1"`
	GradeLevel int16     `json:"grade_level" example:"10"`
}

type StudentResponse struct {
	ID              uuid.UUID   `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID        uuid.UUID   `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	UserID          uuid.UUID   `json:"user_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name            string      `json:"name" example:"Siti Aminah"`
	Username        string      `json:"username" example:"0012345678"`
	Email           *string     `json:"email" example:"siti@example.com"`
	NIS             string      `json:"nis" example:"2026001"`
	NISN            string      `json:"nisn" example:"0012345678"`
	Gender          *string     `json:"gender" example:"P"`
	BirthPlace      *string     `json:"birth_place" example:"Semarang"`
	BirthDate       *date.Date  `json:"birth_date" swaggertype:"string" example:"2010-05-17"`
	AdmissionDate   *date.Date  `json:"admission_date" swaggertype:"string" example:"2026-07-13"`
	Status          string      `json:"status" example:"active"`
	StatusChangedAt *time.Time  `json:"status_changed_at" example:"2027-06-30T08:00:00Z"`
	AccountActive   bool        `json:"account_active" example:"true"`
	Class           *ClassBrief `json:"class"`
	CreatedAt       time.Time   `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt       time.Time   `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

// CreateStudentResponse menyertakan password awal bila dibuat otomatis (hanya ditampilkan sekali).
type CreateStudentResponse struct {
	StudentResponse
	InitialPassword string `json:"initial_password,omitempty" example:"k7Pq2xWm"`
}

type ClassHistoryItem struct {
	AcademicYear string    `json:"academic_year" example:"2026/2027"`
	SemesterID   uuid.UUID `json:"semester_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Term         int16     `json:"term" example:"1"`
	TermName     string    `json:"term_name" example:"Ganjil"`
	ClassID      uuid.UUID `json:"class_id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName    string    `json:"class_name" example:"X-1"`
	GradeLevel   int16     `json:"grade_level" example:"10"`
}

// ImportRowResult adalah hasil satu baris impor Excel.
type ImportRowResult struct {
	Row             int    `json:"row" example:"2"`
	NISN            string `json:"nisn" example:"0012345678"`
	Name            string `json:"name" example:"Siti Aminah"`
	Status          string `json:"status" example:"created"`
	Message         string `json:"message,omitempty" example:"NIS sudah dipakai siswa lain"`
	InitialPassword string `json:"initial_password,omitempty" example:"k7Pq2xWm"`
}

type ImportReport struct {
	Total   int               `json:"total" example:"5"`
	Created int               `json:"created" example:"3"`
	Failed  int               `json:"failed" example:"2"`
	Rows    []ImportRowResult `json:"rows"`
}

func toResponse(r *StudentRow) StudentResponse {
	res := StudentResponse{
		ID: r.ID, SchoolID: r.SchoolID, UserID: r.UserID, Name: r.Name, Username: r.Username, Email: r.Email,
		NIS: r.NIS, NISN: r.NISN, Gender: r.Gender, BirthPlace: r.BirthPlace, BirthDate: r.BirthDate,
		AdmissionDate: r.AdmissionDate, Status: r.Status, StatusChangedAt: r.StatusChangedAt,
		AccountActive: r.AccountActive, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.ClassID != nil && r.ClassName != nil && r.GradeLevel != nil {
		res.Class = &ClassBrief{ID: *r.ClassID, Name: *r.ClassName, GradeLevel: *r.GradeLevel}
	}
	return res
}

func termName(term int16) string {
	if term == 2 {
		return "Genap"
	}
	return "Ganjil"
}
