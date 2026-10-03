package attempt

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ---- siswa ----

type MyExamResponse struct {
	ScheduleID      uuid.UUID `json:"schedule_id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title           string    `json:"title" example:"PTS Informatika X - Sesi 1"`
	ExamTitle       string    `json:"exam_title" example:"PTS Informatika Kelas X"`
	SubjectName     string    `json:"subject_name" example:"Informatika"`
	Timezone        string    `json:"timezone" example:"Asia/Jakarta"`
	StartsAt        time.Time `json:"starts_at" example:"2025-03-10T07:30:00+07:00"`
	EndsAt          time.Time `json:"ends_at" example:"2025-03-10T09:30:00+07:00"`
	DurationMinutes int16     `json:"duration_minutes" example:"90"`
	TokenEnabled    bool      `json:"token_enabled" example:"true"`
	// TimeState: upcoming | open | finished.
	TimeState string `json:"time_state" example:"open"`
	// AttemptsLeft: sisa kesempatan memulai pengerjaan baru.
	AttemptsLeft  int        `json:"attempts_left" example:"1"`
	AttemptID     *uuid.UUID `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AttemptStatus *string    `json:"attempt_status" example:"in_progress"`
}

type StartRequest struct {
	// Token wajib bila jadwal memakai token; tidak diperlukan untuk melanjutkan pengerjaan.
	Token string `json:"token" validate:"omitempty,max=20" example:"K7QX3M"`
}

type SectionView struct {
	No          int16  `json:"no" example:"1"`
	Title       string `json:"title" example:"Bagian I: Pilihan Ganda"`
	Instruction string `json:"instruction" example:"Pilih satu jawaban yang paling tepat."`
}

type StimulusView struct {
	ID    uuid.UUID `json:"id" example:"8a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title string    `json:"title" example:"Teks bacaan"`
	Body  string    `json:"body" example:"<p>Hutan mangrove ...</p>"`
}

// QuestionView adalah soal untuk siswa: TIDAK memuat kunci, skor, atau pembahasan.
type QuestionView struct {
	ExamQuestionID uuid.UUID       `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Number         int16           `json:"number" example:"1"`
	SectionNo      int16           `json:"section_no" example:"1"`
	Points         float64         `json:"points" example:"2"`
	Type           string          `json:"type" example:"single_choice"`
	Content        json.RawMessage `json:"content" swaggertype:"object"`
	Stimulus       *StimulusView   `json:"stimulus"`
	Answer         json.RawMessage `json:"answer" swaggertype:"object"`
	IsFlagged      bool            `json:"is_flagged" example:"false"`
}

// AttemptView adalah keadaan pengerjaan. Jam server adalah acuan: timer di klien dihitung dari
// remaining_seconds, bukan jam perangkat.
type AttemptView struct {
	ID               uuid.UUID      `json:"id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ScheduleID       uuid.UUID      `json:"schedule_id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Title            string         `json:"title" example:"PTS Informatika X - Sesi 1"`
	AttemptNo        int16          `json:"attempt_no" example:"1"`
	Status           string         `json:"status" example:"in_progress"`
	StartedAt        time.Time      `json:"started_at" example:"2025-03-10T07:31:00+07:00"`
	DeadlineAt       time.Time      `json:"deadline_at" example:"2025-03-10T09:01:00+07:00"`
	SubmittedAt      *time.Time     `json:"submitted_at" example:"2025-03-10T08:45:00+07:00"`
	ServerTime       time.Time      `json:"server_time" example:"2025-03-10T07:45:00+07:00"`
	RemainingSeconds int            `json:"remaining_seconds" example:"4560"`
	Answered         int            `json:"answered" example:"5"`
	Sections         []SectionView  `json:"sections"`
	Questions        []QuestionView `json:"questions"`
}

type SaveAnswerRequest struct {
	// Answer sesuai jenis soal; null = mengosongkan jawaban.
	Answer    json.RawMessage `json:"answer" swaggertype:"object"`
	IsFlagged *bool           `json:"is_flagged" example:"false"`
}

type SaveAnswerResponse struct {
	ExamQuestionID   uuid.UUID `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	IsFlagged        bool      `json:"is_flagged" example:"false"`
	SavedAt          time.Time `json:"saved_at" example:"2025-03-10T07:45:00+07:00"`
	RemainingSeconds int       `json:"remaining_seconds" example:"4560"`
}

type ReviewItem struct {
	ExamQuestionID uuid.UUID       `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Number         int16           `json:"number" example:"1"`
	Type           string          `json:"type" example:"single_choice"`
	Content        json.RawMessage `json:"content" swaggertype:"object"`
	Stimulus       *StimulusView   `json:"stimulus"`
	Answer         json.RawMessage `json:"answer" swaggertype:"object"`
	AnswerKey      json.RawMessage `json:"answer_key" swaggertype:"object"`
	Explanation    *string         `json:"explanation" example:"<p>Monitor menampilkan keluaran.</p>"`
	Score          *float64        `json:"score" example:"2"`
	MaxScore       float64         `json:"max_score" example:"2"`
	GradingStatus  string          `json:"grading_status" example:"auto_graded"`
	Feedback       *string         `json:"feedback" example:"Bagus"`
}

// ResultView: skor hanya dikirim bila result_visibility mengizinkan dan penilaian selesai;
// pembahasan (review) hanya bila review_visibility mengizinkan.
type ResultView struct {
	AttemptID     uuid.UUID    `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Status        string       `json:"status" example:"submitted"`
	SubmittedAt   *time.Time   `json:"submitted_at" example:"2025-03-10T08:45:00+07:00"`
	ScoreVisible  bool         `json:"score_visible" example:"true"`
	GradingStatus string       `json:"grading_status" example:"complete"`
	Message       string       `json:"message" example:"Nilai belum dapat ditampilkan"`
	TotalScore    *float64     `json:"total_score" example:"34"`
	MaxScore      *float64     `json:"max_score" example:"40"`
	ScorePercent  *float64     `json:"score_percent" example:"85"`
	Passed        *bool        `json:"passed" example:"true"`
	Review        []ReviewItem `json:"review,omitempty"`
}

// ---- pengawas ----

type VoidRequest struct {
	Reason string `json:"reason" validate:"required,min=3,max=500" example:"Listrik padam di ruang 3"`
}

type ExtraTimeRequest struct {
	Minutes int16 `json:"minutes" validate:"required,min=1,max=600" example:"10"`
}

type AttemptSummary struct {
	ID            uuid.UUID  `json:"id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ScheduleID    uuid.UUID  `json:"schedule_id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	StudentID     uuid.UUID  `json:"student_id" example:"8c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AttemptNo     int16      `json:"attempt_no" example:"1"`
	Status        string     `json:"status" example:"submitted"`
	SubmitReason  *string    `json:"submit_reason" example:"forced"`
	StartedAt     time.Time  `json:"started_at" example:"2025-03-10T07:31:00Z"`
	DeadlineAt    time.Time  `json:"deadline_at" example:"2025-03-10T09:01:00Z"`
	SubmittedAt   *time.Time `json:"submitted_at" example:"2025-03-10T08:45:00Z"`
	GradingStatus string     `json:"grading_status" example:"pending"`
	TotalScore    *float64   `json:"total_score" example:"34"`
	MaxScore      float64    `json:"max_score" example:"40"`
	ScorePercent  *float64   `json:"score_percent" example:"85"`
	VoidedAt      *time.Time `json:"voided_at" example:"2025-03-10T08:00:00Z"`
	VoidReason    *string    `json:"void_reason" example:"Listrik padam"`
}

// ---- penilaian ----

type QueueQuery struct {
	SchoolID       *uuid.UUID
	ScheduleID     *uuid.UUID
	ExamQuestionID *uuid.UUID
	Page           int
	Limit          int
}

type QueueItem struct {
	AttemptID         uuid.UUID       `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamQuestionID    uuid.UUID       `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ScheduleID        uuid.UUID       `json:"schedule_id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ScheduleTitle     string          `json:"schedule_title" example:"PTS Informatika X - Sesi 1"`
	StudentName       string          `json:"student_name" example:"Ahmad Fauzi"`
	NIS               string          `json:"nis" example:"2024001"`
	Number            int16           `json:"number" example:"5"`
	Type              string          `json:"type" example:"essay"`
	QuestionVersionID uuid.UUID       `json:"question_version_id" example:"1d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Content           json.RawMessage `json:"content" swaggertype:"object"`
	AnswerKey         json.RawMessage `json:"answer_key" swaggertype:"object"`
	Answer            json.RawMessage `json:"answer" swaggertype:"object"`
	GradingStatus     string          `json:"grading_status" example:"pending"`
	AutoScore         *float64        `json:"auto_score" example:"0"`
	MaxScore          float64         `json:"max_score" example:"8"`
}

// ScoreRequest: isi score, atau criteria (nilai per kriteria rubrik) yang dijumlahkan.
type ScoreRequest struct {
	Score    *float64           `json:"score" validate:"omitempty,min=0" example:"6"`
	Criteria map[string]float64 `json:"criteria" example:"k1:3,k2:2,k3:1"`
	Feedback string             `json:"feedback" validate:"omitempty,max=5000" example:"Contoh kurang relevan."`
}

type ScoreResponse struct {
	AttemptID      uuid.UUID `json:"attempt_id" example:"7a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ExamQuestionID uuid.UUID `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ManualScore    float64   `json:"manual_score" example:"6"`
	MaxScore       float64   `json:"max_score" example:"8"`
	GradingStatus  string    `json:"grading_status" example:"graded"`
	// AttemptGradingStatus dan AttemptTotalScore: keadaan pengerjaan setelah skor disimpan.
	AttemptGradingStatus string   `json:"attempt_grading_status" example:"complete"`
	AttemptTotalScore    *float64 `json:"attempt_total_score" example:"34"`
}

type RegradeRequest struct {
	// QuestionVersionID: versi pengganti (konten identik, kunci/penilaian berbeda). Kosong = nilai
	// ulang dengan versi saat ini.
	QuestionVersionID *uuid.UUID `json:"question_version_id" example:"1e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
}

type RegradeResponse struct {
	ExamQuestionID    uuid.UUID `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	QuestionVersionID uuid.UUID `json:"question_version_id" example:"1e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Regraded          int       `json:"regraded" example:"36"`
	Attempts          int       `json:"attempts" example:"36"`
}

type OptionStat struct {
	OptionID string `json:"option_id" example:"b"`
	Total    int    `json:"total" example:"20"`
}

type AnalysisResponse struct {
	ExamQuestionID uuid.UUID `json:"exam_question_id" example:"9d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Type           string    `json:"type" example:"single_choice"`
	Total          int       `json:"total" example:"36"`
	Unanswered     int       `json:"unanswered" example:"2"`
	// DifficultyIndex: rata-rata skor/bobot (0 sulit .. 1 mudah).
	DifficultyIndex *float64     `json:"difficulty_index" example:"0.72"`
	Distribution    []OptionStat `json:"distribution"`
}
