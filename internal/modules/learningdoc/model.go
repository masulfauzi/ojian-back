package learningdoc

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Satuan kewajiban sebuah jenis perangkat.
const (
	ScopeSubject = "subject" // satu dokumen per guru × mapel × tingkat
	ScopeClass   = "class"   // satu dokumen per guru × mapel × kelas
)

// Status pengumpulan. Kewajiban tanpa baris pengumpulan berstatus pending.
const (
	StatusPending   = "pending"
	StatusSubmitted = "submitted"
	StatusRevision  = "revision"
	StatusApproved  = "approved"
)

// Aksi yang dicatat di riwayat.
const (
	ActionUpload   = "upload"
	ActionRemove   = "remove"
	ActionSubmit   = "submit"
	ActionApprove  = "approve"
	ActionRevision = "revision"
	ActionReopen   = "reopen"
)

// DocType adalah jenis perangkat pembelajaran sekolah (mis. Modul Ajar, Prota).
type DocType struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID    uuid.UUID `gorm:"type:uuid"`
	Code        string
	Name        string
	Description *string
	Scope       string
	IsRequired  bool
	SortOrder   int16
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (DocType) TableName() string { return "learning_doc_types" }

// Requirement adalah pengaturan satu jenis perangkat pada satu semester.
type Requirement struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey"`
	SchoolID   uuid.UUID  `gorm:"type:uuid"`
	SemesterID uuid.UUID  `gorm:"type:uuid"`
	DocTypeID  uuid.UUID  `gorm:"type:uuid"`
	DueDate    *date.Date `gorm:"type:date"`
	IsActive   bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (Requirement) TableName() string { return "learning_doc_requirements" }

// Submission adalah pengumpulan satu kewajiban.
type Submission struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID    uuid.UUID `gorm:"type:uuid"`
	SemesterID  uuid.UUID `gorm:"type:uuid"`
	DocTypeID   uuid.UUID `gorm:"type:uuid"`
	TeacherID   uuid.UUID `gorm:"type:uuid"`
	SubjectID   uuid.UUID `gorm:"type:uuid"`
	GradeLevel  *int16
	ClassID     *uuid.UUID `gorm:"type:uuid"`
	Status      string
	Version     int
	SubmittedAt *time.Time
	ReviewerID  *uuid.UUID `gorm:"type:uuid"`
	ReviewedAt  *time.Time
	ReviewNote  *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Submission) TableName() string { return "learning_doc_submissions" }

// SubmissionRow adalah pengumpulan beserta nama jenis, guru, mapel, kelas, dan peninjau.
type SubmissionRow struct {
	Submission
	DocTypeCode     string
	DocTypeName     string
	DocTypeScope    string
	TeacherName     string
	TeacherUsername string
	SubjectCode     string
	SubjectName     string
	ClassName       *string
	ClassGrade      *int16
	ReviewerName    *string
	FileCount       int
}

// FileLink menautkan berkas media ke pengumpulan.
type FileLink struct {
	SubmissionID uuid.UUID `gorm:"type:uuid;primaryKey"`
	MediaID      uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID     uuid.UUID `gorm:"type:uuid"`
	CreatedAt    time.Time
}

func (FileLink) TableName() string { return "learning_doc_files" }

// FileRow adalah berkas pengumpulan beserta metadata media.
type FileRow struct {
	SubmissionID uuid.UUID
	MediaID      uuid.UUID
	OriginalName string
	MimeType     string
	SizeBytes    int64
	CreatedAt    time.Time
}

// History adalah satu baris riwayat aksi.
type History struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID     uuid.UUID `gorm:"type:uuid"`
	SubmissionID uuid.UUID `gorm:"type:uuid"`
	Action       string
	FromStatus   string
	ToStatus     string
	Version      int
	ActorID      uuid.UUID `gorm:"type:uuid"`
	Note         *string
	CreatedAt    time.Time
}

func (History) TableName() string { return "learning_doc_reviews" }

// HistoryRow adalah riwayat beserta nama pelaku.
type HistoryRow struct {
	History
	ActorName string
}

// Assignment adalah satu tugas mengajar (dari modul teachingassignment lewat adapter).
type Assignment struct {
	TeacherID       uuid.UUID
	TeacherName     string
	TeacherUsername string
	ClassID         uuid.UUID
	ClassName       string
	GradeLevel      int16
	SubjectID       uuid.UUID
	SubjectCode     string
	SubjectName     string
}
