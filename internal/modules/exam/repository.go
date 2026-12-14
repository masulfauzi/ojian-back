package exam

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound = errors.New("paket ujian tidak ditemukan")
	ErrInvalid  = errors.New("data paket tidak konsisten")
)

// GuardError membawa pesan trigger penjaga paket (EX001).
type GuardError struct{ Message string }

func (e *GuardError) Error() string { return e.Message }

type ListFilter struct {
	SchoolID  uuid.UUID
	SubjectID *uuid.UUID
	Status    string
	Search    string
	CreatedBy *uuid.UUID
	Offset    int
	Limit     int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel exams dan exam_questions.
type Repository interface {
	Create(ctx context.Context, e *Exam) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*ExamRow, error)
	List(ctx context.Context, f ListFilter) ([]ExamRow, int64, error)
	Update(ctx context.Context, e *Exam) error
	SoftDelete(ctx context.Context, schoolID, id uuid.UUID) error
	// SetStatus mengubah status; trigger mengunci versi dan mengisi total saat dipublikasikan.
	SetStatus(ctx context.Context, schoolID, id uuid.UUID, status string) error
	Questions(ctx context.Context, examID uuid.UUID) ([]ExamQuestionRow, error)
	// ReplaceQuestions mengganti seluruh soal paket (draft) dalam satu transaksi.
	ReplaceQuestions(ctx context.Context, examID uuid.UUID, items []ExamQuestion) error
	// SetQuestionVersion mengganti versi satu soal paket (koreksi kunci; dijaga trigger).
	SetQuestionVersion(ctx context.Context, schoolID, examQuestionID, versionID uuid.UUID) error
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

func (r *gormRepository) Create(ctx context.Context, e *Exam) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(e).Error)
}

func (r *gormRepository) base(ctx context.Context, schoolID uuid.UUID) *gorm.DB {
	return r.conn(ctx).Table("exams e").
		Joins("JOIN subjects sb ON sb.id = e.subject_id").
		Joins("JOIN users u ON u.id = e.created_by").
		Where("e.school_id = ? AND e.deleted_at IS NULL", schoolID)
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*ExamRow, error) {
	var row ExamRow
	res := r.base(ctx, schoolID).Where("e.id = ?", id).
		Select("e.*, sb.name AS subject_name, u.name AS creator_name").Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]ExamRow, int64, error) {
	q := r.base(ctx, f.SchoolID)
	if f.SubjectID != nil {
		q = q.Where("e.subject_id = ?", *f.SubjectID)
	}
	if f.Status != "" {
		q = q.Where("e.status = ?", f.Status)
	}
	if f.CreatedBy != nil {
		q = q.Where("e.created_by = ?", *f.CreatedBy)
	}
	if f.Search != "" {
		q = q.Where("e.title ILIKE ?", pagination.ContainsPattern(f.Search))
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ExamRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select("e.*, sb.name AS subject_name, u.name AS creator_name").
		Order("e.created_at DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Update(ctx context.Context, e *Exam) error {
	e.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(e).Where("school_id = ?", e.SchoolID).
		Select("subject_id", "title", "description", "grade_level", "sections", "updated_at").Updates(e)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) SoftDelete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Exam{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) SetStatus(ctx context.Context, schoolID, id uuid.UUID, status string) error {
	res := r.conn(ctx).Model(&Exam{}).Where("id = ? AND school_id = ?", id, schoolID).Update("status", status)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Questions(ctx context.Context, examID uuid.UUID) ([]ExamQuestionRow, error) {
	rows := []ExamQuestionRow{}
	err := r.conn(ctx).Table("exam_questions eq").
		Joins("JOIN questions q ON q.id = eq.question_id").
		Joins("JOIN question_versions v ON v.id = eq.question_version_id").
		Where("eq.exam_id = ?", examID).
		Select("eq.*, q.type_code, v.version_no, q.search_text").
		Order("eq.section_no").Order("eq.position").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ReplaceQuestions(ctx context.Context, examID uuid.UUID, items []ExamQuestion) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("exam_id = ?", examID).Delete(&ExamQuestion{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for i := range items {
			if items[i].ID == uuid.Nil {
				items[i].ID = uuid.New()
			}
		}
		return tx.Create(&items).Error
	}))
}

func (r *gormRepository) SetQuestionVersion(ctx context.Context, schoolID, examQuestionID, versionID uuid.UUID) error {
	res := r.conn(ctx).Model(&ExamQuestion{}).Where("id = ? AND school_id = ?", examQuestionID, schoolID).
		Update("question_version_id", versionID)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// translate memetakan error database ke sentinel error modul.
func translate(err error) error {
	if err == nil {
		return nil
	}
	if msg, ok := database.ExamGuardMessage(err); ok {
		return &GuardError{Message: msg}
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) || errors.Is(err, gorm.ErrCheckConstraintViolated) ||
		errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrInvalid
	}
	return err
}
