package learningdoc

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type SemesterRef struct {
	ID           uuid.UUID `json:"id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Term         int16     `json:"term" example:"1"`
	AcademicYear string    `json:"academic_year" example:"2026/2027"`
}

type Ref struct {
	ID   uuid.UUID `json:"id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name string    `json:"name" example:"X-1"`
}

type SubjectRef struct {
	ID   uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code string    `json:"code" example:"MTK"`
	Name string    `json:"name" example:"Matematika"`
}

type TeacherRef struct {
	ID       uuid.UUID `json:"id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name     string    `json:"name" example:"Bu Sari"`
	Username string    `json:"username" example:"198501012010012001"`
}

type DocTypeRef struct {
	ID    uuid.UUID `json:"id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code  string    `json:"code" example:"PROTA"`
	Name  string    `json:"name" example:"Program Tahunan"`
	Scope string    `json:"scope" example:"subject"`
}

// ---- jenis perangkat ----

type DocTypeResponse struct {
	ID          uuid.UUID `json:"id" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code        string    `json:"code" example:"PROTA"`
	Name        string    `json:"name" example:"Program Tahunan"`
	Description *string   `json:"description" example:"Program tahunan"`
	// Scope: subject = satu dokumen per guru × mapel × tingkat; class = per guru × mapel × kelas.
	Scope      string    `json:"scope" example:"subject" enums:"subject,class"`
	IsRequired bool      `json:"is_required" example:"true"`
	SortOrder  int16     `json:"sort_order" example:"10"`
	IsActive   bool      `json:"is_active" example:"true"`
	CreatedAt  time.Time `json:"created_at" example:"2026-07-01T09:00:00+07:00"`
	UpdatedAt  time.Time `json:"updated_at" example:"2026-07-01T09:00:00+07:00"`
}

// DocTypeRequest dipakai untuk tambah dan ubah (PUT mengganti semua field).
type DocTypeRequest struct {
	SchoolID    *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Code        string     `json:"code" validate:"required,max=30" example:"PROTA"`
	Name        string     `json:"name" validate:"required,min=2,max=100" example:"Program Tahunan"`
	Description string     `json:"description" validate:"max=1000" example:"Program tahunan"`
	Scope       string     `json:"scope" validate:"required,oneof=subject class" example:"subject"`
	IsRequired  *bool      `json:"is_required" example:"true"`
	SortOrder   int16      `json:"sort_order" validate:"min=0,max=1000" example:"10"`
	IsActive    *bool      `json:"is_active" example:"true"`
}

type PresetRequest struct {
	SchoolID *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Preset   string     `json:"preset" validate:"required,oneof=merdeka k13" example:"merdeka"`
}

// PresetResponse: kode yang sudah ada dilewati (idempoten).
type PresetResponse struct {
	Preset  string            `json:"preset" example:"merdeka"`
	Created []string          `json:"created" example:"MODUL_AJAR,ATP"`
	Skipped []string          `json:"skipped" example:"PROTA"`
	Items   []DocTypeResponse `json:"items"`
}

// ---- pengaturan semester ----

type RequirementItem struct {
	DocType    DocTypeRef `json:"doc_type"`
	IsRequired bool       `json:"is_required" example:"true"`
	// IsActive: jenis diminta pada semester ini (jenis aktif dan tidak dikecualikan).
	IsActive bool       `json:"is_active" example:"true"`
	DueDate  *date.Date `json:"due_date" swaggertype:"string" example:"2026-08-15"`
	// Configured: sudah ada pengaturan khusus semester ini.
	Configured bool `json:"configured" example:"true"`
}

type RequirementListResponse struct {
	Semester SemesterRef       `json:"semester"`
	Items    []RequirementItem `json:"items"`
}

type RequirementInput struct {
	DocTypeID uuid.UUID `json:"doc_type_id" validate:"required" example:"9a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// DueDate YYYY-MM-DD; kosong/null = tanpa batas waktu.
	DueDate  *string `json:"due_date" example:"2026-08-15"`
	IsActive *bool   `json:"is_active" example:"true"`
}

type RequirementsRequest struct {
	SchoolID *uuid.UUID         `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Items    []RequirementInput `json:"items" validate:"required,min=1,max=100,dive"`
}

// ---- kewajiban & pengumpulan ----

type ObligationResponse struct {
	DocType  DocTypeRef `json:"doc_type"`
	Required bool       `json:"required" example:"true"`
	DueDate  *date.Date `json:"due_date" swaggertype:"string" example:"2026-08-15"`
	Overdue  bool       `json:"overdue" example:"false"`
	Teacher  TeacherRef `json:"teacher"`
	Subject  SubjectRef `json:"subject"`
	// GradeLevel: tingkat (scope subject) atau tingkat kelas (scope class).
	GradeLevel int16 `json:"grade_level" example:"10"`
	// Class hanya untuk scope class.
	Class *Ref `json:"class,omitempty"`
	// Classes: kelas yang tercakup (scope subject).
	Classes      []string   `json:"classes,omitempty" example:"X-1,X-2"`
	Status       string     `json:"status" example:"pending" enums:"pending,submitted,revision,approved"`
	SubmissionID *uuid.UUID `json:"submission_id" example:"1c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Version      int        `json:"version" example:"0"`
	FileCount    int        `json:"file_count" example:"0"`
	SubmittedAt  *time.Time `json:"submitted_at" example:"2026-08-01T09:00:00+07:00"`
	ReviewedAt   *time.Time `json:"reviewed_at" example:"2026-08-02T09:00:00+07:00"`
	ReviewNote   *string    `json:"review_note" example:"Lengkapi asesmen diagnostik"`
}

type MyObligationsResponse struct {
	Semester SemesterRef          `json:"semester"`
	Today    date.Date            `json:"today" swaggertype:"string" example:"2026-08-10"`
	Summary  Counts               `json:"summary"`
	Items    []ObligationResponse `json:"items"`
}

// UploadRequest mengidentifikasi kewajiban yang diunggah (form multipart bersama field file).
// grade_level untuk jenis scope subject, class_id untuk scope class.
type UploadRequest struct {
	DocTypeID  uuid.UUID
	SubjectID  uuid.UUID
	GradeLevel int16
	ClassID    *uuid.UUID
	Filename   string
	Data       []byte
}

type NoteRequest struct {
	Note string `json:"note" validate:"max=2000" example:"Sudah diperbaiki sesuai catatan"`
}

type FileResponse struct {
	MediaID      uuid.UUID  `json:"media_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	OriginalName string     `json:"original_name" example:"prota-mtk-x.pdf"`
	MimeType     string     `json:"mime_type" example:"application/pdf"`
	SizeBytes    int64      `json:"size_bytes" example:"204800"`
	UploadedAt   time.Time  `json:"uploaded_at" example:"2026-08-01T09:00:00+07:00"`
	URL          string     `json:"url,omitempty" example:"http://localhost:9000/exam-media/...&X-Amz-Signature=..."`
	URLExpiresAt *time.Time `json:"url_expires_at,omitempty" example:"2026-08-01T09:05:00+07:00"`
}

type HistoryResponse struct {
	Action     string    `json:"action" example:"submit" enums:"upload,remove,submit,approve,revision,reopen"`
	FromStatus string    `json:"from_status" example:"pending"`
	ToStatus   string    `json:"to_status" example:"submitted"`
	Version    int       `json:"version" example:"1"`
	Actor      Ref       `json:"actor"`
	Note       *string   `json:"note" example:"Mohon diperiksa"`
	CreatedAt  time.Time `json:"created_at" example:"2026-08-01T09:00:00+07:00"`
}

// SubmissionResponse adalah ringkasan pengumpulan (antrean verifikasi).
type SubmissionResponse struct {
	ID          uuid.UUID  `json:"id" example:"1c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SemesterID  uuid.UUID  `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	DocType     DocTypeRef `json:"doc_type"`
	Teacher     TeacherRef `json:"teacher"`
	Subject     SubjectRef `json:"subject"`
	GradeLevel  int16      `json:"grade_level" example:"10"`
	Class       *Ref       `json:"class,omitempty"`
	Status      string     `json:"status" example:"submitted" enums:"pending,submitted,revision,approved"`
	Version     int        `json:"version" example:"1"`
	FileCount   int        `json:"file_count" example:"1"`
	SubmittedAt *time.Time `json:"submitted_at" example:"2026-08-01T09:00:00+07:00"`
	Reviewer    *Ref       `json:"reviewer,omitempty"`
	ReviewedAt  *time.Time `json:"reviewed_at" example:"2026-08-02T09:00:00+07:00"`
	ReviewNote  *string    `json:"review_note" example:"Lengkapi asesmen diagnostik"`
	UpdatedAt   time.Time  `json:"updated_at" example:"2026-08-02T09:00:00+07:00"`
}

// SubmissionDetail: ringkasan beserta berkas (URL unduhan bertanda tangan) dan riwayat.
type SubmissionDetail struct {
	SubmissionResponse
	Files   []FileResponse    `json:"files"`
	History []HistoryResponse `json:"history"`
}

type QueueResponse struct {
	Semester SemesterRef          `json:"semester"`
	Items    []SubmissionResponse `json:"items"`
}

type FileURLResponse struct {
	URL       string    `json:"url" example:"http://localhost:9000/exam-media/...&X-Amz-Signature=..."`
	ExpiresAt time.Time `json:"expires_at" example:"2026-08-01T09:05:00+07:00"`
}

// ---- kelengkapan ----

type TeacherCompleteness struct {
	Teacher TeacherRef `json:"teacher"`
	Counts
}

type SubjectCompleteness struct {
	Subject SubjectRef `json:"subject"`
	Counts
}

type DocTypeCompleteness struct {
	DocType DocTypeRef `json:"doc_type"`
	DueDate *date.Date `json:"due_date" swaggertype:"string" example:"2026-08-15"`
	Counts
}

type CompletenessResponse struct {
	Semester  SemesterRef           `json:"semester"`
	Today     date.Date             `json:"today" swaggertype:"string" example:"2026-08-10"`
	School    Counts                `json:"school"`
	ByTeacher []TeacherCompleteness `json:"by_teacher"`
	BySubject []SubjectCompleteness `json:"by_subject"`
	ByDocType []DocTypeCompleteness `json:"by_doc_type"`
}

// File adalah berkas unduhan (ekspor Excel).
type File struct {
	Filename    string
	ContentType string
	Data        []byte
}
