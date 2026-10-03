package exam

import (
	"time"

	"github.com/google/uuid"
)

type ExamRequest struct {
	// SchoolID wajib untuk pengguna platform (tetapi hanya pengguna sekolah yang dapat membuat paket).
	SchoolID    *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID   uuid.UUID  `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title       string     `json:"title" validate:"required,min=3,max=200" example:"PTS Informatika Kelas X"`
	Description string     `json:"description" validate:"omitempty,max=20000" example:"<p>Kerjakan dengan jujur.</p>"`
	GradeLevel  *int16     `json:"grade_level" validate:"omitempty,min=1,max=13" example:"10"`
	// Sections: kosong = satu bagian (no 1) tanpa judul.
	Sections []Section `json:"sections" validate:"omitempty,max=20,dive"`
}

type QuestionItem struct {
	QuestionID uuid.UUID `json:"question_id" validate:"required" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SectionNo  int16     `json:"section_no" validate:"omitempty,min=1,max=20" example:"1"`
	// Points opsional; default = bobot bawaan versi soal.
	Points *float64 `json:"points" validate:"omitempty,min=0,max=9999" example:"2"`
}

// SetQuestionsRequest mengganti seluruh isi paket; urutan array = urutan soal.
type SetQuestionsRequest struct {
	Items []QuestionItem `json:"items" validate:"max=300,dive"`
}

type ListQuery struct {
	Page      int
	Limit     int
	SchoolID  *uuid.UUID
	SubjectID *uuid.UUID
	Status    string
	Search    string
	Mine      bool
}

type ExamQuestionResponse struct {
	ID                uuid.UUID `json:"id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	QuestionID        uuid.UUID `json:"question_id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	QuestionVersionID uuid.UUID `json:"question_version_id" example:"1d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	VersionNo         int       `json:"version_no" example:"1"`
	TypeCode          string    `json:"type_code" example:"single_choice"`
	Preview           string    `json:"preview" example:"Manakah yang termasuk perangkat keluaran?"`
	Position          int16     `json:"position" example:"1"`
	SectionNo         int16     `json:"section_no" example:"1"`
	Points            float64   `json:"points" example:"2"`
}

type ExamResponse struct {
	ID            uuid.UUID              `json:"id" example:"2e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID      uuid.UUID              `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID     uuid.UUID              `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectName   string                 `json:"subject_name" example:"Informatika"`
	Title         string                 `json:"title" example:"PTS Informatika Kelas X"`
	Description   *string                `json:"description" example:"<p>Kerjakan dengan jujur.</p>"`
	GradeLevel    *int16                 `json:"grade_level" example:"10"`
	Sections      []Section              `json:"sections"`
	Status        string                 `json:"status" example:"draft"`
	QuestionCount int                    `json:"question_count" example:"20"`
	TotalPoints   float64                `json:"total_points" example:"40"`
	PublishedAt   *time.Time             `json:"published_at" example:"2025-01-15T08:00:00Z"`
	CreatedBy     uuid.UUID              `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatorName   string                 `json:"creator_name" example:"Bu Rina"`
	CanEdit       bool                   `json:"can_edit" example:"true"`
	Questions     []ExamQuestionResponse `json:"questions,omitempty"`
	CreatedAt     time.Time              `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt     time.Time              `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

// ExamInfo adalah ringkasan paket untuk modul lain (jadwal, pengerjaan).
type ExamInfo struct {
	ID          uuid.UUID
	SchoolID    uuid.UUID
	SubjectID   uuid.UUID
	Title       string
	Status      string
	TotalPoints float64
	Sections    []Section
}
