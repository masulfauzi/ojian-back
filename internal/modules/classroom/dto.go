package classroom

import (
	"time"

	"github.com/google/uuid"
)

type CreateClassRequest struct {
	// SchoolID wajib untuk pengguna platform; diabaikan untuk user sekolah.
	SchoolID       *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID uuid.UUID  `json:"academic_year_id" validate:"required" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name           string     `json:"name" validate:"required,min=1,max=50" example:"X-1"`
	GradeLevel     int16      `json:"grade_level" validate:"required,min=1,max=13" example:"10"`
	HomeroomUserID *uuid.UUID `json:"homeroom_user_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type UpdateClassRequest struct {
	Name           string     `json:"name" validate:"required,min=1,max=50" example:"X-1"`
	GradeLevel     int16      `json:"grade_level" validate:"required,min=1,max=13" example:"10"`
	HomeroomUserID *uuid.UUID `json:"homeroom_user_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type CopyClassesRequest struct {
	SchoolID           *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	FromAcademicYearID uuid.UUID  `json:"from_academic_year_id" validate:"required" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ToAcademicYearID   uuid.UUID  `json:"to_academic_year_id" validate:"required" example:"6e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type SetMembersRequest struct {
	SemesterID uuid.UUID   `json:"semester_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	StudentIDs []uuid.UUID `json:"student_ids" validate:"required,min=1" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type CopyMembershipsRequest struct {
	FromSemesterID uuid.UUID `json:"from_semester_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// ClassMapping memetakan kelas asal ke kelas tujuan; ToClassID kosong berarti siswanya lulus.
type ClassMapping struct {
	FromClassID uuid.UUID  `json:"from_class_id" validate:"required" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ToClassID   *uuid.UUID `json:"to_class_id" example:"4b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// StudentOverride menempatkan siswa tertentu ke kelas tujuan lain (mis. tidak naik kelas).
type StudentOverride struct {
	StudentID uuid.UUID `json:"student_id" validate:"required" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ToClassID uuid.UUID `json:"to_class_id" validate:"required" example:"4b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

// PromotionRequest memproses naik kelas dan kelulusan dari semester asal ke semester tujuan.
type PromotionRequest struct {
	SchoolID       *uuid.UUID     `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	FromSemesterID uuid.UUID      `json:"from_semester_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ToSemesterID   uuid.UUID      `json:"to_semester_id" validate:"required" example:"1d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Mappings       []ClassMapping `json:"mappings" validate:"required,min=1,dive"`
	// StudentIDs: siswa yang diproses mengikuti pemetaan. Kosong = semua anggota kelas asal.
	StudentIDs []uuid.UUID       `json:"student_ids"`
	Overrides  []StudentOverride `json:"overrides" validate:"dive"`
	// Activate: aktifkan semester tujuan setelah proses selesai.
	Activate bool `json:"activate" example:"true"`
}

type ListQuery struct {
	Page           int
	Limit          int
	SchoolID       *uuid.UUID
	AcademicYearID *uuid.UUID
	GradeLevel     int16
	Search         string
	SemesterID     *uuid.UUID
}

type ClassResponse struct {
	ID             uuid.UUID  `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID       uuid.UUID  `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID uuid.UUID  `json:"academic_year_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name           string     `json:"name" example:"X-1"`
	GradeLevel     int16      `json:"grade_level" example:"10"`
	HomeroomUserID *uuid.UUID `json:"homeroom_user_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	HomeroomName   *string    `json:"homeroom_name" example:"Bu Rina"`
	// StudentCount adalah jumlah siswa pada semester (default: semester aktif).
	StudentCount int64     `json:"student_count" example:"32"`
	CreatedAt    time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt    time.Time `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

type MemberResponse struct {
	StudentID uuid.UUID `json:"student_id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	NIS       string    `json:"nis" example:"2026001"`
	NISN      string    `json:"nisn" example:"0012345678"`
	Name      string    `json:"name" example:"Siti Aminah"`
	Gender    *string   `json:"gender" example:"P"`
	Status    string    `json:"status" example:"active"`
}

type CountResponse struct {
	Copied int64 `json:"copied" example:"12"`
}

type PromotionResult struct {
	Promoted  int `json:"promoted" example:"60"`
	Graduated int `json:"graduated" example:"30"`
	Skipped   int `json:"skipped" example:"2"`
}

func toResponse(r *ClassRow) ClassResponse {
	return ClassResponse{
		ID: r.ID, SchoolID: r.SchoolID, AcademicYearID: r.AcademicYearID, Name: r.Name, GradeLevel: r.GradeLevel,
		HomeroomUserID: r.HomeroomUserID, HomeroomName: r.HomeroomName, StudentCount: r.StudentCount,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func toMember(m *MemberRow) MemberResponse {
	return MemberResponse{StudentID: m.StudentID, NIS: m.NIS, NISN: m.NISN, Name: m.Name, Gender: m.Gender, Status: m.Status}
}
