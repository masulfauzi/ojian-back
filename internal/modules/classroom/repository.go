package classroom

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound  = errors.New("kelas tidak ditemukan")
	ErrDuplicate = errors.New("nama kelas sudah dipakai")
	ErrInUse     = errors.New("kelas masih dipakai")
	ErrInvalid   = errors.New("data kelas tidak konsisten")
)

type ListFilter struct {
	SchoolID       uuid.UUID
	AcademicYearID *uuid.UUID
	GradeLevel     int16
	Search         string
	// SemesterID menentukan jumlah siswa yang dihitung (nil = 0).
	SemesterID *uuid.UUID
	Offset     int
	Limit      int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel classes dan
// class_students. Query baca menggabungkan users/students secara read-only.
// Semua method menerima schoolID sebagai lingkup wajib.
type Repository interface {
	Create(ctx context.Context, c *Class) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Class, error)
	FindRow(ctx context.Context, schoolID, id uuid.UUID, semesterID *uuid.UUID) (*ClassRow, error)
	FindByName(ctx context.Context, schoolID, yearID uuid.UUID, name string) (*Class, error)
	FindMany(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]Class, error)
	NameExists(ctx context.Context, schoolID, yearID uuid.UUID, name string, excludeID uuid.UUID) (bool, error)
	List(ctx context.Context, f ListFilter) ([]ClassRow, int64, error)
	Update(ctx context.Context, c *Class) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
	// CopyClasses menyalin nama dan tingkat kelas antar tahun (query 6.5), tanpa wali kelas.
	CopyClasses(ctx context.Context, schoolID, fromYearID, toYearID uuid.UUID) (int64, error)

	Members(ctx context.Context, schoolID, classID, semesterID uuid.UUID) ([]MemberRow, error)
	// UpsertMemberships menempatkan siswa; baris (siswa, semester) yang sudah ada dipindah kelasnya.
	UpsertMemberships(ctx context.Context, rows []ClassStudent) error
	RemoveMembership(ctx context.Context, schoolID, classID, studentID, semesterID uuid.UUID) error
	// MembershipsOf mengembalikan keanggotaan pada semester untuk kelas-kelas tertentu.
	MembershipsOf(ctx context.Context, schoolID, semesterID uuid.UUID, classIDs []uuid.UUID) ([]ClassStudent, error)
	// CopyMemberships menyalin keanggotaan siswa aktif ke semester lain di tahun yang sama (query 6.6).
	CopyMemberships(ctx context.Context, schoolID, fromSemesterID, toSemesterID uuid.UUID) (int64, error)
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

// conn memakai transaksi dari context bila ada (lihat database.Transactor).
func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

func (r *gormRepository) Create(ctx context.Context, c *Class) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(c).Error)
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Class, error) {
	var c Class
	err := r.conn(ctx).First(&c, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &c, err
}

func (r *gormRepository) FindByName(ctx context.Context, schoolID, yearID uuid.UUID, name string) (*Class, error) {
	var c Class
	err := r.conn(ctx).First(&c, "school_id = ? AND academic_year_id = ? AND lower(name) = ?",
		schoolID, yearID, strings.ToLower(strings.TrimSpace(name))).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &c, err
}

func (r *gormRepository) FindMany(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]Class, error) {
	classes := []Class{}
	if len(ids) == 0 {
		return classes, nil
	}
	err := r.conn(ctx).Where("school_id = ? AND id IN ?", schoolID, ids).Find(&classes).Error
	return classes, err
}

func (r *gormRepository) NameExists(ctx context.Context, schoolID, yearID uuid.UUID, name string, excludeID uuid.UUID) (bool, error) {
	q := r.conn(ctx).Model(&Class{}).Where("school_id = ? AND academic_year_id = ? AND lower(name) = ?",
		schoolID, yearID, strings.ToLower(strings.TrimSpace(name)))
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

// rows membangun query kelas + nama wali kelas + jumlah siswa pada semester (0 bila nil).
func (r *gormRepository) rows(ctx context.Context, schoolID uuid.UUID, semesterID *uuid.UUID) *gorm.DB {
	q := r.conn(ctx).Table("classes c").
		Joins("LEFT JOIN users h ON h.id = c.homeroom_user_id").
		Where("c.school_id = ?", schoolID)
	if semesterID != nil {
		return q.Select(`c.*, h.name AS homeroom_name,
			(SELECT count(*) FROM class_students cs WHERE cs.class_id = c.id AND cs.semester_id = ?) AS student_count`,
			*semesterID)
	}
	return q.Select("c.*, h.name AS homeroom_name, 0 AS student_count")
}

func (r *gormRepository) FindRow(ctx context.Context, schoolID, id uuid.UUID, semesterID *uuid.UUID) (*ClassRow, error) {
	var row ClassRow
	res := r.rows(ctx, schoolID, semesterID).Where("c.id = ?", id).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]ClassRow, int64, error) {
	filter := func(q *gorm.DB) *gorm.DB {
		if f.AcademicYearID != nil {
			q = q.Where("c.academic_year_id = ?", *f.AcademicYearID)
		}
		if f.GradeLevel > 0 {
			q = q.Where("c.grade_level = ?", f.GradeLevel)
		}
		if f.Search != "" {
			q = q.Where("c.name ILIKE ?", pagination.ContainsPattern(f.Search))
		}
		return q
	}
	var total int64
	if err := filter(r.conn(ctx).Table("classes c").Where("c.school_id = ?", f.SchoolID)).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ClassRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := filter(r.rows(ctx, f.SchoolID, f.SemesterID)).
		Order("c.grade_level").Order("lower(c.name)").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Update(ctx context.Context, c *Class) error {
	c.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(c).Where("school_id = ?", c.SchoolID).
		Select("name", "grade_level", "homeroom_user_id", "updated_at").Updates(c)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Class{})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) CopyClasses(ctx context.Context, schoolID, fromYearID, toYearID uuid.UUID) (int64, error) {
	res := r.conn(ctx).Exec(`
		INSERT INTO classes (id, school_id, academic_year_id, name, grade_level)
		SELECT gen_random_uuid(), school_id, ?, name, grade_level
		FROM classes
		WHERE school_id = ? AND academic_year_id = ?
		ON CONFLICT (school_id, academic_year_id, lower(name)) DO NOTHING`,
		toYearID, schoolID, fromYearID)
	return res.RowsAffected, translate(res.Error)
}

func (r *gormRepository) Members(ctx context.Context, schoolID, classID, semesterID uuid.UUID) ([]MemberRow, error) {
	rows := []MemberRow{}
	err := r.conn(ctx).Raw(`
		SELECT s.id AS student_id, s.nis, s.nisn, u.name, s.gender, s.status
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.deleted_at IS NULL
		JOIN users u    ON u.id = s.user_id
		WHERE cs.class_id = ? AND cs.semester_id = ? AND cs.school_id = ?
		ORDER BY u.name`, classID, semesterID, schoolID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) UpsertMemberships(ctx context.Context, rows []ClassStudent) error {
	if len(rows) == 0 {
		return nil
	}
	now := time.Now()
	for i := range rows {
		rows[i].CreatedAt, rows[i].UpdatedAt = now, now
	}
	err := r.conn(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "student_id"}, {Name: "semester_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"class_id", "academic_year_id", "updated_at"}),
	}).Create(&rows).Error
	return translate(err)
}

func (r *gormRepository) RemoveMembership(ctx context.Context, schoolID, classID, studentID, semesterID uuid.UUID) error {
	res := r.conn(ctx).Where("school_id = ? AND class_id = ? AND student_id = ? AND semester_id = ?",
		schoolID, classID, studentID, semesterID).Delete(&ClassStudent{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) MembershipsOf(ctx context.Context, schoolID, semesterID uuid.UUID, classIDs []uuid.UUID) ([]ClassStudent, error) {
	rows := []ClassStudent{}
	if len(classIDs) == 0 {
		return rows, nil
	}
	err := r.conn(ctx).Where("school_id = ? AND semester_id = ? AND class_id IN ?", schoolID, semesterID, classIDs).
		Find(&rows).Error
	return rows, err
}

func (r *gormRepository) CopyMemberships(ctx context.Context, schoolID, fromSemesterID, toSemesterID uuid.UUID) (int64, error) {
	res := r.conn(ctx).Exec(`
		INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
		SELECT cs.student_id, ?, cs.class_id, cs.school_id, cs.academic_year_id
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		WHERE cs.semester_id = ? AND cs.school_id = ?
		ON CONFLICT (student_id, semester_id) DO NOTHING`,
		toSemesterID, fromSemesterID, schoolID)
	return res.RowsAffected, translate(res.Error)
}

// translate memetakan error database ke sentinel error modul.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return ErrInUse
	case errors.Is(err, gorm.ErrCheckConstraintViolated):
		return ErrInvalid
	default:
		return err
	}
}
