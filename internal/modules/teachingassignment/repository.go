package teachingassignment

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

var (
	ErrNotFound = errors.New("data tidak ditemukan")
	// ErrDuplicate: pelanggaran unique (23505).
	ErrDuplicate = errors.New("data sudah ada")
	// ErrInvalid: referensi tidak valid untuk sekolah/tahun pelajaran (FK, 23503).
	ErrInvalid = errors.New("referensi tidak valid")
)

// AssignmentFilter menyaring daftar tugas mengajar satu semester.
type AssignmentFilter struct {
	SchoolID   uuid.UUID
	SemesterID uuid.UUID
	TeacherID  *uuid.UUID
	ClassID    *uuid.UUID
	SubjectID  *uuid.UUID
	GradeLevel int16
}

// Repository adalah satu-satunya pemakai GORM untuk curriculum_allocations, teaching_assignments,
// duty_types, additional_duties, dan admin_settings. Tabel modul lain (users, classes, subjects,
// semesters, schools) hanya dibaca.
type Repository interface {
	semesterctx.Reader
	School(ctx context.Context, schoolID uuid.UUID) (*SchoolInfo, error)
	YearExists(ctx context.Context, schoolID, yearID uuid.UUID) (bool, error)
	Settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error)
	UpsertSettings(ctx context.Context, s *Settings) error

	Teachers(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]TeacherInfo, error)
	SchoolTeachers(ctx context.Context, schoolID uuid.UUID) ([]TeacherInfo, error)
	Classes(ctx context.Context, schoolID, yearID uuid.UUID) ([]ClassInfo, error)
	Subjects(ctx context.Context, schoolID uuid.UUID) ([]SubjectInfo, error)

	ListAllocations(ctx context.Context, schoolID, yearID uuid.UUID, grade int16) ([]AllocationRow, error)
	FindAllocation(ctx context.Context, schoolID, id uuid.UUID) (*AllocationRow, error)
	AllocationFor(ctx context.Context, yearID uuid.UUID, grade int16, subjectID uuid.UUID) (*int16, error)
	CreateAllocation(ctx context.Context, a *Allocation) error
	UpdateAllocationHours(ctx context.Context, schoolID, id uuid.UUID, hours int16) error
	DeleteAllocation(ctx context.Context, schoolID, id uuid.UUID) error
	UpsertAllocations(ctx context.Context, rows []Allocation) error
	// DeleteAllocationsNotIn menghapus alokasi pada tingkat grades yang (tingkat, mapel)-nya tidak ada di keep.
	DeleteAllocationsNotIn(ctx context.Context, schoolID, yearID uuid.UUID, grades []int16, keep []Allocation) (int, error)

	// LockPair mengambil advisory lock transaksi per (semester, kelas, mapel).
	LockPair(ctx context.Context, semesterID, classID, subjectID uuid.UUID) error
	AssignedHours(ctx context.Context, semesterID, classID, subjectID uuid.UUID, exclude *uuid.UUID) (int, error)
	MainExists(ctx context.Context, semesterID, classID, subjectID uuid.UUID, exclude *uuid.UUID) (bool, error)
	AssignmentExists(ctx context.Context, semesterID, teacherID, classID, subjectID uuid.UUID) (bool, error)
	ListAssignments(ctx context.Context, f AssignmentFilter) ([]AssignmentRow, error)
	FindAssignment(ctx context.Context, schoolID, id uuid.UUID) (*AssignmentRow, error)
	AssignmentsOf(ctx context.Context, teacherID, semesterID uuid.UUID) ([]AssignmentRow, error)
	CreateAssignment(ctx context.Context, a *Assignment) error
	UpdateAssignment(ctx context.Context, a *Assignment) error
	DeleteAssignment(ctx context.Context, schoolID, id uuid.UUID) error
	PairTotals(ctx context.Context, semesterID uuid.UUID) (map[Pair]int, map[Pair]int, error)

	ListDutyTypes(ctx context.Context, schoolID uuid.UUID) ([]DutyType, error)
	FindDutyType(ctx context.Context, schoolID, id uuid.UUID) (*DutyType, error)
	CreateDutyType(ctx context.Context, t *DutyType) error
	UpdateDutyType(ctx context.Context, t *DutyType) error
	DeleteDutyType(ctx context.Context, schoolID, id uuid.UUID) error

	ListDuties(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]DutyRow, error)
	FindDuty(ctx context.Context, schoolID, id uuid.UUID) (*DutyRow, error)
	CreateDuty(ctx context.Context, d *Duty) error
	UpdateDuty(ctx context.Context, d *Duty) error
	DeleteDuty(ctx context.Context, schoolID, id uuid.UUID) error

	// Loads: beban semua guru aktif sekolah ditambah guru lain yang punya tugas pada semester.
	Loads(ctx context.Context, schoolID, semesterID uuid.UUID) ([]TeacherLoad, error)

	// SchoolDays: jumlah hari sekolah (hari kerja pengaturan presensi, bawaan Senin–Jumat, bukan
	// hari libur) pada rentang tanggal, dan jumlah hari kerja per minggu.
	SchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) (int, int, error)
	// JournalTotals: JP terlaksana per guru × kelas × mapel dari teaching_journals sampai until.
	JournalTotals(ctx context.Context, schoolID, semesterID uuid.UUID, until date.Date, teacherID *uuid.UUID) ([]PairTotal, error)
	// ScheduleTotals: JP per minggu per guru × kelas × mapel dari teaching_schedules.
	ScheduleTotals(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]PairTotal, error)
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
		return ErrInvalid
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

// ---- semester, sekolah, pengaturan ----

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
	res := r.conn(ctx).Raw(`SELECT name, city, timezone FROM schools WHERE id = ? AND deleted_at IS NULL`, schoolID).Scan(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (r *gormRepository) YearExists(ctx context.Context, schoolID, yearID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Raw(`SELECT count(*) FROM academic_years WHERE id = ? AND school_id = ?`, yearID, schoolID).Scan(&n).Error
	return n > 0, err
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
		DoUpdates: clause.AssignmentColumns([]string{"min_weekly_hours", "max_weekly_hours", "principal_name",
			"principal_nip", "sk_city"}),
	}).Omit("created_at", "updated_at").Create(s).Error
}

// ---- referensi ----

const teacherRoleJoin = `EXISTS (SELECT 1 FROM user_roles ur
	JOIN roles ro ON ro.id = ur.role_id AND ro.code = 'teacher' AND ro.school_id IS NULL AND ro.is_active
	WHERE ur.user_id = u.id)`

func (r *gormRepository) Teachers(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]TeacherInfo, error) {
	out := map[uuid.UUID]TeacherInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []TeacherInfo
	err := r.conn(ctx).Raw(`SELECT u.id, u.name, u.username,
			(u.is_active AND u.deleted_at IS NULL AND `+teacherRoleJoin+`) AS is_teacher
		FROM users u WHERE u.school_id = ? AND u.id IN ?`, schoolID, ids).Scan(&rows).Error
	for _, t := range rows {
		out[t.ID] = t
	}
	return out, err
}

func (r *gormRepository) SchoolTeachers(ctx context.Context, schoolID uuid.UUID) ([]TeacherInfo, error) {
	rows := []TeacherInfo{}
	err := r.conn(ctx).Raw(`SELECT u.id, u.name, u.username, true AS is_teacher FROM users u
		WHERE u.school_id = ? AND u.is_active AND u.deleted_at IS NULL AND `+teacherRoleJoin+`
		ORDER BY u.name, u.username`, schoolID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Classes(ctx context.Context, schoolID, yearID uuid.UUID) ([]ClassInfo, error) {
	rows := []ClassInfo{}
	err := r.conn(ctx).Raw(`SELECT id, academic_year_id, name, grade_level FROM classes
		WHERE school_id = ? AND academic_year_id = ? ORDER BY grade_level, name`, schoolID, yearID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Subjects(ctx context.Context, schoolID uuid.UUID) ([]SubjectInfo, error) {
	rows := []SubjectInfo{}
	err := r.conn(ctx).Raw(`SELECT id, code, name, is_active FROM subjects WHERE school_id = ? ORDER BY name`, schoolID).
		Scan(&rows).Error
	return rows, err
}

// ---- struktur kurikulum ----

func (r *gormRepository) allocationBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("curriculum_allocations ca").
		Joins("JOIN subjects sb ON sb.id = ca.subject_id").
		Select("ca.*, sb.code AS subject_code, sb.name AS subject_name")
}

func (r *gormRepository) ListAllocations(ctx context.Context, schoolID, yearID uuid.UUID, grade int16) ([]AllocationRow, error) {
	q := r.allocationBase(ctx).Where("ca.school_id = ? AND ca.academic_year_id = ?", schoolID, yearID)
	if grade != 0 {
		q = q.Where("ca.grade_level = ?", grade)
	}
	rows := []AllocationRow{}
	err := q.Order("ca.grade_level, sb.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) FindAllocation(ctx context.Context, schoolID, id uuid.UUID) (*AllocationRow, error) {
	rows := []AllocationRow{}
	if err := r.allocationBase(ctx).Where("ca.id = ? AND ca.school_id = ?", id, schoolID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) AllocationFor(ctx context.Context, yearID uuid.UUID, grade int16, subjectID uuid.UUID) (*int16, error) {
	rows := []struct{ HoursPerWeek int16 }{}
	err := r.conn(ctx).Raw(`SELECT hours_per_week FROM curriculum_allocations
		WHERE academic_year_id = ? AND grade_level = ? AND subject_id = ?`, yearID, grade, subjectID).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0].HoursPerWeek, nil
}

func (r *gormRepository) CreateAllocation(ctx context.Context, a *Allocation) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(a).Error)
}

func (r *gormRepository) UpdateAllocationHours(ctx context.Context, schoolID, id uuid.UUID, hours int16) error {
	return affected(r.conn(ctx).Model(&Allocation{}).Where("id = ? AND school_id = ?", id, schoolID).
		Update("hours_per_week", hours))
}

func (r *gormRepository) DeleteAllocation(ctx context.Context, schoolID, id uuid.UUID) error {
	return affected(r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Allocation{}))
}

func (r *gormRepository) UpsertAllocations(ctx context.Context, rows []Allocation) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		if rows[i].ID == uuid.Nil {
			rows[i].ID = uuid.New()
		}
	}
	return translate(r.conn(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "academic_year_id"}, {Name: "grade_level"}, {Name: "subject_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"hours_per_week"}),
	}).Omit("created_at", "updated_at").Create(&rows).Error)
}

func (r *gormRepository) DeleteAllocationsNotIn(ctx context.Context, schoolID, yearID uuid.UUID, grades []int16, keep []Allocation) (int, error) {
	if len(grades) == 0 {
		return 0, nil
	}
	q := r.conn(ctx).Where("school_id = ? AND academic_year_id = ? AND grade_level IN ?", schoolID, yearID, grades)
	if len(keep) > 0 {
		parts := make([]string, 0, len(keep))
		args := make([]any, 0, len(keep)*2)
		for _, k := range keep {
			parts = append(parts, "(?::smallint, ?::uuid)")
			args = append(args, k.GradeLevel, k.SubjectID)
		}
		q = q.Where("(grade_level, subject_id) NOT IN ("+strings.Join(parts, ", ")+")", args...)
	}
	res := q.Delete(&Allocation{})
	return int(res.RowsAffected), res.Error
}

// ---- tugas mengajar ----

func (r *gormRepository) LockPair(ctx context.Context, semesterID, classID, subjectID uuid.UUID) error {
	return r.conn(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended('ta:' || ?::text || ?::text || ?::text, 0))`,
		semesterID, classID, subjectID).Error
}

func excludeClause(q *gorm.DB, exclude *uuid.UUID) *gorm.DB {
	if exclude != nil {
		return q.Where("id <> ?", *exclude)
	}
	return q
}

func (r *gormRepository) AssignedHours(ctx context.Context, semesterID, classID, subjectID uuid.UUID, exclude *uuid.UUID) (int, error) {
	var n int
	q := r.conn(ctx).Model(&Assignment{}).Select("COALESCE(sum(hours_per_week), 0)").
		Where("semester_id = ? AND class_id = ? AND subject_id = ?", semesterID, classID, subjectID)
	err := excludeClause(q, exclude).Scan(&n).Error
	return n, err
}

func (r *gormRepository) MainExists(ctx context.Context, semesterID, classID, subjectID uuid.UUID, exclude *uuid.UUID) (bool, error) {
	var n int64
	q := r.conn(ctx).Model(&Assignment{}).
		Where("semester_id = ? AND class_id = ? AND subject_id = ? AND role = 'main'", semesterID, classID, subjectID)
	err := excludeClause(q, exclude).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) AssignmentExists(ctx context.Context, semesterID, teacherID, classID, subjectID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&Assignment{}).Where("semester_id = ? AND teacher_id = ? AND class_id = ? AND subject_id = ?",
		semesterID, teacherID, classID, subjectID).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) assignmentBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("teaching_assignments ta").
		Joins("JOIN users u ON u.id = ta.teacher_id").
		Joins("JOIN classes c ON c.id = ta.class_id").
		Joins("JOIN subjects sb ON sb.id = ta.subject_id").
		Select(`ta.*, u.name AS teacher_name, u.username AS teacher_username, c.name AS class_name,
			c.grade_level, sb.code AS subject_code, sb.name AS subject_name`)
}

func (r *gormRepository) ListAssignments(ctx context.Context, f AssignmentFilter) ([]AssignmentRow, error) {
	q := r.assignmentBase(ctx).Where("ta.school_id = ? AND ta.semester_id = ?", f.SchoolID, f.SemesterID)
	if f.TeacherID != nil {
		q = q.Where("ta.teacher_id = ?", *f.TeacherID)
	}
	if f.ClassID != nil {
		q = q.Where("ta.class_id = ?", *f.ClassID)
	}
	if f.SubjectID != nil {
		q = q.Where("ta.subject_id = ?", *f.SubjectID)
	}
	if f.GradeLevel != 0 {
		q = q.Where("c.grade_level = ?", f.GradeLevel)
	}
	rows := []AssignmentRow{}
	err := q.Order("u.name, sb.name, c.grade_level, c.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) FindAssignment(ctx context.Context, schoolID, id uuid.UUID) (*AssignmentRow, error) {
	rows := []AssignmentRow{}
	if err := r.assignmentBase(ctx).Where("ta.id = ? AND ta.school_id = ?", id, schoolID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) AssignmentsOf(ctx context.Context, teacherID, semesterID uuid.UUID) ([]AssignmentRow, error) {
	rows := []AssignmentRow{}
	err := r.assignmentBase(ctx).Where("ta.teacher_id = ? AND ta.semester_id = ?", teacherID, semesterID).
		Order("sb.name, c.grade_level, c.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) CreateAssignment(ctx context.Context, a *Assignment) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(a).Error)
}

func (r *gormRepository) UpdateAssignment(ctx context.Context, a *Assignment) error {
	return affected(r.conn(ctx).Model(&Assignment{}).Where("id = ? AND school_id = ?", a.ID, a.SchoolID).Updates(map[string]any{
		"teacher_id": a.TeacherID, "hours_per_week": a.HoursPerWeek, "role": a.Role, "notes": a.Notes,
		"updated_by": a.UpdatedBy}))
}

func (r *gormRepository) DeleteAssignment(ctx context.Context, schoolID, id uuid.UUID) error {
	return affected(r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Assignment{}))
}

func (r *gormRepository) PairTotals(ctx context.Context, semesterID uuid.UUID) (map[Pair]int, map[Pair]int, error) {
	rows := []struct {
		ClassID, SubjectID uuid.UUID
		Hours, Teachers    int
	}{}
	err := r.conn(ctx).Raw(`SELECT class_id, subject_id, sum(hours_per_week) AS hours, count(*) AS teachers
		FROM teaching_assignments WHERE semester_id = ? GROUP BY class_id, subject_id`, semesterID).Scan(&rows).Error
	hours, teachers := map[Pair]int{}, map[Pair]int{}
	for _, x := range rows {
		p := Pair{ClassID: x.ClassID, SubjectID: x.SubjectID}
		hours[p], teachers[p] = x.Hours, x.Teachers
	}
	return hours, teachers, err
}

// ---- tugas tambahan ----

func (r *gormRepository) ListDutyTypes(ctx context.Context, schoolID uuid.UUID) ([]DutyType, error) {
	rows := []DutyType{}
	err := r.conn(ctx).Where("school_id = ?", schoolID).Order("lower(name)").Find(&rows).Error
	return rows, err
}

func (r *gormRepository) FindDutyType(ctx context.Context, schoolID, id uuid.UUID) (*DutyType, error) {
	rows := []DutyType{}
	if err := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) CreateDutyType(ctx context.Context, t *DutyType) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(t).Error)
}

func (r *gormRepository) UpdateDutyType(ctx context.Context, t *DutyType) error {
	return affected(r.conn(ctx).Model(&DutyType{}).Where("id = ? AND school_id = ?", t.ID, t.SchoolID).Updates(map[string]any{
		"name": t.Name, "default_equivalent_hours": t.DefaultEquivalentHours, "is_active": t.IsActive}))
}

func (r *gormRepository) DeleteDutyType(ctx context.Context, schoolID, id uuid.UUID) error {
	return affected(r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&DutyType{}))
}

func (r *gormRepository) dutyBase(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("additional_duties ad").
		Joins("JOIN users u ON u.id = ad.teacher_id").
		Select(`ad.id, ad.school_id, ad.semester_id, ad.teacher_id, ad.duty_type_id, ad.name,
			ad.equivalent_hours::float8 AS equivalent_hours, ad.notes, ad.created_by, ad.updated_by, ad.created_at,
			ad.updated_at, u.name AS teacher_name, u.username AS teacher_username`)
}

func (r *gormRepository) ListDuties(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]DutyRow, error) {
	q := r.dutyBase(ctx).Where("ad.school_id = ? AND ad.semester_id = ?", schoolID, semesterID)
	if teacherID != nil {
		q = q.Where("ad.teacher_id = ?", *teacherID)
	}
	rows := []DutyRow{}
	err := q.Order("u.name, lower(ad.name)").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) FindDuty(ctx context.Context, schoolID, id uuid.UUID) (*DutyRow, error) {
	rows := []DutyRow{}
	if err := r.dutyBase(ctx).Where("ad.id = ? AND ad.school_id = ?", id, schoolID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *gormRepository) CreateDuty(ctx context.Context, d *Duty) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	return translate(r.conn(ctx).Omit("created_at", "updated_at").Create(d).Error)
}

func (r *gormRepository) UpdateDuty(ctx context.Context, d *Duty) error {
	return affected(r.conn(ctx).Model(&Duty{}).Where("id = ? AND school_id = ?", d.ID, d.SchoolID).Updates(map[string]any{
		"name": d.Name, "equivalent_hours": d.EquivalentHours, "notes": d.Notes, "updated_by": d.UpdatedBy}))
}

func (r *gormRepository) DeleteDuty(ctx context.Context, schoolID, id uuid.UUID) error {
	return affected(r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Duty{}))
}

// ---- beban ----

func (r *gormRepository) Loads(ctx context.Context, schoolID, semesterID uuid.UUID) ([]TeacherLoad, error) {
	rows := []TeacherLoad{}
	err := r.conn(ctx).Raw(`
		WITH a AS (
			SELECT teacher_id, sum(hours_per_week)::int AS hours, count(*)::int AS n, count(DISTINCT class_id)::int AS classes
			FROM teaching_assignments WHERE school_id = ? AND semester_id = ? GROUP BY teacher_id
		), d AS (
			SELECT teacher_id, sum(equivalent_hours)::float8 AS hours
			FROM additional_duties WHERE school_id = ? AND semester_id = ? GROUP BY teacher_id
		)
		SELECT u.id AS teacher_id, u.name, u.username, COALESCE(a.hours, 0) AS teaching_hours,
		       COALESCE(d.hours, 0) AS duty_hours, COALESCE(a.n, 0) AS assignments, COALESCE(a.classes, 0) AS classes
		FROM users u
		LEFT JOIN a ON a.teacher_id = u.id
		LEFT JOIN d ON d.teacher_id = u.id
		WHERE u.school_id = ?
		  AND (a.teacher_id IS NOT NULL OR d.teacher_id IS NOT NULL
		       OR (u.is_active AND u.deleted_at IS NULL AND `+teacherRoleJoin+`))
		ORDER BY u.name, u.username`, schoolID, semesterID, schoolID, semesterID, schoolID).Scan(&rows).Error
	return rows, err
}

// ---- realisasi (teaching_journals, teaching_schedules, attendance_settings, school_holidays hanya dibaca) ----

func (r *gormRepository) SchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) (int, int, error) {
	var row struct{ Days, PerWeek int }
	err := r.conn(ctx).Raw(`WITH wd AS (
			SELECT COALESCE((SELECT work_days FROM attendance_settings WHERE school_id = ?), '{1,2,3,4,5}'::smallint[]) AS days)
		SELECT (SELECT count(*) FROM generate_series(?::date, ?::date, interval '1 day') AS d, wd
				WHERE extract(isodow FROM d)::smallint = ANY (wd.days)
				  AND NOT EXISTS (SELECT 1 FROM school_holidays h WHERE h.school_id = ?
				                  AND d::date BETWEEN h.start_date AND h.end_date)) AS days,
			(SELECT cardinality(days) FROM wd) AS per_week`, schoolID, from, to, schoolID).Scan(&row).Error
	return row.Days, row.PerWeek, err
}

const pairNames = `u.name AS teacher_name, c.name AS class_name, c.grade_level, sb.code AS subject_code, sb.name AS subject_name`

func (r *gormRepository) JournalTotals(ctx context.Context, schoolID, semesterID uuid.UUID, until date.Date, teacherID *uuid.UUID) ([]PairTotal, error) {
	q := r.conn(ctx).Table("teaching_journals j").
		Joins("JOIN users u ON u.id = j.teacher_id").Joins("JOIN classes c ON c.id = j.class_id").
		Joins("JOIN subjects sb ON sb.id = j.subject_id").
		Select(`j.teacher_id, j.class_id, j.subject_id, sum(j.period_to - j.period_from + 1) AS hours, count(*) AS meetings, `+pairNames).
		Where("j.school_id = ? AND j.semester_id = ? AND j.journal_date <= ?", schoolID, semesterID, until)
	if teacherID != nil {
		q = q.Where("j.teacher_id = ?", *teacherID)
	}
	out := []PairTotal{}
	err := q.Group("j.teacher_id, j.class_id, j.subject_id, u.name, c.name, c.grade_level, sb.code, sb.name").Scan(&out).Error
	return out, err
}

func (r *gormRepository) ScheduleTotals(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]PairTotal, error) {
	q := r.conn(ctx).Table("teaching_schedules s").
		Joins("JOIN users u ON u.id = s.teacher_id").Joins("JOIN classes c ON c.id = s.class_id").
		Joins("JOIN subjects sb ON sb.id = s.subject_id").
		Select(`s.teacher_id, s.class_id, s.subject_id, sum(s.period_to - s.period_from + 1) AS hours, count(*) AS meetings, `+pairNames).
		Where("s.school_id = ? AND s.semester_id = ?", schoolID, semesterID)
	if teacherID != nil {
		q = q.Where("s.teacher_id = ?", *teacherID)
	}
	out := []PairTotal{}
	err := q.Group("s.teacher_id, s.class_id, s.subject_id, u.name, c.name, c.grade_level, sb.code, sb.name").Scan(&out).Error
	return out, err
}
