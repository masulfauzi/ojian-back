package schedule

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
)

const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusCancelled = "cancelled"

	CategoryMain     = "main"
	CategoryMakeup   = "makeup"
	CategoryRemedial = "remedial"

	SourceClass  = "class"
	SourceManual = "manual"

	ParticipantEligible = "eligible"
	ParticipantExcluded = "excluded"

	VisibilityHidden      = "hidden"
	VisibilityAfterSubmit = "after_submit"
	VisibilityAfterEnd    = "after_end"
	VisibilityManual      = "manual"
)

// Schedule adalah jadwal ujian. Waktu disimpan UTC dan ditampilkan menurut zona waktu sekolah.
type Schedule struct {
	ID                   uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID             uuid.UUID `gorm:"type:uuid"`
	ExamID               uuid.UUID `gorm:"type:uuid"`
	ExamEventID          uuid.UUID `gorm:"type:uuid"`
	SemesterID           uuid.UUID `gorm:"type:uuid"`
	AcademicYearID       uuid.UUID `gorm:"type:uuid"`
	Title                string
	Category             string
	RemedialOfScheduleID *uuid.UUID `gorm:"type:uuid"`
	StartsAt             time.Time
	EndsAt               time.Time
	DurationMinutes      int16
	HardDeadline         bool
	ShuffleQuestions     bool
	ShuffleOptions       bool
	TokenEnabled         bool
	TokenLength          int16
	TokenRotateMinutes   *int16
	// TokenSecret tidak pernah dikirim ke klien maupun dicatat di log.
	TokenSecret        []byte `json:"-"`
	MaxAttempts        int16
	ScorePolicy        string
	PassingScore       *float64
	ResultVisibility   string
	ReviewVisibility   string
	Settings           database.JSON `gorm:"type:jsonb"`
	Status             string
	PublishedAt        *time.Time
	ResultsPublishedAt *time.Time
	CreatedBy          uuid.UUID `gorm:"type:uuid"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (Schedule) TableName() string { return "exam_schedules" }

// ScheduleRow adalah jadwal beserta data tampilan dari tabel lain.
type ScheduleRow struct {
	Schedule
	ExamTitle   string
	SubjectID   uuid.UUID
	SubjectName string
	CreatorName string
	Timezone    string

	ExamEventName   string
	ExamEventStatus string
}

type ScheduleClass struct {
	ScheduleID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	ClassID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	AcademicYearID uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
}

func (ScheduleClass) TableName() string { return "exam_schedule_classes" }

type ClassRef struct {
	ID         uuid.UUID
	Name       string
	GradeLevel int16
}

type Participant struct {
	ScheduleID       uuid.UUID  `gorm:"type:uuid;primaryKey"`
	StudentID        uuid.UUID  `gorm:"type:uuid;primaryKey"`
	SchoolID         uuid.UUID  `gorm:"type:uuid"`
	ClassID          *uuid.UUID `gorm:"type:uuid"`
	Source           string
	Status           string
	ExtraTimeMinutes int16
	ExtraAttempts    int16
	Note             *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (Participant) TableName() string { return "exam_participants" }

// ParticipantRow adalah peserta beserta identitas siswa. Preview = belum tersimpan (dihitung dari kelas).
type ParticipantRow struct {
	Participant
	Name      string
	NIS       string `gorm:"column:nis"`
	NISN      string `gorm:"column:nisn"`
	ClassName *string
	Attempts  int
	Preview   bool
}

// Conflict adalah jadwal lain yang waktunya bertabrakan untuk kelas yang sama (query 9.8).
type Conflict struct {
	ID       uuid.UUID
	Title    string
	StartsAt time.Time
	EndsAt   time.Time
}

// MonitorRow adalah keadaan satu peserta (query 9.5).
type MonitorRow struct {
	StudentID        uuid.UUID
	Name             string
	NIS              string `gorm:"column:nis"`
	ClassName        *string
	ExtraTimeMinutes int16
	State            string
	AttemptID        *uuid.UUID
	AttemptNo        *int16
	StartedAt        *time.Time
	DeadlineAt       *time.Time
	SubmittedAt      *time.Time
	Answered         int
	QuestionCount    int
}

// ResultRow adalah nilai satu siswa sesuai score_policy (query 9.6).
type ResultRow struct {
	StudentID     uuid.UUID
	Name          string
	NIS           string `gorm:"column:nis"`
	ClassName     *string
	AttemptID     uuid.UUID
	AttemptNo     int16
	TotalScore    *float64
	MaxScore      float64
	ScorePercent  *float64
	GradingStatus string
	SubmittedAt   *time.Time
}
