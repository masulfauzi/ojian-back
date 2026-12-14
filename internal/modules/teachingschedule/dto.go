package teachingschedule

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
	ID   uuid.UUID `json:"id" example:"00000000-0000-0000-0000-000000000001"`
	Name string    `json:"name" example:"XI RPL 1"`
}

type SlotResponse struct {
	ID          uuid.UUID  `json:"id" example:"5d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Teacher     Ref        `json:"teacher"`
	Class       Ref        `json:"class"`
	Subject     Ref        `json:"subject"`
	DayOfWeek   int16      `json:"day_of_week" example:"1"`
	DayName     string     `json:"day_name" example:"Senin"`
	PeriodFrom  int16      `json:"period_from" example:"1"`
	PeriodTo    int16      `json:"period_to" example:"2"`
	Source      string     `json:"source" example:"generated"`
	IsLocked    bool       `json:"is_locked" example:"false"`
	Occurrences *int       `json:"occurrences" example:"8"`
	FirstDate   *date.Date `json:"first_date" swaggertype:"string" example:"2026-07-20"`
	LastDate    *date.Date `json:"last_date" swaggertype:"string" example:"2026-10-12"`
	UpdatedAt   time.Time  `json:"updated_at" example:"2026-10-19T09:00:00+07:00"`
}

type ListResponse struct {
	Semester SemesterRef    `json:"semester"`
	Items    []SlotResponse `json:"items"`
}

type DayGroup struct {
	DayOfWeek int16          `json:"day_of_week" example:"1"`
	DayName   string         `json:"day_name" example:"Senin"`
	Slots     []SlotResponse `json:"slots"`
}

type ClassScheduleResponse struct {
	Semester SemesterRef `json:"semester"`
	Class    Ref         `json:"class"`
	Days     []DayGroup  `json:"days"`
}

type ListQuery struct {
	SchoolID   *uuid.UUID
	SemesterID string
	Header     string
	TeacherID  *uuid.UUID
	ClassID    *uuid.UUID
	DayOfWeek  int16
}

// GenerateRequest: teacher_ids kosong = semua guru (admin); min_occurrences kosong = pengaturan sekolah.
type GenerateRequest struct {
	SchoolID       *uuid.UUID  `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TeacherIDs     []uuid.UUID `json:"teacher_ids" validate:"max=500" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	MinOccurrences int         `json:"min_occurrences" validate:"omitempty,min=1,max=20" example:"2"`
}

type CandidateView struct {
	TeacherID   uuid.UUID `json:"teacher_id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	TeacherName string    `json:"teacher_name" example:"Bu Sari"`
	ClassID     uuid.UUID `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName   string    `json:"class_name" example:"XI RPL 1"`
	SubjectID   uuid.UUID `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectName string    `json:"subject_name" example:"Basis Data"`
	DayOfWeek   int16     `json:"day_of_week" example:"1"`
	DayName     string    `json:"day_name" example:"Senin"`
	PeriodFrom  int16     `json:"period_from" example:"1"`
	PeriodTo    int16     `json:"period_to" example:"2"`
	Occurrences int       `json:"occurrences" example:"8"`
	FirstDate   date.Date `json:"first_date" swaggertype:"string" example:"2026-07-20"`
	LastDate    date.Date `json:"last_date" swaggertype:"string" example:"2026-10-12"`
	// Reason (hanya rejected): below_threshold | conflict | conflict_with_manual.
	Reason string `json:"reason,omitempty" example:"conflict"`
	// ConflictWith: slot pemenang (conflict) atau slot manual/terkunci (conflict_with_manual).
	ConflictWith *ConflictRef `json:"conflict_with,omitempty"`
}

type ConflictRef struct {
	ScheduleID *uuid.UUID `json:"schedule_id,omitempty" example:"5d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassName  string     `json:"class_name,omitempty" example:"XI RPL 1"`
	PeriodFrom int16      `json:"period_from" example:"1"`
	PeriodTo   int16      `json:"period_to" example:"2"`
}

type PreviewResponse struct {
	Semester       SemesterRef     `json:"semester"`
	MinOccurrences int             `json:"min_occurrences" example:"2"`
	Accepted       []CandidateView `json:"accepted"`
	Rejected       []CandidateView `json:"rejected"`
}

type GenerateResponse struct {
	Semester               SemesterRef `json:"semester"`
	MinOccurrences         int         `json:"min_occurrences" example:"2"`
	Teachers               int         `json:"teachers" example:"1"`
	Created                int         `json:"created" example:"6"`
	Removed                int         `json:"removed" example:"5"`
	RejectedBelowThreshold int         `json:"rejected_below_threshold" example:"2"`
	RejectedConflict       int         `json:"rejected_conflict" example:"1"`
}

// SlotRequest dipakai untuk membuat dan mengubah slot manual. teacher_id hanya untuk admin.
type SlotRequest struct {
	TeacherID  *uuid.UUID `json:"teacher_id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassID    uuid.UUID  `json:"class_id" validate:"required" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID  uuid.UUID  `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	DayOfWeek  int16      `json:"day_of_week" validate:"required,min=1,max=7" example:"1"`
	PeriodFrom int16      `json:"period_from" validate:"required,min=1,max=20" example:"1"`
	PeriodTo   int16      `json:"period_to" validate:"required,min=1,max=20" example:"2"`
	IsLocked   bool       `json:"is_locked" example:"false"`
}

// UpdateSlotRequest: field kosong tidak diubah. Mengubah kelas, mapel, hari, atau jam menjadikan
// slot "manual"; hanya mengubah is_locked mempertahankan sumbernya.
type UpdateSlotRequest struct {
	ClassID    *uuid.UUID `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID  *uuid.UUID `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	DayOfWeek  *int16     `json:"day_of_week" validate:"omitempty,min=1,max=7" example:"1"`
	PeriodFrom *int16     `json:"period_from" validate:"omitempty,min=1,max=20" example:"1"`
	PeriodTo   *int16     `json:"period_to" validate:"omitempty,min=1,max=20" example:"2"`
	IsLocked   *bool      `json:"is_locked" example:"true"`
}
