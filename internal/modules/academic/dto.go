package academic

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type SemesterInput struct {
	Term      int16  `json:"term" validate:"required,oneof=1 2" example:"1"`
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-07-13"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02" example:"2026-12-19"`
}

// CreateYearRequest membuat tahun pelajaran beserta dua semesternya sekaligus.
type CreateYearRequest struct {
	// SchoolID wajib untuk pengguna platform; diabaikan untuk user sekolah.
	SchoolID  *uuid.UUID      `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string          `json:"name" validate:"required,len=9" example:"2026/2027"`
	StartDate string          `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-07-13"`
	EndDate   string          `json:"end_date" validate:"required,datetime=2006-01-02" example:"2027-06-30"`
	Semesters []SemesterInput `json:"semesters" validate:"required,len=2,dive"`
}

type UpdateYearRequest struct {
	Name      string `json:"name" validate:"required,len=9" example:"2026/2027"`
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-07-13"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02" example:"2027-06-30"`
}

type UpdateSemesterRequest struct {
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02" example:"2026-07-13"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02" example:"2026-12-19"`
}

type ListQuery struct {
	Page     int
	Limit    int
	SchoolID *uuid.UUID
}

type SemesterResponse struct {
	ID             uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID uuid.UUID `json:"academic_year_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Term           int16     `json:"term" example:"1"`
	TermName       string    `json:"term_name" example:"Ganjil"`
	StartDate      date.Date `json:"start_date" swaggertype:"string" example:"2026-07-13"`
	EndDate        date.Date `json:"end_date" swaggertype:"string" example:"2026-12-19"`
	IsActive       bool      `json:"is_active" example:"true"`
}

type YearResponse struct {
	ID        uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID  uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name      string    `json:"name" example:"2026/2027"`
	StartDate date.Date `json:"start_date" swaggertype:"string" example:"2026-07-13"`
	EndDate   date.Date `json:"end_date" swaggertype:"string" example:"2027-06-30"`
	// IsActive diturunkan dari semester aktif (tidak disimpan).
	IsActive  bool               `json:"is_active" example:"true"`
	Semesters []SemesterResponse `json:"semesters"`
	CreatedAt time.Time          `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt time.Time          `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

// ActiveSemesterResponse adalah semester aktif beserta nama tahun pelajarannya.
type ActiveSemesterResponse struct {
	SemesterResponse
	AcademicYearName string `json:"academic_year_name" example:"2026/2027"`
}

func toSemesterResponse(s *Semester) SemesterResponse {
	return SemesterResponse{
		ID: s.ID, AcademicYearID: s.AcademicYearID, Term: s.Term, TermName: TermName(s.Term),
		StartDate: s.StartDate, EndDate: s.EndDate, IsActive: s.IsActive,
	}
}

func toYearResponse(y *AcademicYear, sems []Semester) YearResponse {
	res := YearResponse{
		ID: y.ID, SchoolID: y.SchoolID, Name: y.Name, StartDate: y.StartDate, EndDate: y.EndDate,
		Semesters: make([]SemesterResponse, 0, len(sems)), CreatedAt: y.CreatedAt, UpdatedAt: y.UpdatedAt,
	}
	for i := range sems {
		res.Semesters = append(res.Semesters, toSemesterResponse(&sems[i]))
		if sems[i].IsActive {
			res.IsActive = true
		}
	}
	return res
}

// SemesterRef adalah ringkasan semester untuk modul lain (lewat adapter).
type SemesterRef struct {
	ID             uuid.UUID
	SchoolID       uuid.UUID
	AcademicYearID uuid.UUID
	Term           int16
	StartDate      date.Date
	EndDate        date.Date
	IsActive       bool
}

func toRef(s *Semester) SemesterRef {
	return SemesterRef{ID: s.ID, SchoolID: s.SchoolID, AcademicYearID: s.AcademicYearID,
		Term: s.Term, StartDate: s.StartDate, EndDate: s.EndDate, IsActive: s.IsActive}
}
