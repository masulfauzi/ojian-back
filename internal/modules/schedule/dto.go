package schedule

import (
	"time"

	"github.com/google/uuid"
)

// ScheduleRequest dipakai untuk membuat dan mengubah jadwal. Waktu dalam RFC 3339 dengan zona
// waktu (mis. 2025-03-10T07:30:00+07:00); disimpan UTC.
type ScheduleRequest struct {
	// SchoolID wajib untuk pengguna platform (tetapi hanya pengguna sekolah yang dapat membuat jadwal).
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamID   uuid.UUID  `json:"exam_id" validate:"required" example:"2e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// ExamEventID: event ujian induk (harus aktif). Semester dan tahun pelajaran mengikuti event;
	// waktu jadwal harus di dalam rentang tanggal event.
	ExamEventID uuid.UUID `json:"exam_event_id" validate:"required" example:"9e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title       string    `json:"title" validate:"required,min=3,max=200" example:"PTS Informatika X - Sesi 1"`
	// Category: main (utama, default) | makeup (susulan) | remedial. Jenis ujian diwarisi dari event.
	Category        string    `json:"category" validate:"omitempty,oneof=main makeup remedial" example:"main"`
	StartsAt        time.Time `json:"starts_at" validate:"required" example:"2025-03-10T07:30:00+07:00"`
	EndsAt          time.Time `json:"ends_at" validate:"required" example:"2025-03-10T09:30:00+07:00"`
	DurationMinutes int16     `json:"duration_minutes" validate:"required,min=1,max=600" example:"90"`
	// HardDeadline default true: pengerjaan tidak boleh melewati ends_at.
	HardDeadline     *bool `json:"hard_deadline" example:"true"`
	ShuffleQuestions bool  `json:"shuffle_questions" example:"true"`
	ShuffleOptions   bool  `json:"shuffle_options" example:"true"`
	TokenEnabled     bool  `json:"token_enabled" example:"true"`
	// TokenLength default 6.
	TokenLength int16 `json:"token_length" validate:"omitempty,min=4,max=10" example:"6"`
	// TokenRotateMinutes kosong = token tetap.
	TokenRotateMinutes *int16 `json:"token_rotate_minutes" validate:"omitempty,min=1,max=240" example:"15"`
	// MaxAttempts default 1.
	MaxAttempts int16 `json:"max_attempts" validate:"omitempty,min=1,max=10" example:"1"`
	// ScorePolicy default best.
	ScorePolicy  string   `json:"score_policy" validate:"omitempty,oneof=best latest first" example:"best"`
	PassingScore *float64 `json:"passing_score" validate:"omitempty,min=0,max=100" example:"75"`
	// ResultVisibility default hidden.
	ResultVisibility string `json:"result_visibility" validate:"omitempty,oneof=hidden after_submit after_end manual" example:"after_end"`
	// ReviewVisibility default hidden.
	ReviewVisibility string `json:"review_visibility" validate:"omitempty,oneof=hidden after_end manual" example:"hidden"`
}

type ListQuery struct {
	Page        int
	Limit       int
	SchoolID    *uuid.UUID
	ExamID      *uuid.UUID
	ExamEventID *uuid.UUID
	SemesterID  *uuid.UUID
	Status      string
	Search      string
	Mine        bool
}

type ClassesRequest struct {
	ClassIDs []uuid.UUID `json:"class_ids" validate:"max=200" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type AddParticipantRequest struct {
	StudentID uuid.UUID `json:"student_id" validate:"required" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Note      string    `json:"note" validate:"omitempty,max=500" example:"Susulan karena sakit"`
}

// UpdateParticipantRequest: field yang tidak dikirim tidak diubah.
type UpdateParticipantRequest struct {
	ExtraTimeMinutes *int16  `json:"extra_time_minutes" validate:"omitempty,min=0,max=600" example:"15"`
	ExtraAttempts    *int16  `json:"extra_attempts" validate:"omitempty,min=0,max=10" example:"1"`
	Status           *string `json:"status" validate:"omitempty,oneof=eligible excluded" example:"eligible"`
	Note             *string `json:"note" validate:"omitempty,max=500" example:"Tambahan waktu karena gangguan listrik"`
}

type ExtendRequest struct {
	EndsAt time.Time `json:"ends_at" validate:"required" example:"2025-03-10T10:00:00+07:00"`
}

type RemedialRequest struct {
	// Threshold: batas nilai (persen); kosong = KKM jadwal asal.
	Threshold       *float64  `json:"threshold" validate:"omitempty,min=0,max=100" example:"75"`
	Title           string    `json:"title" validate:"omitempty,min=3,max=200" example:"Remedial PTS Informatika X"`
	StartsAt        time.Time `json:"starts_at" validate:"required" example:"2025-03-17T07:30:00+07:00"`
	EndsAt          time.Time `json:"ends_at" validate:"required" example:"2025-03-17T09:30:00+07:00"`
	DurationMinutes int16     `json:"duration_minutes" validate:"omitempty,min=1,max=600" example:"60"`
}

type ClassResponse struct {
	ID         uuid.UUID `json:"id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name       string    `json:"name" example:"X IPA 1"`
	GradeLevel int16     `json:"grade_level" example:"10"`
}

type ScheduleResponse struct {
	ID                   uuid.UUID  `json:"id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SchoolID             uuid.UUID  `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamID               uuid.UUID  `json:"exam_id" example:"2e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamTitle            string     `json:"exam_title" example:"PTS Informatika Kelas X"`
	SubjectID            uuid.UUID  `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectName          string     `json:"subject_name" example:"Informatika"`
	ExamEventID          uuid.UUID  `json:"exam_event_id" example:"9e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamEventName        string     `json:"exam_event_name" example:"PTS Ganjil 2026/2027"`
	ExamEventStatus      string     `json:"exam_event_status" example:"active"`
	SemesterID           uuid.UUID  `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID       uuid.UUID  `json:"academic_year_id" example:"4b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title                string     `json:"title" example:"PTS Informatika X - Sesi 1"`
	Category             string     `json:"category" example:"main"`
	RemedialOfScheduleID *uuid.UUID `json:"remedial_of_schedule_id" example:"9b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Timezone             string     `json:"timezone" example:"Asia/Jakarta"`
	StartsAt             time.Time  `json:"starts_at" example:"2025-03-10T07:30:00+07:00"`
	EndsAt               time.Time  `json:"ends_at" example:"2025-03-10T09:30:00+07:00"`
	DurationMinutes      int16      `json:"duration_minutes" example:"90"`
	HardDeadline         bool       `json:"hard_deadline" example:"true"`
	ShuffleQuestions     bool       `json:"shuffle_questions" example:"true"`
	ShuffleOptions       bool       `json:"shuffle_options" example:"true"`
	TokenEnabled         bool       `json:"token_enabled" example:"true"`
	TokenLength          int16      `json:"token_length" example:"6"`
	TokenRotateMinutes   *int16     `json:"token_rotate_minutes" example:"15"`
	MaxAttempts          int16      `json:"max_attempts" example:"1"`
	ScorePolicy          string     `json:"score_policy" example:"best"`
	PassingScore         *float64   `json:"passing_score" example:"75"`
	ResultVisibility     string     `json:"result_visibility" example:"after_end"`
	ReviewVisibility     string     `json:"review_visibility" example:"hidden"`
	Status               string     `json:"status" example:"published"`
	// TimeState diturunkan dari waktu server: upcoming | open | finished.
	TimeState          string          `json:"time_state" example:"upcoming"`
	HasAttempts        bool            `json:"has_attempts" example:"false"`
	PublishedAt        *time.Time      `json:"published_at" example:"2025-03-01T08:00:00+07:00"`
	ResultsPublishedAt *time.Time      `json:"results_published_at" example:"2025-03-11T08:00:00+07:00"`
	CreatedBy          uuid.UUID       `json:"created_by" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	CreatorName        string          `json:"creator_name" example:"Bu Rina"`
	CanEdit            bool            `json:"can_edit" example:"true"`
	Classes            []ClassResponse `json:"classes,omitempty"`
	CreatedAt          time.Time       `json:"created_at" example:"2025-03-01T08:00:00+07:00"`
	UpdatedAt          time.Time       `json:"updated_at" example:"2025-03-01T08:00:00+07:00"`
}

type ConflictResponse struct {
	ID       uuid.UUID `json:"id" example:"9c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title    string    `json:"title" example:"PTS Matematika X"`
	StartsAt time.Time `json:"starts_at" example:"2025-03-10T08:00:00+07:00"`
	EndsAt   time.Time `json:"ends_at" example:"2025-03-10T10:00:00+07:00"`
}

// ClassesResponse: Warnings berisi jadwal lain yang bentrok untuk kelas yang sama (hanya peringatan).
type ClassesResponse struct {
	Classes  []ClassResponse    `json:"classes"`
	Warnings []ConflictResponse `json:"warnings"`
}

type ParticipantResponse struct {
	StudentID        uuid.UUID  `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name             string     `json:"name" example:"Ahmad Fauzi"`
	NIS              string     `json:"nis" example:"2024001"`
	NISN             string     `json:"nisn" example:"0012345678"`
	ClassID          *uuid.UUID `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName        *string    `json:"class_name" example:"X IPA 1"`
	Source           string     `json:"source" example:"class"`
	Status           string     `json:"status" example:"eligible"`
	ExtraTimeMinutes int16      `json:"extra_time_minutes" example:"0"`
	ExtraAttempts    int16      `json:"extra_attempts" example:"0"`
	Note             *string    `json:"note" example:"Susulan"`
	Attempts         int        `json:"attempts" example:"0"`
	// Preview: true bila belum tersimpan (jadwal draft, dihitung dari kelas target).
	Preview bool `json:"preview" example:"false"`
}

type SyncResponse struct {
	Added int64 `json:"added" example:"3"`
	// Unregistered: siswa aktif kelas target yang dilewati karena belum menjadi peserta berbayar event.
	Unregistered int64 `json:"unregistered" example:"1"`
}

type TokenResponse struct {
	Token              string `json:"token" example:"K7QX3M"`
	TokenLength        int16  `json:"token_length" example:"6"`
	TokenRotateMinutes *int16 `json:"token_rotate_minutes" example:"15"`
	// SecondsLeft: sisa detik sebelum token berganti; null bila token tetap.
	SecondsLeft *int      `json:"seconds_left" example:"412"`
	ServerTime  time.Time `json:"server_time" example:"2025-03-10T07:25:00+07:00"`
}

type MonitorItem struct {
	StudentID        uuid.UUID `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name             string    `json:"name" example:"Ahmad Fauzi"`
	NIS              string    `json:"nis" example:"2024001"`
	ClassName        *string   `json:"class_name" example:"X IPA 1"`
	ExtraTimeMinutes int16     `json:"extra_time_minutes" example:"0"`
	// State: not_started | in_progress | submitted.
	State       string     `json:"state" example:"in_progress"`
	AttemptID   *uuid.UUID `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AttemptNo   *int16     `json:"attempt_no" example:"1"`
	StartedAt   *time.Time `json:"started_at" example:"2025-03-10T07:31:00+07:00"`
	DeadlineAt  *time.Time `json:"deadline_at" example:"2025-03-10T09:01:00+07:00"`
	SubmittedAt *time.Time `json:"submitted_at" example:"2025-03-10T08:45:00+07:00"`
	Answered    int        `json:"answered" example:"12"`
}

type MonitorSummary struct {
	Total      int `json:"total" example:"36"`
	NotStarted int `json:"not_started" example:"4"`
	InProgress int `json:"in_progress" example:"30"`
	Submitted  int `json:"submitted" example:"2"`
}

type MonitorResponse struct {
	ServerTime    time.Time      `json:"server_time" example:"2025-03-10T07:45:00+07:00"`
	TimeState     string         `json:"time_state" example:"open"`
	QuestionCount int            `json:"question_count" example:"20"`
	Summary       MonitorSummary `json:"summary"`
	Items         []MonitorItem  `json:"items"`
}

type ResultItem struct {
	StudentID     uuid.UUID  `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name          string     `json:"name" example:"Ahmad Fauzi"`
	NIS           string     `json:"nis" example:"2024001"`
	ClassName     *string    `json:"class_name" example:"X IPA 1"`
	AttemptID     uuid.UUID  `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AttemptNo     int16      `json:"attempt_no" example:"1"`
	TotalScore    *float64   `json:"total_score" example:"34"`
	MaxScore      float64    `json:"max_score" example:"40"`
	ScorePercent  *float64   `json:"score_percent" example:"85"`
	GradingStatus string     `json:"grading_status" example:"complete"`
	Passed        *bool      `json:"passed" example:"true"`
	SubmittedAt   *time.Time `json:"submitted_at" example:"2025-03-10T08:45:00+07:00"`
}

type ResultSummary struct {
	Participants int      `json:"participants" example:"36"`
	Submitted    int      `json:"submitted" example:"34"`
	Pending      int      `json:"pending_grading" example:"2"`
	Average      *float64 `json:"average_percent" example:"78.5"`
	Passed       int      `json:"passed" example:"30"`
}

type ResultsResponse struct {
	ScorePolicy        string        `json:"score_policy" example:"best"`
	PassingScore       *float64      `json:"passing_score" example:"75"`
	ResultsPublishedAt *time.Time    `json:"results_published_at" example:"2025-03-11T08:00:00+07:00"`
	Summary            ResultSummary `json:"summary"`
	Items              []ResultItem  `json:"items"`
}

// ---- untuk modul lain (attempt) lewat adapter ----

// Info adalah pengaturan jadwal yang dibutuhkan modul pengerjaan.
type Info struct {
	ID                 uuid.UUID
	SchoolID           uuid.UUID
	ExamID             uuid.UUID
	Title              string
	Status             string
	StartsAt           time.Time
	EndsAt             time.Time
	DurationMinutes    int16
	ShuffleQuestions   bool
	ShuffleOptions     bool
	TokenEnabled       bool
	TokenLength        int16
	TokenRotateMinutes *int16
	TokenSecret        []byte
	MaxAttempts        int16
	PassingScore       *float64
	ResultVisibility   string
	ReviewVisibility   string
	ResultsPublishedAt *time.Time
	CreatedBy          uuid.UUID
	Timezone           string
	ExamEventID        uuid.UUID
	// EventStatus: status event induk; pengerjaan hanya dapat dimulai bila active.
	EventStatus string
}
