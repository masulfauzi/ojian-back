package leave

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	TypePermission = "permission"
	TypeSick       = "sick"

	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
)

// Request adalah pengajuan izin atau sakit siswa untuk rentang tanggal (inklusif).
type Request struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID     uuid.UUID `gorm:"type:uuid"`
	StudentID    uuid.UUID `gorm:"type:uuid"`
	LeaveType    string
	StartDate    date.Date `gorm:"type:date"`
	EndDate      date.Date `gorm:"type:date"`
	Reason       string
	Status       string
	SubmittedAt  time.Time
	DecidedBy    *uuid.UUID `gorm:"type:uuid"`
	DecidedAt    *time.Time
	DecisionNote *string
	CancelledBy  *uuid.UUID `gorm:"type:uuid"`
	CancelledAt  *time.Time
	CancelNote   *string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Request) TableName() string { return "leave_requests" }

// File adalah lampiran bukti izin.
type File struct {
	LeaveRequestID uuid.UUID `gorm:"type:uuid;primaryKey"`
	MediaID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID       uuid.UUID `gorm:"type:uuid"`
	CreatedAt      time.Time
}

func (File) TableName() string { return "leave_request_files" }

// Row adalah izin beserta nama siswa, kelas, dan nama pemutus/pembatal.
type Row struct {
	Request
	StudentName   string
	NIS           string `gorm:"column:nis"`
	ClassName     *string
	DeciderName   *string
	CancellerName *string
	FileCount     int
}

// FileRow adalah lampiran beserta metadata media (dibaca dari media_files).
type FileRow struct {
	LeaveRequestID uuid.UUID
	MediaID        uuid.UUID
	OriginalName   string
	MimeType       string
	SizeBytes      int64
}

type StudentRef struct {
	ID       uuid.UUID
	SchoolID uuid.UUID
}
