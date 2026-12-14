package question

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

const (
	StatusDraft    = "draft"
	StatusActive   = "active"
	StatusArchived = "archived"

	VisibilityPrivate = "private"
	VisibilitySchool  = "school"
)

// QuestionType adalah entity GORM untuk tabel referensi question_types.
type QuestionType struct {
	Code      string `gorm:"primaryKey"`
	Name      string
	Grading   string
	IsActive  bool
	SortOrder int16
}

func (QuestionType) TableName() string { return "question_types" }

// Question adalah identitas dan metadata soal. Isi soal ada di QuestionVersion.
type Question struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID         uuid.UUID `gorm:"type:uuid"`
	TypeCode         string
	SubjectID        uuid.UUID `gorm:"type:uuid"`
	CreatedBy        uuid.UUID `gorm:"type:uuid"`
	Status           string
	Visibility       string
	GradeLevel       *int16
	Difficulty       *int16
	CognitiveLevel   *string
	Topic            *string
	Tags             database.StringArray `gorm:"type:text[]"`
	SearchText       string
	CurrentVersionID *uuid.UUID `gorm:"type:uuid"`
	CopiedFromID     *uuid.UUID `gorm:"type:uuid"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        gorm.DeletedAt
}

func (Question) TableName() string { return "questions" }

// QuestionVersion adalah isi soal pada satu versi. AnswerKey bersifat RAHASIA: jangan pernah
// dikirim ke siswa (gunakan jalur baca StudentVersion).
type QuestionVersion struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	QuestionID    uuid.UUID `gorm:"type:uuid"`
	SchoolID      uuid.UUID `gorm:"type:uuid"`
	QuestionType  string    `gorm:"column:question_type"`
	VersionNo     int
	StimulusID    *uuid.UUID    `gorm:"type:uuid"`
	Content       database.JSON `gorm:"type:jsonb"`
	AnswerKey     database.JSON `gorm:"type:jsonb"`
	Scoring       database.JSON `gorm:"type:jsonb"`
	DefaultPoints float64
	Explanation   *string
	IsLocked      bool
	CreatedBy     uuid.UUID `gorm:"type:uuid"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (QuestionVersion) TableName() string { return "question_versions" }

// QuestionVersionMedia mencatat media yang dipakai sebuah versi soal.
type QuestionVersionMedia struct {
	QuestionVersionID uuid.UUID `gorm:"type:uuid;primaryKey"`
	MediaID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt         time.Time
}

func (QuestionVersionMedia) TableName() string { return "question_version_media" }

// Stimulus adalah teks bacaan yang dipakai beberapa soal.
type Stimulus struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID  uuid.UUID `gorm:"type:uuid"`
	Title     string
	Body      string
	CreatedBy uuid.UUID `gorm:"type:uuid"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt
}

func (Stimulus) TableName() string { return "stimuli" }

// ListRow adalah baris daftar bank soal (query 9.1) dengan nama mapel dan pembuat.
type ListRow struct {
	Question
	VersionNo     int
	DefaultPoints float64
	SubjectName   string
	CreatorName   string
}

// StudentVersion adalah hasil jalur baca penyajian: TIDAK memuat kunci, penilaian, maupun
// pembahasan (aturan 8).
type StudentVersion struct {
	ID            uuid.UUID
	QuestionType  string
	Content       database.JSON
	StimulusID    *uuid.UUID
	StimulusTitle *string
	StimulusBody  *string
}
