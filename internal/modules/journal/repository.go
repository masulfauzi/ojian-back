package journal

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/enrolment"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

var (
	ErrNotFound = errors.New("jurnal tidak ditemukan")
	// ErrOverlap: jam ke beririsan dengan jurnal lain milik guru yang sama (23P01).
	ErrOverlap = errors.New("jam ke beririsan")
	// ErrClassScope: kelas bukan dari tahun pelajaran semester (FK gabungan, 23503).
	ErrClassScope = errors.New("kelas di luar tahun pelajaran")
	// ErrOutsideSemester: tanggal di luar rentang semester (trigger JR001).
	ErrOutsideSemester = errors.New("tanggal di luar semester")
)

type ListFilter struct {
	SchoolID   uuid.UUID
	SemesterID uuid.UUID
	TeacherID  *uuid.UUID
	ClassID    *uuid.UUID
	SubjectID  *uuid.UUID
	From, To   *date.Date
	Search     string
	Offset     int
	Limit      int
	// ByTeacher: urut guru lalu tanggal (ekspor admin); selain itu tanggal terbaru dulu.
	ByTeacher bool
}

// Repository adalah satu-satunya pemakai GORM untuk teaching_journals dan journal_settings.
// Tabel modul lain (schools, semesters, academic_years, classes, subjects, users, students,
// class_students, attendance_records) dan fungsi school_days() hanya dibaca.
type Repository interface {
	semesterctx.Reader
	School(ctx context.Context, schoolID uuid.UUID) (*SchoolInfo, error)
	Settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error)
	UpsertSettings(ctx context.Context, s *Settings) error
	IsSchoolDay(ctx context.Context, schoolID uuid.UUID, d date.Date) (bool, error)
	UserName(ctx context.Context, schoolID, userID uuid.UUID) (string, error)

	Create(ctx context.Context, j *Journal) error
	Update(ctx context.Context, j *Journal) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error)
	List(ctx context.Context, f ListFilter) ([]Row, int64, error)
	Attendance(ctx context.Context, ids []uuid.UUID, today date.Date) (map[uuid.UUID]AttendanceCount, error)
	Students(ctx context.Context, j *Journal) ([]StudentRow, error)
	SummaryByMonth(ctx context.Context, f ListFilter) ([]SummaryRow, error)
	SummaryByClassSubject(ctx context.Context, f ListFilter) ([]SummaryRow, error)
	SummaryByTeacher(ctx context.Context, f ListFilter) ([]SummaryRow, error)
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

func (r *gormRepository) School(ctx context.Context, schoolID uuid.UUID) (*SchoolInfo, error) {
	var s SchoolInfo
	res := r.conn(ctx).Raw(`SELECT name, timezone FROM schools WHERE id = ? AND deleted_at IS NULL`, schoolID).Scan(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (r *gormRepository) Settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error) {
	var rows []Settings
	if err := r.conn(ctx).Where("school_id = ?", schoolID).Limit(1).Find(&rows).Error; err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *gormRepository) UpsertSettings(ctx context.Context, s *Settings) error {
	return r.conn(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "school_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"max_period", "edit_window_days", "schedule_min_occurrences",
			"principal_name", "principal_nip", "report_city"}),
	}).Omit("created_at", "updated_at").Create(s).Error
}

func (r *gormRepository) IsSchoolDay(ctx context.Context, schoolID uuid.UUID, d date.Date) (bool, error) {
	var n int64
	err := r.conn(ctx).Raw(`SELECT count(*) FROM school_days(?, ?::date, ?::date)`, schoolID, d, d).Scan(&n).Error
	return n > 0, err
}

func (r *gormRepository) UserName(ctx context.Context, schoolID, userID uuid.UUID) (string, error) {
	var row struct{ Name string }
	res := r.conn(ctx).Raw(`SELECT name FROM users WHERE id = ? AND school_id = ?`, userID, schoolID).Scan(&row)
	if res.Error == nil && res.RowsAffected == 0 {
		return "", ErrNotFound
	}
	return row.Name, res.Error
}

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case database.IsExclusionViolation(err):
		return ErrOverlap
	case database.IsJournalDateGuard(err):
		return ErrOutsideSemester
	case errors.Is(err, gorm.ErrForeignKeyViolated), database.IsFKViolation(err):
		return ErrClassScope
	}
	return err
}

var writeColumns = []string{"school_id", "semester_id", "academic_year_id", "teacher_id", "class_id", "subject_id",
	"journal_date", "period_from", "period_to", "topic", "notes", "created_by", "updated_by"}

func (r *gormRepository) Create(ctx context.Context, j *Journal) error {
	if j.ID == uuid.Nil {
		j.ID = uuid.New()
	}
	// day_of_week adalah kolom turunan: tidak ikut INSERT.
	return translate(r.conn(ctx).Select(append([]string{"id"}, writeColumns...)).Create(j).Error)
}

func (r *gormRepository) Update(ctx context.Context, j *Journal) error {
	res := r.conn(ctx).Model(&Journal{}).Where("id = ? AND school_id = ?", j.ID, j.SchoolID).
		Updates(map[string]any{"semester_id": j.SemesterID, "academic_year_id": j.AcademicYearID, "class_id": j.ClassID,
			"subject_id": j.SubjectID, "journal_date": j.JournalDate, "period_from": j.PeriodFrom, "period_to": j.PeriodTo,
			"topic": j.Topic, "notes": j.Notes, "updated_by": j.UpdatedBy})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Journal{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) base(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("teaching_journals j").
		Joins("JOIN classes c ON c.id = j.class_id").
		Joins("JOIN subjects sb ON sb.id = j.subject_id").
		Joins("JOIN users u ON u.id = j.teacher_id")
}

const rowSelect = "j.*, c.name AS class_name, sb.name AS subject_name, u.name AS teacher_name"

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error) {
	var rows []Row
	if err := r.base(ctx).Where("j.id = ? AND j.school_id = ?", id, schoolID).Select(rowSelect).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) filtered(ctx context.Context, f ListFilter) *gorm.DB {
	q := r.base(ctx).Where("j.school_id = ? AND j.semester_id = ?", f.SchoolID, f.SemesterID)
	if f.TeacherID != nil {
		q = q.Where("j.teacher_id = ?", *f.TeacherID)
	}
	if f.ClassID != nil {
		q = q.Where("j.class_id = ?", *f.ClassID)
	}
	if f.SubjectID != nil {
		q = q.Where("j.subject_id = ?", *f.SubjectID)
	}
	if f.From != nil {
		q = q.Where("j.journal_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("j.journal_date <= ?", *f.To)
	}
	if f.Search != "" {
		q = q.Where("j.topic ILIKE ?", pagination.ContainsPattern(f.Search))
	}
	return q
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Row, int64, error) {
	q := r.filtered(ctx, f)
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []Row{}
	if total == 0 {
		return rows, 0, nil
	}
	order := "j.journal_date DESC, j.period_from"
	if f.ByTeacher {
		order = "u.name, j.teacher_id, j.journal_date, j.period_from"
	}
	err := q.Select(rowSelect).Order(order).Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Attendance(ctx context.Context, ids []uuid.UUID, today date.Date) (map[uuid.UUID]AttendanceCount, error) {
	out := map[uuid.UUID]AttendanceCount{}
	if len(ids) == 0 {
		return out, nil
	}
	// Presensi pagi kelas pada tanggal jurnal: hari lampau tanpa baris = alpa; hari ini tanpa baris, atau
	// siswa yang saat itu belum wajib presensi (baru terdaftar), = belum.
	rows := []AttendanceCount{}
	err := r.conn(ctx).Raw(`
		SELECT j.id AS journal_id, count(*) AS total,
		       count(*) FILTER (WHERE ar.status = 'present') AS present,
		       count(*) FILTER (WHERE ar.status = 'late')    AS late,
		       count(*) FILTER (WHERE ar.status = 'excused') AS excused,
		       count(*) FILTER (WHERE ar.status = 'sick')    AS sick,
		       count(*) FILTER (WHERE ar.status = 'absent' OR (ar.status IS NULL AND j.journal_date < CAST(@today AS date)
		                                 AND j.journal_date >= `+enrolment.RequiredSince+`)) AS absent,
		       count(*) FILTER (WHERE ar.status IS NULL AND (j.journal_date >= CAST(@today AS date)
		                                 OR j.journal_date < `+enrolment.RequiredSince+`)) AS not_yet
		FROM teaching_journals j
		JOIN class_students cs ON cs.class_id = j.class_id AND cs.semester_id = j.semester_id
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN schools sc ON sc.id = s.school_id
		LEFT JOIN attendance_records ar ON ar.student_id = s.id AND ar.attendance_date = j.journal_date
		WHERE j.id IN @ids
		GROUP BY j.id`, map[string]any{"ids": ids, "today": today}).Scan(&rows).Error
	for _, c := range rows {
		out[c.JournalID] = c
	}
	return out, err
}

func (r *gormRepository) Students(ctx context.Context, j *Journal) ([]StudentRow, error) {
	// Hanya status presensi; selfie, koordinat, IP, dan data perangkat tidak dibaca.
	rows := []StudentRow{}
	err := r.conn(ctx).Raw(`
		SELECT s.id AS student_id, s.nis, u.name, ar.status, ar.source, ar.checked_in_at, ar.late_minutes,
		       ?::date < `+enrolment.RequiredSince+` AS not_required
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN schools sc ON sc.id = s.school_id
		JOIN users u    ON u.id = s.user_id
		LEFT JOIN attendance_records ar ON ar.student_id = s.id AND ar.attendance_date = ?::date
		WHERE cs.class_id = ? AND cs.semester_id = ?
		ORDER BY u.name`, j.JournalDate, j.JournalDate, j.ClassID, j.SemesterID).Scan(&rows).Error
	return rows, err
}

const periods = "sum(j.period_to - j.period_from + 1)"

func (r *gormRepository) SummaryByMonth(ctx context.Context, f ListFilter) ([]SummaryRow, error) {
	rows := []SummaryRow{}
	const month = "to_char(j.journal_date, 'YYYY-MM')"
	err := r.filtered(ctx, f).Select(month + " AS key, count(*) AS meetings, " + periods + " AS periods").
		Group(month).Order(month).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) SummaryByClassSubject(ctx context.Context, f ListFilter) ([]SummaryRow, error) {
	rows := []SummaryRow{}
	err := r.filtered(ctx, f).Select("j.class_id, c.name AS class_name, j.subject_id, sb.name AS subject_name, " +
		"count(*) AS meetings, " + periods + " AS periods").
		Group("j.class_id, c.name, j.subject_id, sb.name").Order("c.name, sb.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) SummaryByTeacher(ctx context.Context, f ListFilter) ([]SummaryRow, error) {
	rows := []SummaryRow{}
	err := r.filtered(ctx, f).Select("j.teacher_id, u.name AS teacher_name, count(*) AS meetings, " + periods + " AS periods").
		Group("j.teacher_id, u.name").Order("u.name").Scan(&rows).Error
	return rows, err
}
