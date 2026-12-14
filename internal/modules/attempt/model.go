package attempt

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
)

const (
	StatusInProgress = "in_progress"
	StatusSubmitted  = "submitted"
	StatusVoided     = "voided"

	ReasonManual  = "manual"
	ReasonTimeout = "timeout"
	ReasonForced  = "forced"

	GradingPending  = "pending"
	GradingPartial  = "partial"
	GradingComplete = "complete"

	AnswerPending     = "pending"
	AnswerAutoGraded  = "auto_graded"
	AnswerNeedsReview = "needs_review"
	AnswerGraded      = "graded"
)

// Attempt adalah satu percobaan pengerjaan. DeadlineAt dihitung database (jam server).
type Attempt struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID      uuid.UUID `gorm:"type:uuid"`
	ScheduleID    uuid.UUID `gorm:"type:uuid"`
	StudentID     uuid.UUID `gorm:"type:uuid"`
	AttemptNo     int16
	Status        string
	StartedAt     time.Time
	DeadlineAt    time.Time
	SubmittedAt   *time.Time
	SubmitReason  *string
	GradingStatus string
	TotalScore    *float64
	MaxScore      float64
	ScorePercent  *float64 `gorm:"->"`
	IPAddress     *string  `gorm:"column:ip_address"`
	UserAgent     *string
	VoidedBy      *uuid.UUID `gorm:"type:uuid"`
	VoidedAt      *time.Time
	VoidReason    *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (Attempt) TableName() string { return "exam_attempts" }

// Answer adalah jawaban satu soal pada satu percobaan; dibuat saat pengerjaan dimulai.
type Answer struct {
	AttemptID       uuid.UUID `gorm:"type:uuid;primaryKey"`
	ExamQuestionID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID        uuid.UUID `gorm:"type:uuid"`
	Position        int16
	ShuffleSeed     int32
	MaxScore        float64
	Answer          database.JSON `gorm:"type:jsonb"`
	IsFlagged       bool
	AnsweredAt      *time.Time
	GradingStatus   string
	AutoScore       *float64
	ManualScore     *float64
	FinalScore      *float64      `gorm:"->"`
	GradingDetail   database.JSON `gorm:"type:jsonb"`
	GradedVersionID *uuid.UUID    `gorm:"type:uuid"`
	GradedBy        *uuid.UUID    `gorm:"type:uuid"`
	GradedAt        *time.Time
	Feedback        *string
	CreatedAt       time.Time
}

func (Answer) TableName() string { return "answers" }

// AnswerRow adalah jawaban beserta soal paket (versi terkunci, bagian, jenis).
type AnswerRow struct {
	Answer
	QuestionID        uuid.UUID
	QuestionVersionID uuid.UUID
	SectionNo         int16
	TypeCode          string
}

// ParticipantState adalah keadaan peserta yang menentukan boleh tidaknya memulai.
type ParticipantState struct {
	Status        string
	ExtraAttempts int16
	Attempts      int
}

// MyExamRow adalah jadwal milik siswa (query 9.1).
type MyExamRow struct {
	ScheduleID      uuid.UUID
	Title           string
	ExamTitle       string
	SubjectName     string
	StartsAt        time.Time
	EndsAt          time.Time
	DurationMinutes int16
	TokenEnabled    bool
	MaxAttempts     int16
	ExtraAttempts   int16
	Attempts        int
	AttemptID       *uuid.UUID
	AttemptStatus   *string
	Timezone        string
}

// GradeUpdate adalah hasil penilaian satu jawaban.
type GradeUpdate struct {
	ExamQuestionID  uuid.UUID
	Status          string
	AutoScore       *float64
	Detail          database.JSON
	GradedVersionID uuid.UUID
}

// ExamQuestionRef adalah soal paket untuk penilaian ulang dan analisis.
type ExamQuestionRef struct {
	ID                uuid.UUID
	SchoolID          uuid.UUID
	ExamID            uuid.UUID
	QuestionID        uuid.UUID
	QuestionVersionID uuid.UUID
	TypeCode          string
	Points            float64
}

// QueueRow adalah jawaban yang menunggu penilaian guru (query 9.6 soal.md).
type QueueRow struct {
	AttemptID         uuid.UUID
	ExamQuestionID    uuid.UUID
	ScheduleID        uuid.UUID
	ScheduleTitle     string
	StudentName       string
	NIS               string `gorm:"column:nis"`
	Position          int16
	TypeCode          string
	QuestionVersionID uuid.UUID
	Answer            database.JSON
	GradingStatus     string
	AutoScore         *float64
	MaxScore          float64
}

type OptionCount struct {
	OptionID string
	Total    int
}

type ItemStats struct {
	Total           int
	Unanswered      int
	DifficultyIndex *float64
}
