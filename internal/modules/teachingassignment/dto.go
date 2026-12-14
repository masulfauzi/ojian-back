package teachingassignment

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

type ClassRef struct {
	ID         uuid.UUID `json:"id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name       string    `json:"name" example:"X-1"`
	GradeLevel int16     `json:"grade_level" example:"10"`
}

// ---- struktur kurikulum ----

type AllocationResponse struct {
	ID             uuid.UUID  `json:"id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID uuid.UUID  `json:"academic_year_id" example:"8d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	GradeLevel     int16      `json:"grade_level" example:"10"`
	Subject        SubjectRef `json:"subject"`
	HoursPerWeek   int16      `json:"hours_per_week" example:"4"`
	UpdatedAt      time.Time  `json:"updated_at" example:"2026-07-01T09:00:00+07:00"`
}

type AllocationListResponse struct {
	AcademicYearID uuid.UUID            `json:"academic_year_id" example:"8d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Items          []AllocationResponse `json:"items"`
}

// AllocationRequest: academic_year_id kosong = tahun pelajaran semester kerja.
type AllocationRequest struct {
	SchoolID       *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID *uuid.UUID `json:"academic_year_id" example:"8d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	GradeLevel     int16      `json:"grade_level" validate:"required,min=1,max=13" example:"10"`
	SubjectID      uuid.UUID  `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	HoursPerWeek   int16      `json:"hours_per_week" validate:"required,min=1,max=40" example:"4"`
}

type UpdateAllocationRequest struct {
	HoursPerWeek int16 `json:"hours_per_week" validate:"required,min=1,max=40" example:"4"`
}

type AllocationItem struct {
	GradeLevel   int16     `json:"grade_level" validate:"required,min=1,max=13" example:"10"`
	SubjectID    uuid.UUID `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	HoursPerWeek int16     `json:"hours_per_week" validate:"required,min=1,max=40" example:"4"`
}

// BulkAllocationRequest menyimpan banyak alokasi sekaligus (upsert per tingkat-mapel). replace_grades
// berisi tingkat yang alokasinya diganti total: alokasi lain pada tingkat itu yang tidak ada di
// items dihapus.
type BulkAllocationRequest struct {
	SchoolID       *uuid.UUID       `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	AcademicYearID *uuid.UUID       `json:"academic_year_id" example:"8d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Items          []AllocationItem `json:"items" validate:"required,min=1,max=1000,dive"`
	ReplaceGrades  []int16          `json:"replace_grades" validate:"max=13,dive,min=1,max=13" example:"10"`
}

type BulkAllocationResponse struct {
	AcademicYearID uuid.UUID `json:"academic_year_id" example:"8d1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Saved          int       `json:"saved" example:"14"`
	Removed        int       `json:"removed" example:"1"`
}

// ---- pembagian tugas mengajar ----

type AssignmentResponse struct {
	ID           uuid.UUID  `json:"id" example:"9e1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SemesterID   uuid.UUID  `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Teacher      TeacherRef `json:"teacher"`
	Class        ClassRef   `json:"class"`
	Subject      SubjectRef `json:"subject"`
	HoursPerWeek int16      `json:"hours_per_week" example:"4"`
	Role         string     `json:"role" example:"main"`
	Notes        *string    `json:"notes" example:"Team teaching dengan Pak Budi"`
	UpdatedAt    time.Time  `json:"updated_at" example:"2026-07-01T09:00:00+07:00"`
}

type AssignmentListResponse struct {
	Semester SemesterRef          `json:"semester"`
	Items    []AssignmentResponse `json:"items"`
}

// AssignmentRequest membuat satu tugas mengajar pada semester kerja. role kosong = main bila
// mapel-kelas belum punya guru utama, selain itu team.
type AssignmentRequest struct {
	TeacherID    uuid.UUID `json:"teacher_id" validate:"required" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	ClassID      uuid.UUID `json:"class_id" validate:"required" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID    uuid.UUID `json:"subject_id" validate:"required" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	HoursPerWeek int16     `json:"hours_per_week" validate:"required,min=1,max=40" example:"4"`
	Role         string    `json:"role" validate:"omitempty,oneof=main team" example:"main"`
	Notes        string    `json:"notes" validate:"max=500" example:""`
}

// UpdateAssignmentRequest: field kosong tidak diubah. Kelas dan mapel tidak bisa diubah (hapus lalu buat).
type UpdateAssignmentRequest struct {
	TeacherID    *uuid.UUID `json:"teacher_id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	HoursPerWeek *int16     `json:"hours_per_week" validate:"omitempty,min=1,max=40" example:"2"`
	Role         *string    `json:"role" validate:"omitempty,oneof=main team" example:"team"`
	Notes        *string    `json:"notes" validate:"omitempty,max=500" example:""`
}

// BulkAssignmentRequest: semua atau tidak sama sekali; error per butir di field items[i].
type BulkAssignmentRequest struct {
	Items []AssignmentRequest `json:"items" validate:"required,min=1,max=500,dive"`
}

type BulkAssignmentResponse struct {
	Semester SemesterRef          `json:"semester"`
	Created  int                  `json:"created" example:"12"`
	Items    []AssignmentResponse `json:"items"`
}

// ---- salin semester ----

// CopyRequest menyalin tugas mengajar (dan tugas tambahan) dari semester asal ke semester kerja.
type CopyRequest struct {
	SchoolID         *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SourceSemesterID uuid.UUID  `json:"source_semester_id" validate:"required" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	// IncludeDuties bawaan true.
	IncludeDuties *bool `json:"include_duties" example:"true"`
}

type CopyItem struct {
	Teacher      Ref     `json:"teacher"`
	SourceClass  string  `json:"source_class" example:"X-1"`
	TargetClass  *Ref    `json:"target_class,omitempty"`
	Subject      Ref     `json:"subject"`
	HoursPerWeek int16   `json:"hours_per_week" example:"4"`
	Role         string  `json:"role" example:"main"`
	Status       string  `json:"status" example:"copied"`               // copied | skipped
	Reason       string  `json:"reason,omitempty" example:"exists"`     // class_unmapped | exists | main_exists | teacher_inactive | subject_inactive | allocation_exceeded | invalid
	Message      string  `json:"message,omitempty" example:"Sudah ada"` // keterangan untuk pengguna
	DutyName     string  `json:"duty_name,omitempty" example:"Wali Kelas"`
	Equivalent   float64 `json:"equivalent_hours,omitempty" example:"2"`
}

type CopySection struct {
	Copied  int        `json:"copied" example:"20"`
	Skipped int        `json:"skipped" example:"2"`
	Items   []CopyItem `json:"items"`
}

type CopyReport struct {
	Source          SemesterRef `json:"source"`
	Target          SemesterRef `json:"target"`
	CrossYear       bool        `json:"cross_year" example:"true"`
	Applied         bool        `json:"applied" example:"true"`
	UnmappedClasses []string    `json:"unmapped_classes"`
	Assignments     CopySection `json:"assignments"`
	Duties          CopySection `json:"duties"`
}

// ---- impor ----

type ImportRowResult struct {
	Row     int    `json:"row" example:"2"`
	Teacher string `json:"teacher" example:"198501012010012001"`
	Class   string `json:"class" example:"X-1"`
	Subject string `json:"subject" example:"MTK"`
	Status  string `json:"status" example:"created"` // created | failed
	Message string `json:"message,omitempty" example:"jp: wajib angka 1 sampai 40"`
}

type ImportReport struct {
	Semester SemesterRef       `json:"semester"`
	Applied  bool              `json:"applied" example:"true"`
	Total    int               `json:"total" example:"30"`
	Created  int               `json:"created" example:"28"`
	Failed   int               `json:"failed" example:"2"`
	Rows     []ImportRowResult `json:"rows"`
}

// ---- laporan validasi ----

type ValidationItem struct {
	Class      ClassRef   `json:"class"`
	Subject    SubjectRef `json:"subject"`
	Allocated  *int16     `json:"allocated" example:"4"`
	Assigned   int        `json:"assigned" example:"2"`
	Teachers   int        `json:"teachers" example:"1"`
	Status     string     `json:"status" example:"under"` // complete | unassigned | under | over | no_allocation
	Difference int        `json:"difference" example:"-2"`
}

type ValidationSummary struct {
	Pairs        int `json:"pairs" example:"120"`
	Complete     int `json:"complete" example:"110"`
	Unassigned   int `json:"unassigned" example:"5"`
	Under        int `json:"under" example:"3"`
	Over         int `json:"over" example:"1"`
	NoAllocation int `json:"no_allocation" example:"1"`
}

type ValidationResponse struct {
	Semester SemesterRef       `json:"semester"`
	Summary  ValidationSummary `json:"summary"`
	Items    []ValidationItem  `json:"items"`
}

// ---- tugas tambahan ----

type DutyTypeResponse struct {
	ID                     uuid.UUID `json:"id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name                   string    `json:"name" example:"Wali Kelas"`
	DefaultEquivalentHours float64   `json:"default_equivalent_hours" example:"2"`
	IsActive               bool      `json:"is_active" example:"true"`
}

type DutyTypeRequest struct {
	SchoolID               *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name                   string     `json:"name" validate:"required,min=2,max=100" example:"Wali Kelas"`
	DefaultEquivalentHours float64    `json:"default_equivalent_hours" validate:"min=0,max=40" example:"2"`
	IsActive               *bool      `json:"is_active" example:"true"`
}

type DutyResponse struct {
	ID              uuid.UUID  `json:"id" example:"2f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SemesterID      uuid.UUID  `json:"semester_id" example:"4a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Teacher         TeacherRef `json:"teacher"`
	DutyTypeID      *uuid.UUID `json:"duty_type_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name            string     `json:"name" example:"Wali Kelas X-1"`
	EquivalentHours float64    `json:"equivalent_hours" example:"2"`
	Notes           *string    `json:"notes" example:""`
	UpdatedAt       time.Time  `json:"updated_at" example:"2026-07-01T09:00:00+07:00"`
}

type DutyListResponse struct {
	Semester SemesterRef    `json:"semester"`
	Items    []DutyResponse `json:"items"`
}

// DutyRequest: name dan equivalent_hours boleh kosong bila duty_type_id diisi (diambil dari preset).
type DutyRequest struct {
	TeacherID       uuid.UUID  `json:"teacher_id" validate:"required" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	DutyTypeID      *uuid.UUID `json:"duty_type_id" example:"1f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name            string     `json:"name" validate:"omitempty,min=2,max=100" example:"Wali Kelas X-1"`
	EquivalentHours *float64   `json:"equivalent_hours" validate:"omitempty,min=0,max=40" example:"2"`
	Notes           string     `json:"notes" validate:"max=500" example:""`
}

type UpdateDutyRequest struct {
	Name            *string  `json:"name" validate:"omitempty,min=2,max=100" example:"Wali Kelas X-2"`
	EquivalentHours *float64 `json:"equivalent_hours" validate:"omitempty,min=0,max=40" example:"2"`
	Notes           *string  `json:"notes" validate:"omitempty,max=500" example:""`
}

// ---- pengaturan ----

type SettingsResponse struct {
	MinWeeklyHours int16   `json:"min_weekly_hours" example:"24"`
	MaxWeeklyHours int16   `json:"max_weekly_hours" example:"40"`
	PrincipalName  *string `json:"principal_name" example:"Drs. Ahmad, M.Pd."`
	PrincipalNIP   *string `json:"principal_nip" example:"196801011990031001"`
	SKCity         *string `json:"sk_city" example:"Semarang"`
}

type SettingsRequest struct {
	SchoolID       *uuid.UUID `json:"school_id" example:"5b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	MinWeeklyHours int16      `json:"min_weekly_hours" validate:"min=0,max=80" example:"24"`
	MaxWeeklyHours int16      `json:"max_weekly_hours" validate:"required,min=1,max=80" example:"40"`
	PrincipalName  string     `json:"principal_name" validate:"max=150" example:"Drs. Ahmad, M.Pd."`
	PrincipalNIP   string     `json:"principal_nip" validate:"max=30" example:"196801011990031001"`
	SKCity         string     `json:"sk_city" validate:"max=100" example:"Semarang"`
}

// ---- rekap beban ----

type Thresholds struct {
	MinWeeklyHours int16 `json:"min_weekly_hours" example:"24"`
	MaxWeeklyHours int16 `json:"max_weekly_hours" example:"40"`
}

type WorkloadItem struct {
	Teacher       TeacherRef `json:"teacher"`
	TeachingHours int        `json:"teaching_hours" example:"22"`
	DutyHours     float64    `json:"duty_hours" example:"2"`
	TotalHours    float64    `json:"total_hours" example:"24"`
	Assignments   int        `json:"assignments" example:"6"`
	Classes       int        `json:"classes" example:"5"`
	Status        string     `json:"status" example:"ok"` // below | ok | above
}

type WorkloadSummary struct {
	Teachers int `json:"teachers" example:"40"`
	Below    int `json:"below" example:"5"`
	OK       int `json:"ok" example:"33"`
	Above    int `json:"above" example:"2"`
}

type WorkloadResponse struct {
	Semester   SemesterRef     `json:"semester"`
	Thresholds Thresholds      `json:"thresholds"`
	Summary    WorkloadSummary `json:"summary"`
	Items      []WorkloadItem  `json:"items"`
}

type MatrixTeacher struct {
	ID    uuid.UUID `json:"id" example:"2a1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Name  string    `json:"name" example:"Bu Sari"`
	Hours int16     `json:"hours" example:"4"`
	Role  string    `json:"role" example:"main"`
}

type MatrixCell struct {
	ClassID   uuid.UUID       `json:"class_id" example:"6b1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	SubjectID uuid.UUID       `json:"subject_id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Allocated *int16          `json:"allocated" example:"4"`
	Assigned  int             `json:"assigned" example:"4"`
	Status    string          `json:"status" example:"complete"`
	Teachers  []MatrixTeacher `json:"teachers"`
}

type MatrixResponse struct {
	Semester SemesterRef  `json:"semester"`
	Classes  []ClassRef   `json:"classes"`
	Subjects []SubjectRef `json:"subjects"`
	Cells    []MatrixCell `json:"cells"`
}

type MyWorkloadResponse struct {
	Semester      SemesterRef          `json:"semester"`
	Teacher       TeacherRef           `json:"teacher"`
	Thresholds    Thresholds           `json:"thresholds"`
	TeachingHours int                  `json:"teaching_hours" example:"22"`
	DutyHours     float64              `json:"duty_hours" example:"2"`
	TotalHours    float64              `json:"total_hours" example:"24"`
	Status        string               `json:"status" example:"ok"`
	Assignments   []AssignmentResponse `json:"assignments"`
	Duties        []DutyResponse       `json:"duties"`
}

// ---- dokumen ----

// SKParams adalah isian kop dan tanda tangan SK; yang kosong diambil dari pengaturan sekolah.
type SKParams struct {
	Number        string
	Date          string // YYYY-MM-DD; kosong = hari ini (zona waktu sekolah)
	PrincipalName string
	PrincipalNIP  string
	City          string
}

// File adalah berkas hasil ekspor.
type File struct {
	Filename    string
	ContentType string
	Data        []byte
}

// AssignmentRef adalah bentuk ringkas tugas mengajar untuk modul lain (jurnal, jadwal mengajar).
type AssignmentRef struct {
	ID              uuid.UUID
	TeacherID       uuid.UUID
	TeacherName     string
	TeacherUsername string
	ClassID         uuid.UUID
	ClassName       string
	GradeLevel      int16
	SubjectID       uuid.UUID
	SubjectCode     string
	SubjectName     string
	HoursPerWeek    int16
	Role            string
}

// ---- realisasi ----

type RealizationItem struct {
	AssignmentID uuid.UUID  `json:"assignment_id" example:"7c1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Teacher      TeacherRef `json:"teacher"`
	Class        ClassRef   `json:"class"`
	Subject      SubjectRef `json:"subject"`
	Role         string     `json:"role" example:"main"`
	HoursPerWeek int16      `json:"hours_per_week" example:"4"`
	// PlannedHours = hours_per_week × effective_weeks.
	PlannedHours float64 `json:"planned_hours" example:"40"`
	// RealizedHours: jumlah JP jurnal (jam akhir - jam awal + 1) sampai until.
	RealizedHours int     `json:"realized_hours" example:"36"`
	Meetings      int     `json:"meetings" example:"18"`
	Percent       float64 `json:"percent" example:"90"`
	// ScheduledHoursPerWeek: JP per minggu di jadwal mengajar untuk guru-kelas-mapel ini.
	ScheduledHoursPerWeek int    `json:"scheduled_hours_per_week" example:"4"`
	ScheduleStatus        string `json:"schedule_status" example:"match" enums:"match,unscheduled,under,over"`
}

type ScheduleMismatchItem struct {
	Teacher               TeacherRef `json:"teacher"`
	Class                 ClassRef   `json:"class"`
	Subject               SubjectRef `json:"subject"`
	AssignedHoursPerWeek  int        `json:"assigned_hours_per_week" example:"4"`
	ScheduledHoursPerWeek int        `json:"scheduled_hours_per_week" example:"2"`
	Status                string     `json:"status" example:"under" enums:"unscheduled,under,over,unassigned"`
}

type UnassignedJournalItem struct {
	Teacher       TeacherRef `json:"teacher"`
	Class         ClassRef   `json:"class"`
	Subject       SubjectRef `json:"subject"`
	RealizedHours int        `json:"realized_hours" example:"6"`
	Meetings      int        `json:"meetings" example:"3"`
}

type RealizationSummary struct {
	Assignments        int     `json:"assignments" example:"12"`
	PlannedHours       float64 `json:"planned_hours" example:"480"`
	RealizedHours      int     `json:"realized_hours" example:"430"`
	Percent            float64 `json:"percent" example:"89.6"`
	ScheduleMismatches int     `json:"schedule_mismatches" example:"2"`
	UnassignedJournals int     `json:"unassigned_journals" example:"1"`
}

// RealizationResponse: realisasi vs rencana JP. Minggu efektif = hari sekolah (hari kerja sekolah,
// bukan hari libur) dari awal semester sampai until dibagi jumlah hari kerja per minggu.
type RealizationResponse struct {
	Semester           SemesterRef             `json:"semester"`
	Until              date.Date               `json:"until" swaggertype:"string" example:"2026-10-31"`
	EffectiveDays      int                     `json:"effective_days" example:"80"`
	DaysPerWeek        int                     `json:"days_per_week" example:"5"`
	EffectiveWeeks     float64                 `json:"effective_weeks" example:"16"`
	Summary            RealizationSummary      `json:"summary"`
	Items              []RealizationItem       `json:"items"`
	ScheduleMismatches []ScheduleMismatchItem  `json:"schedule_mismatches"`
	UnassignedJournals []UnassignedJournalItem `json:"unassigned_journals"`
}
