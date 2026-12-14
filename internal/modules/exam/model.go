package exam

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"
)

// Exam adalah paket ujian. Setelah dipublikasikan, soal di dalamnya tidak dapat diubah (dijaga
// trigger database); trigger juga mengunci versi soal serta mengisi QuestionCount dan TotalPoints.
type Exam struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID      uuid.UUID `gorm:"type:uuid"`
	SubjectID     uuid.UUID `gorm:"type:uuid"`
	Title         string
	Description   *string
	GradeLevel    *int16
	Sections      database.JSON `gorm:"type:jsonb"`
	Status        string
	QuestionCount int16
	TotalPoints   float64
	PublishedAt   *time.Time
	CreatedBy     uuid.UUID `gorm:"type:uuid"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     gorm.DeletedAt
}

func (Exam) TableName() string { return "exams" }

// ExamQuestion adalah soal dalam paket, mengunci versi soal yang dipakai.
type ExamQuestion struct {
	ID                uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID          uuid.UUID `gorm:"type:uuid"`
	ExamID            uuid.UUID `gorm:"type:uuid"`
	QuestionID        uuid.UUID `gorm:"type:uuid"`
	QuestionVersionID uuid.UUID `gorm:"type:uuid"`
	Position          int16
	SectionNo         int16
	Points            float64
	CreatedAt         time.Time
}

func (ExamQuestion) TableName() string { return "exam_questions" }

// ExamQuestionRow adalah soal dalam paket beserta jenis, nomor versi, dan cuplikan teks.
type ExamQuestionRow struct {
	ExamQuestion
	TypeCode   string
	VersionNo  int
	SearchText string
}

// ExamRow adalah baris daftar paket beserta nama mapel dan pembuat.
type ExamRow struct {
	Exam
	SubjectName string
	CreatorName string
}

// Section adalah judul dan petunjuk satu bagian paket.
type Section struct {
	No          int16  `json:"no" validate:"required,min=1,max=20" example:"1"`
	Title       string `json:"title" validate:"required,max=200" example:"Bagian I: Pilihan Ganda"`
	Instruction string `json:"instruction" validate:"omitempty,max=2000" example:"Pilih satu jawaban yang paling tepat."`
}
