package teachingschedule

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

var (
	ErrNotFound = errors.New("jadwal tidak ditemukan")
	// ErrOverlap: slot beririsan dengan slot lain milik guru yang sama (EXCLUDE, 23P01).
	ErrOverlap = errors.New("slot beririsan")
	// ErrInvalid: kelas atau mapel tidak valid untuk semester/sekolah (FK, 23503).
	ErrInvalid = errors.New("kelas atau mapel tidak valid")
)

type ListFilter struct {
	SchoolID   uuid.UUID
	SemesterID uuid.UUID
	TeacherID  *uuid.UUID
	ClassID    *uuid.UUID
	DayOfWeek  int16
}

// Repository adalah satu-satunya pemakai GORM untuk teaching_schedules. teaching_journals,
// journal_settings, dan tabel modul lain hanya dibaca.
type Repository interface {
	semesterctx.Reader
	MinOccurrences(ctx context.Context, schoolID uuid.UUID) (int, error)
	Entries(ctx context.Context, schoolID, semesterID uuid.UUID, teacherIDs []uuid.UUID) ([]Entry, error)
	// GenerationTeachers: guru yang punya jurnal atau slot generated pada semester.
	GenerationTeachers(ctx context.Context, schoolID, semesterID uuid.UUID) ([]uuid.UUID, error)
	IsTeacher(ctx context.Context, schoolID, userID uuid.UUID) (bool, error)
	Names(ctx context.Context, teacherIDs, classIDs, subjectIDs []uuid.UUID) (*Names, error)

	// LockTeacherSemester mengambil advisory lock transaksi per (guru, semester).
	LockTeacherSemester(ctx context.Context, teacherID, semesterID uuid.UUID) error
	Retained(ctx context.Context, teacherID, semesterID uuid.UUID) ([]Slot, error)
	DeleteGenerated(ctx context.Context, teacherID, semesterID uuid.UUID) (int, error)
	InsertGenerated(ctx context.Context, rows []Schedule) error

	List(ctx context.Context, f ListFilter) ([]Row, error)
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error)
	Create(ctx context.Context, s *Schedule) error
	Update(ctx context.Context, s *Schedule) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

// conn memakai transaksi dari context bila ada (lihat database.Transactor).
func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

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
	return r.semester(ctx, semesterSelect+` AND sm.id = ?`, schoolID, id)
}

func (r *gormRepository) ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*semesterctx.Semester, error) {
	return r.semester(ctx, semesterSelect+` AND sm.is_active`, schoolID)
}

func (r *gormRepository) MinOccurrences(ctx context.Context, schoolID uuid.UUID) (int, error) {
	rows := []struct{ ScheduleMinOccurrences int }{}
	err := r.conn(ctx).Raw(`SELECT schedule_min_occurrences FROM journal_settings WHERE school_id = ?`, schoolID).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return 2, err // bawaan journal_settings
	}
	return rows[0].ScheduleMinOccurrences, nil
}

func (r *gormRepository) Entries(ctx context.Context, schoolID, semesterID uuid.UUID, teacherIDs []uuid.UUID) ([]Entry, error) {
	type raw struct {
		TeacherID, ClassID, SubjectID uuid.UUID
		JournalDate                   string
		DayOfWeek                     int16
		PeriodFrom, PeriodTo          int16
	}
	q := `SELECT j.teacher_id, j.class_id, j.subject_id, to_char(j.journal_date, 'YYYY-MM-DD') AS journal_date,
		       j.day_of_week, j.period_from, j.period_to
		FROM teaching_journals j
		WHERE j.school_id = ? AND j.semester_id = ?`
	args := []any{schoolID, semesterID}
	if teacherIDs != nil {
		q += ` AND j.teacher_id IN ?`
		args = append(args, teacherIDs)
	}
	var list []raw
	if err := r.conn(ctx).Raw(q+` ORDER BY j.teacher_id, j.class_id, j.subject_id, j.journal_date, j.period_from`, args...).
		Scan(&list).Error; err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(list))
	for _, x := range list {
		e := Entry{TeacherID: x.TeacherID, ClassID: x.ClassID, SubjectID: x.SubjectID, DayOfWeek: x.DayOfWeek,
			PeriodFrom: x.PeriodFrom, PeriodTo: x.PeriodTo}
		if err := e.Date.Scan(x.JournalDate); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (r *gormRepository) GenerationTeachers(ctx context.Context, schoolID, semesterID uuid.UUID) ([]uuid.UUID, error) {
	rows := []struct{ ID uuid.UUID }{}
	err := r.conn(ctx).Raw(`
		SELECT teacher_id AS id FROM teaching_journals WHERE school_id = ? AND semester_id = ?
		UNION
		SELECT teacher_id FROM teaching_schedules WHERE school_id = ? AND semester_id = ? AND source = 'generated'
		ORDER BY 1`, schoolID, semesterID, schoolID, semesterID).Scan(&rows).Error
	out := make([]uuid.UUID, len(rows))
	for i, x := range rows {
		out[i] = x.ID
	}
	return out, err
}

func (r *gormRepository) IsTeacher(ctx context.Context, schoolID, userID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Raw(`
		SELECT count(*) FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles ro ON ro.id = ur.role_id AND ro.code = 'teacher' AND ro.school_id IS NULL AND ro.is_active
		WHERE u.id = ? AND u.school_id = ? AND u.is_active AND u.deleted_at IS NULL`, userID, schoolID).Scan(&n).Error
	return n > 0, err
}

func (r *gormRepository) Names(ctx context.Context, teacherIDs, classIDs, subjectIDs []uuid.UUID) (*Names, error) {
	n := &Names{Teachers: map[uuid.UUID]string{}, Classes: map[uuid.UUID]string{}, Subjects: map[uuid.UUID]string{}}
	for _, part := range []struct {
		table string
		ids   []uuid.UUID
		dst   map[uuid.UUID]string
	}{{"users", teacherIDs, n.Teachers}, {"classes", classIDs, n.Classes}, {"subjects", subjectIDs, n.Subjects}} {
		if len(part.ids) == 0 {
			continue
		}
		rows := []struct {
			ID   uuid.UUID
			Name string
		}{}
		if err := r.conn(ctx).Table(part.table).Select("id, name").Where("id IN ?", part.ids).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, x := range rows {
			part.dst[x.ID] = x.Name
		}
	}
	return n, nil
}

func (r *gormRepository) LockTeacherSemester(ctx context.Context, teacherID, semesterID uuid.UUID) error {
	return r.conn(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?::text || ?::text, 0))`,
		teacherID, semesterID).Error
}

func (r *gormRepository) Retained(ctx context.Context, teacherID, semesterID uuid.UUID) ([]Slot, error) {
	rows := []Slot{}
	err := r.conn(ctx).Table("teaching_schedules").Select("id, teacher_id, day_of_week, period_from, period_to").
		Where("teacher_id = ? AND semester_id = ? AND (source = 'manual' OR is_locked)", teacherID, semesterID).
		Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) DeleteGenerated(ctx context.Context, teacherID, semesterID uuid.UUID) (int, error) {
	res := r.conn(ctx).Where("teacher_id = ? AND semester_id = ? AND source = 'generated' AND NOT is_locked",
		teacherID, semesterID).Delete(&Schedule{})
	return int(res.RowsAffected), res.Error
}

func (r *gormRepository) InsertGenerated(ctx context.Context, rows []Schedule) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if rows[i].ID == uuid.Nil {
			rows[i].ID = uuid.New()
		}
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(&rows).Error)
}

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case database.IsExclusionViolation(err):
		return ErrOverlap
	case errors.Is(err, gorm.ErrForeignKeyViolated), database.IsFKViolation(err):
		return ErrInvalid
	}
	return err
}

func (r *gormRepository) base(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("teaching_schedules ts").
		Joins("JOIN users u ON u.id = ts.teacher_id").
		Joins("JOIN classes c ON c.id = ts.class_id").
		Joins("JOIN subjects sb ON sb.id = ts.subject_id").
		Select("ts.*, u.name AS teacher_name, c.name AS class_name, sb.name AS subject_name")
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Row, error) {
	q := r.base(ctx).Where("ts.school_id = ? AND ts.semester_id = ?", f.SchoolID, f.SemesterID)
	if f.TeacherID != nil {
		q = q.Where("ts.teacher_id = ?", *f.TeacherID)
	}
	if f.ClassID != nil {
		q = q.Where("ts.class_id = ?", *f.ClassID)
	}
	if f.DayOfWeek != 0 {
		q = q.Where("ts.day_of_week = ?", f.DayOfWeek)
	}
	rows := []Row{}
	err := q.Order("ts.day_of_week, ts.period_from, u.name, c.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error) {
	rows := []Row{}
	if err := r.base(ctx).Where("ts.id = ? AND ts.school_id = ?", id, schoolID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) Create(ctx context.Context, s *Schedule) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(s).Error)
}

func (r *gormRepository) Update(ctx context.Context, s *Schedule) error {
	res := r.conn(ctx).Model(&Schedule{}).Where("id = ? AND school_id = ?", s.ID, s.SchoolID).Updates(map[string]any{
		"class_id": s.ClassID, "subject_id": s.SubjectID, "day_of_week": s.DayOfWeek, "period_from": s.PeriodFrom,
		"period_to": s.PeriodTo, "source": s.Source, "is_locked": s.IsLocked, "updated_by": s.UpdatedBy})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Schedule{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
