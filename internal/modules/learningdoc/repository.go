package learningdoc

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

var (
	ErrNotFound = errors.New("data tidak ditemukan")
	// ErrDuplicate: pelanggaran unique (23505).
	ErrDuplicate = errors.New("data sudah ada")
	// ErrInUse: data masih dirujuk (FK, 23503).
	ErrInUse = errors.New("data masih dipakai")
)

// SubmissionFilter menyaring pengumpulan satu semester.
type SubmissionFilter struct {
	SchoolID   uuid.UUID
	SemesterID uuid.UUID
	Statuses   []string
	TeacherID  *uuid.UUID
	SubjectID  *uuid.UUID
	DocTypeID  *uuid.UUID
}

// Repository adalah satu-satunya pemakai GORM untuk tabel learning_doc_*. Tabel modul lain (users,
// subjects, classes, semesters, schools, media_files) hanya dibaca.
type Repository interface {
	semesterctx.Reader
	SchoolTimezone(ctx context.Context, schoolID uuid.UUID) (string, error)

	ListTypes(ctx context.Context, schoolID uuid.UUID) ([]DocType, error)
	FindType(ctx context.Context, schoolID, id uuid.UUID) (*DocType, error)
	CreateType(ctx context.Context, t *DocType) error
	UpdateType(ctx context.Context, t *DocType) error
	DeleteType(ctx context.Context, schoolID, id uuid.UUID) error
	// TypeUsed: sudah ada pengumpulan untuk jenis ini.
	TypeUsed(ctx context.Context, id uuid.UUID) (bool, error)
	// InsertTypesIgnore menyisipkan jenis yang kodenya belum ada; mengembalikan kode yang tersimpan.
	InsertTypesIgnore(ctx context.Context, types []DocType) ([]string, error)

	Requirements(ctx context.Context, semesterID uuid.UUID) ([]Requirement, error)
	UpsertRequirements(ctx context.Context, rows []Requirement) error

	// EnsureSubmission membuat baris pengumpulan pending bila belum ada lalu menguncinya (FOR UPDATE).
	EnsureSubmission(ctx context.Context, s *Submission) (*Submission, error)
	LockSubmission(ctx context.Context, schoolID, id uuid.UUID) (*Submission, error)
	UpdateSubmission(ctx context.Context, s *Submission) error
	FindSubmission(ctx context.Context, schoolID, id uuid.UUID) (*SubmissionRow, error)
	ListSubmissions(ctx context.Context, f SubmissionFilter) ([]SubmissionRow, error)

	Files(ctx context.Context, submissionIDs []uuid.UUID) ([]FileRow, error)
	CountFiles(ctx context.Context, submissionID uuid.UUID) (int, error)
	AddFile(ctx context.Context, l *FileLink) error
	RemoveFile(ctx context.Context, submissionID, mediaID uuid.UUID) error

	AddHistory(ctx context.Context, h *History) error
	History(ctx context.Context, submissionID uuid.UUID) ([]HistoryRow, error)
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	case errors.Is(err, gorm.ErrForeignKeyViolated), database.IsFKViolation(err):
		return ErrInUse
	}
	return err
}

func affected(res *gorm.DB) error {
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- semester & sekolah ----

const semesterSelect = `SELECT sm.id, sm.academic_year_id, ay.name AS academic_year, sm.term, sm.start_date,
	sm.end_date, sm.is_active
	FROM semesters sm JOIN academic_years ay ON ay.id = sm.academic_year_id
	WHERE sm.school_id = ?`

func (r *gormRepository) semester(ctx context.Context, q string, args ...any) (*semesterctx.Semester, error) {
	var rows []semesterctx.Semester
	if err := r.conn(ctx).Raw(q, args...).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *gormRepository) SemesterByID(ctx context.Context, schoolID, id uuid.UUID) (*semesterctx.Semester, error) {
	return r.semester(ctx, semesterSelect+" AND sm.id = ?", schoolID, id)
}

func (r *gormRepository) ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*semesterctx.Semester, error) {
	return r.semester(ctx, semesterSelect+" AND sm.is_active", schoolID)
}

func (r *gormRepository) SchoolTimezone(ctx context.Context, schoolID uuid.UUID) (string, error) {
	var rows []struct{ Timezone string }
	if err := r.conn(ctx).Raw(`SELECT timezone FROM schools WHERE id = ?`, schoolID).Scan(&rows).Error; err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", ErrNotFound
	}
	return rows[0].Timezone, nil
}

// ---- jenis perangkat ----

func (r *gormRepository) ListTypes(ctx context.Context, schoolID uuid.UUID) ([]DocType, error) {
	out := []DocType{}
	err := r.conn(ctx).Where("school_id = ?", schoolID).Order("sort_order, name").Find(&out).Error
	return out, err
}

func (r *gormRepository) FindType(ctx context.Context, schoolID, id uuid.UUID) (*DocType, error) {
	var t DocType
	err := r.conn(ctx).First(&t, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &t, err
}

func (r *gormRepository) CreateType(ctx context.Context, t *DocType) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(t).Error)
}

func (r *gormRepository) UpdateType(ctx context.Context, t *DocType) error {
	return affected(r.conn(ctx).Model(&DocType{}).Where("id = ? AND school_id = ?", t.ID, t.SchoolID).Updates(map[string]any{
		"code": t.Code, "name": t.Name, "description": t.Description, "scope": t.Scope, "is_required": t.IsRequired,
		"sort_order": t.SortOrder, "is_active": t.IsActive}))
}

func (r *gormRepository) DeleteType(ctx context.Context, schoolID, id uuid.UUID) error {
	return affected(r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&DocType{}))
}

func (r *gormRepository) TypeUsed(ctx context.Context, id uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&Submission{}).Where("doc_type_id = ?", id).Limit(1).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) InsertTypesIgnore(ctx context.Context, types []DocType) ([]string, error) {
	saved := []string{}
	for i := range types {
		t := types[i]
		res := r.conn(ctx).Exec(`INSERT INTO learning_doc_types (id, school_id, code, name, description, scope, is_required,
			sort_order, is_active) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (school_id, lower(code)) DO NOTHING`,
			t.ID, t.SchoolID, t.Code, t.Name, t.Description, t.Scope, t.IsRequired, t.SortOrder, t.IsActive)
		if res.Error != nil {
			return nil, translate(res.Error)
		}
		if res.RowsAffected > 0 {
			saved = append(saved, t.Code)
		}
	}
	return saved, nil
}

// ---- pengaturan semester ----

func (r *gormRepository) Requirements(ctx context.Context, semesterID uuid.UUID) ([]Requirement, error) {
	out := []Requirement{}
	err := r.conn(ctx).Where("semester_id = ?", semesterID).Find(&out).Error
	return out, err
}

func (r *gormRepository) UpsertRequirements(ctx context.Context, rows []Requirement) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if rows[i].ID == uuid.Nil {
			rows[i].ID = uuid.New()
		}
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "semester_id"}, {Name: "doc_type_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"due_date", "is_active", "updated_at"}),
	}).Create(&rows).Error)
}

// ---- pengumpulan ----

func (r *gormRepository) EnsureSubmission(ctx context.Context, s *Submission) (*Submission, error) {
	db := r.conn(ctx)
	target := "(semester_id, doc_type_id, teacher_id, subject_id, grade_level) WHERE grade_level IS NOT NULL"
	where := "grade_level = ?"
	arg := any(s.GradeLevel)
	if s.ClassID != nil {
		target = "(semester_id, doc_type_id, teacher_id, subject_id, class_id) WHERE class_id IS NOT NULL"
		where, arg = "class_id = ?", s.ClassID
	}
	err := db.Exec(`INSERT INTO learning_doc_submissions (id, school_id, semester_id, doc_type_id, teacher_id, subject_id,
		grade_level, class_id, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending') ON CONFLICT `+target+` DO NOTHING`,
		uuid.New(), s.SchoolID, s.SemesterID, s.DocTypeID, s.TeacherID, s.SubjectID, s.GradeLevel, s.ClassID).Error
	if err != nil {
		return nil, translate(err)
	}
	var out Submission
	err = db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("semester_id = ? AND doc_type_id = ? AND teacher_id = ? AND subject_id = ? AND "+where,
			s.SemesterID, s.DocTypeID, s.TeacherID, s.SubjectID, arg).First(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &out, err
}

func (r *gormRepository) LockSubmission(ctx context.Context, schoolID, id uuid.UUID) (*Submission, error) {
	var out Submission
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&out, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &out, err
}

func (r *gormRepository) UpdateSubmission(ctx context.Context, s *Submission) error {
	return affected(r.conn(ctx).Model(&Submission{}).Where("id = ? AND school_id = ?", s.ID, s.SchoolID).Updates(map[string]any{
		"status": s.Status, "version": s.Version, "submitted_at": s.SubmittedAt, "reviewer_id": s.ReviewerID,
		"reviewed_at": s.ReviewedAt, "review_note": s.ReviewNote}))
}

func (r *gormRepository) submissionBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("learning_doc_submissions s").
		Joins("JOIN learning_doc_types t ON t.id = s.doc_type_id").
		Joins("JOIN users u ON u.id = s.teacher_id").
		Joins("JOIN subjects sb ON sb.id = s.subject_id").
		Joins("LEFT JOIN classes c ON c.id = s.class_id").
		Joins("LEFT JOIN users rv ON rv.id = s.reviewer_id").
		Select(`s.*, t.code AS doc_type_code, t.name AS doc_type_name, t.scope AS doc_type_scope,
			u.name AS teacher_name, u.username AS teacher_username, sb.code AS subject_code, sb.name AS subject_name,
			c.name AS class_name, c.grade_level AS class_grade, rv.name AS reviewer_name,
			(SELECT count(*) FROM learning_doc_files f WHERE f.submission_id = s.id) AS file_count`)
}

func (r *gormRepository) FindSubmission(ctx context.Context, schoolID, id uuid.UUID) (*SubmissionRow, error) {
	rows := []SubmissionRow{}
	if err := r.submissionBase(ctx).Where("s.id = ? AND s.school_id = ?", id, schoolID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) ListSubmissions(ctx context.Context, f SubmissionFilter) ([]SubmissionRow, error) {
	q := r.submissionBase(ctx).Where("s.school_id = ? AND s.semester_id = ?", f.SchoolID, f.SemesterID)
	if len(f.Statuses) > 0 {
		q = q.Where("s.status IN ?", f.Statuses)
	}
	if f.TeacherID != nil {
		q = q.Where("s.teacher_id = ?", *f.TeacherID)
	}
	if f.SubjectID != nil {
		q = q.Where("s.subject_id = ?", *f.SubjectID)
	}
	if f.DocTypeID != nil {
		q = q.Where("s.doc_type_id = ?", *f.DocTypeID)
	}
	rows := []SubmissionRow{}
	err := q.Order("s.submitted_at NULLS LAST, u.name, sb.name, t.sort_order, s.grade_level, c.name").Scan(&rows).Error
	return rows, err
}

// ---- berkas ----

func (r *gormRepository) Files(ctx context.Context, submissionIDs []uuid.UUID) ([]FileRow, error) {
	out := []FileRow{}
	if len(submissionIDs) == 0 {
		return out, nil
	}
	err := r.conn(ctx).Raw(`SELECT f.submission_id, f.media_id, m.original_name, m.mime_type, m.size_bytes, f.created_at
		FROM learning_doc_files f JOIN media_files m ON m.id = f.media_id
		WHERE f.submission_id IN ? ORDER BY f.created_at, m.original_name`, submissionIDs).Scan(&out).Error
	return out, err
}

func (r *gormRepository) CountFiles(ctx context.Context, submissionID uuid.UUID) (int, error) {
	var n int64
	err := r.conn(ctx).Model(&FileLink{}).Where("submission_id = ?", submissionID).Count(&n).Error
	return int(n), err
}

func (r *gormRepository) AddFile(ctx context.Context, l *FileLink) error {
	return translate(r.conn(ctx).Omit("created_at").Create(l).Error)
}

func (r *gormRepository) RemoveFile(ctx context.Context, submissionID, mediaID uuid.UUID) error {
	return affected(r.conn(ctx).Where("submission_id = ? AND media_id = ?", submissionID, mediaID).Delete(&FileLink{}))
}

// ---- riwayat ----

func (r *gormRepository) AddHistory(ctx context.Context, h *History) error {
	if h.ID == uuid.Nil {
		h.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at").Create(h).Error)
}

func (r *gormRepository) History(ctx context.Context, submissionID uuid.UUID) ([]HistoryRow, error) {
	out := []HistoryRow{}
	err := r.conn(ctx).Table("learning_doc_reviews h").Joins("JOIN users u ON u.id = h.actor_id").
		Select("h.*, u.name AS actor_name").Where("h.submission_id = ?", submissionID).
		Order("h.created_at, h.id").Scan(&out).Error
	return out, err
}
