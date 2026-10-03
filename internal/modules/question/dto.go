package question

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// QuestionInput adalah field bersama create, update, dan validate.
type QuestionInput struct {
	SubjectID      uuid.UUID  `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	GradeLevel     *int16     `json:"grade_level" validate:"omitempty,min=1,max=13" example:"10"`
	Difficulty     *int16     `json:"difficulty" validate:"omitempty,min=1,max=3" example:"2"`
	CognitiveLevel string     `json:"cognitive_level" validate:"omitempty,max=10" example:"C2"`
	Topic          string     `json:"topic" validate:"omitempty,max=200" example:"Perangkat keras komputer"`
	Tags           []string   `json:"tags" validate:"omitempty,max=20,dive,min=1,max=50" example:"hardware,kelas10"`
	Visibility     string     `json:"visibility" validate:"omitempty,oneof=private school" example:"private"`
	StimulusID     *uuid.UUID `json:"stimulus_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// Content: yang dilihat siswa; bentuk sesuai jenis soal (lihat dokumentasi format JSON).
	Content json.RawMessage `json:"content" validate:"required" swaggertype:"object"`
	// AnswerKey: RAHASIA, tidak pernah dikirim ke siswa.
	AnswerKey json.RawMessage `json:"answer_key" validate:"required" swaggertype:"object"`
	// Scoring: {"mode":"all_or_nothing"|"partial","wrong_penalty":0..1}; default all_or_nothing.
	Scoring       json.RawMessage `json:"scoring" swaggertype:"object"`
	DefaultPoints *float64        `json:"default_points" validate:"omitempty,min=0,max=9999" example:"1"`
	Explanation   string          `json:"explanation" example:"<p>Monitor menampilkan keluaran.</p>"`
}

type CreateQuestionRequest struct {
	// SchoolID wajib untuk pengguna platform (tetapi hanya pengguna sekolah yang dapat membuat soal).
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TypeCode string     `json:"type_code" validate:"required,max=30" example:"single_choice"`
	QuestionInput
}

// UpdateQuestionRequest mengganti metadata dan isi versi aktif. Jenis soal tidak dapat diubah.
type UpdateQuestionRequest struct {
	QuestionInput
}

type ValidateQuestionRequest struct {
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TypeCode string     `json:"type_code" validate:"required,max=30" example:"single_choice"`
	QuestionInput
	// PreviewSeed menentukan pengacakan pratinjau siswa.
	PreviewSeed int32 `json:"preview_seed" example:"1"`
}

type StatusRequest struct {
	Status string `json:"status" validate:"required,oneof=draft active archived" example:"active"`
}

type ListQuery struct {
	Page      int
	Limit     int
	SchoolID  *uuid.UUID
	SubjectID *uuid.UUID
	TypeCode  string
	Status    string
	Tags      []string
	Search    string
	Mine      bool
}

type VersionResponse struct {
	ID            uuid.UUID       `json:"id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	VersionNo     int             `json:"version_no" example:"1"`
	StimulusID    *uuid.UUID      `json:"stimulus_id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Content       json.RawMessage `json:"content" swaggertype:"object"`
	AnswerKey     json.RawMessage `json:"answer_key" swaggertype:"object"`
	Scoring       json.RawMessage `json:"scoring" swaggertype:"object"`
	DefaultPoints float64         `json:"default_points" example:"1"`
	Explanation   *string         `json:"explanation" example:"<p>Pembahasan</p>"`
	IsLocked      bool            `json:"is_locked" example:"false"`
	MediaIDs      []uuid.UUID     `json:"media_ids"`
	CreatedBy     uuid.UUID       `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedAt     time.Time       `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt     time.Time       `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

// VersionSummary adalah ringkasan versi untuk riwayat.
type VersionSummary struct {
	ID            uuid.UUID `json:"id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	VersionNo     int       `json:"version_no" example:"2"`
	DefaultPoints float64   `json:"default_points" example:"1"`
	IsLocked      bool      `json:"is_locked" example:"true"`
	IsCurrent     bool      `json:"is_current" example:"true"`
	CreatedBy     uuid.UUID `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedAt     time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
}

type QuestionResponse struct {
	ID             uuid.UUID        `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID       uuid.UUID        `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TypeCode       string           `json:"type_code" example:"single_choice"`
	SubjectID      uuid.UUID        `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedBy      uuid.UUID        `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Status         string           `json:"status" example:"draft"`
	Visibility     string           `json:"visibility" example:"private"`
	GradeLevel     *int16           `json:"grade_level" example:"10"`
	Difficulty     *int16           `json:"difficulty" example:"2"`
	CognitiveLevel *string          `json:"cognitive_level" example:"C2"`
	Topic          *string          `json:"topic" example:"Perangkat keras komputer"`
	Tags           []string         `json:"tags"`
	CopiedFromID   *uuid.UUID       `json:"copied_from_id" example:"1b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CanEdit        bool             `json:"can_edit" example:"true"`
	CurrentVersion *VersionResponse `json:"current_version"`
	CreatedAt      time.Time        `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt      time.Time        `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

type QuestionListItem struct {
	ID            uuid.UUID `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TypeCode      string    `json:"type_code" example:"single_choice"`
	SubjectID     uuid.UUID `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectName   string    `json:"subject_name" example:"Informatika"`
	Status        string    `json:"status" example:"active"`
	Visibility    string    `json:"visibility" example:"school"`
	GradeLevel    *int16    `json:"grade_level" example:"10"`
	Difficulty    *int16    `json:"difficulty" example:"2"`
	Topic         *string   `json:"topic" example:"Perangkat keras"`
	Tags          []string  `json:"tags"`
	Preview       string    `json:"preview" example:"Manakah yang termasuk perangkat keluaran?"`
	VersionNo     int       `json:"version_no" example:"1"`
	DefaultPoints float64   `json:"default_points" example:"1"`
	CreatedBy     uuid.UUID `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatorName   string    `json:"creator_name" example:"Bu Rina"`
	CanEdit       bool      `json:"can_edit" example:"true"`
	CreatedAt     time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
}

type StimulusView struct {
	ID    uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title string    `json:"title" example:"Teks bacaan: Hutan Mangrove"`
	Body  string    `json:"body" example:"<p>Hutan mangrove ...</p>"`
}

// StudentQuestion adalah soal seperti yang dilihat siswa: TIDAK pernah memuat answer_key,
// scoring, atau explanation (aturan 8).
type StudentQuestion struct {
	QuestionVersionID uuid.UUID       `json:"question_version_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Type              string          `json:"type" example:"single_choice"`
	Content           json.RawMessage `json:"content" swaggertype:"object"`
	Stimulus          *StimulusView   `json:"stimulus"`
}

type ValidateResponse struct {
	Valid bool `json:"valid" example:"true"`
	// Content dan AnswerKey setelah sanitasi HTML (yang akan disimpan).
	Content   json.RawMessage `json:"content" swaggertype:"object"`
	AnswerKey json.RawMessage `json:"answer_key" swaggertype:"object"`
	Preview   StudentQuestion `json:"preview"`
	MediaIDs  []uuid.UUID     `json:"media_ids"`
}

type QuestionTypeResponse struct {
	Code    string `json:"code" example:"single_choice"`
	Name    string `json:"name" example:"Pilihan Ganda"`
	Grading string `json:"grading" example:"auto"`
}

type StimulusRequest struct {
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title    string     `json:"title" validate:"required,min=2,max=200" example:"Teks bacaan: Hutan Mangrove"`
	Body     string     `json:"body" validate:"required,max=200000" example:"<p>Hutan mangrove ...</p>"`
}

type StimulusResponse struct {
	ID        uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID  uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title     string    `json:"title" example:"Teks bacaan: Hutan Mangrove"`
	Body      string    `json:"body" example:"<p>Hutan mangrove ...</p>"`
	CreatedBy uuid.UUID `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatedAt time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2025-01-15T08:00:00Z"`
}

func toVersionResponse(v *QuestionVersion, media []uuid.UUID) *VersionResponse {
	if media == nil {
		media = []uuid.UUID{}
	}
	return &VersionResponse{
		ID: v.ID, VersionNo: v.VersionNo, StimulusID: v.StimulusID, Content: v.Content.Raw(), AnswerKey: v.AnswerKey.Raw(),
		Scoring: v.Scoring.Raw(), DefaultPoints: v.DefaultPoints, Explanation: v.Explanation, IsLocked: v.IsLocked,
		MediaIDs: media, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func toQuestionResponse(q *Question, canEdit bool, v *VersionResponse) QuestionResponse {
	tags := []string(q.Tags)
	if tags == nil {
		tags = []string{}
	}
	return QuestionResponse{
		ID: q.ID, SchoolID: q.SchoolID, TypeCode: q.TypeCode, SubjectID: q.SubjectID, CreatedBy: q.CreatedBy,
		Status: q.Status, Visibility: q.Visibility, GradeLevel: q.GradeLevel, Difficulty: q.Difficulty,
		CognitiveLevel: q.CognitiveLevel, Topic: q.Topic, Tags: tags, CopiedFromID: q.CopiedFromID,
		CanEdit: canEdit, CurrentVersion: v, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt,
	}
}

func toStimulusResponse(s *Stimulus) StimulusResponse {
	return StimulusResponse{ID: s.ID, SchoolID: s.SchoolID, Title: s.Title, Body: s.Body, CreatedBy: s.CreatedBy,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}
