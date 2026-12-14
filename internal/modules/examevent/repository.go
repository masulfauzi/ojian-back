package examevent

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound = errors.New("event ujian tidak ditemukan")
	ErrInvalid  = errors.New("data event ujian tidak konsisten")
	ErrInUse    = errors.New("event ujian masih dipakai")
)

// GuardError membawa pesan trigger penjaga event (EX001).
type GuardError struct{ Message string }

func (e *GuardError) Error() string { return e.Message }

type ListFilter struct {
	SchoolID   uuid.UUID
	SemesterID *uuid.UUID
	Status     string
	Category   string
	Search     string
	Offset     int
	Limit      int
}

// Repository adalah satu-satunya pemakai GORM untuk tabel exam_events, exam_event_classes, dan
// exam_event_students. Tabel lain (kelas, siswa, jadwal) hanya dibaca.
type Repository interface {
	Create(ctx context.Context, e *Event) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*EventRow, error)
	// FindAny mencari event tanpa batas sekolah (dipakai fase penagihan lewat ID event).
	FindAny(ctx context.Context, id uuid.UUID) (*EventRow, error)
	// Lock mengunci baris event sampai transaksi selesai.
	Lock(ctx context.Context, id uuid.UUID) (*Event, error)
	List(ctx context.Context, f ListFilter) ([]EventRow, int64, error)
	Update(ctx context.Context, e *Event) error
	UpdateFields(ctx context.Context, id uuid.UUID, fields map[string]any) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error

	Classes(ctx context.Context, eventID uuid.UUID) ([]ClassRef, error)
	ReplaceClasses(ctx context.Context, eventID uuid.UUID, items []EventClass) error
	Counts(ctx context.Context, e *Event) (*Counts, error)
	// StartedSchedules menghitung jadwal (tidak dibatalkan) yang sudah dimulai atau punya pengerjaan.
	StartedSchedules(ctx context.Context, eventID uuid.UUID, now time.Time) (int, error)

	// SnapshotStudents mencatat siswa aktif kelas sasaran (semester event) sebagai peserta event.
	SnapshotStudents(ctx context.Context, e *Event) (int, error)
	SetInvoice(ctx context.Context, eventID, invoiceID uuid.UUID) error
	// ActiveStudents mengembalikan siswa aktif sekolah dari ids beserta kelasnya pada semester.
	ActiveStudents(ctx context.Context, schoolID, semesterID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error)
	AddStudents(ctx context.Context, e *Event, students map[uuid.UUID]*uuid.UUID, invoiceID *uuid.UUID) (int, error)
	StudentCount(ctx context.Context, eventID uuid.UUID) (int, error)
	Students(ctx context.Context, eventID uuid.UUID) ([]StudentRow, error)

	// Registered mengembalikan siswa dari ids yang sudah menjadi peserta event.
	Registered(ctx context.Context, eventID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	StudentLabels(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentLabel, error)
	// UnpaidExpired: event awaiting_payment yang ends_on-nya sudah lewat menurut zona waktu sekolah.
	UnpaidExpired(ctx context.Context, now time.Time) ([]uuid.UUID, error)

	// CloseExpired menutup event aktif yang ends_on-nya sudah lewat menurut zona waktu sekolah.
	// Mengembalikan event yang ditutup.
	CloseExpired(ctx context.Context, now time.Time) ([]ClosedEvent, error)
}

// ClosedEvent adalah event yang ditutup otomatis.
type ClosedEvent struct {
	ID       uuid.UUID
	SchoolID uuid.UUID
	Name     string
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

func (r *gormRepository) Create(ctx context.Context, e *Event) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(e).Error)
}

const rowSelect = "ev.*, ay.name AS academic_year_name, sm.term AS semester_term, u.name AS creator_name, sc.timezone"

func (r *gormRepository) base(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("exam_events ev").
		Joins("JOIN academic_years ay ON ay.id = ev.academic_year_id").
		Joins("JOIN semesters sm ON sm.id = ev.semester_id").
		Joins("JOIN users u ON u.id = ev.created_by").
		Joins("JOIN schools sc ON sc.id = ev.school_id")
}

func (r *gormRepository) scanOne(q *gorm.DB) (*EventRow, error) {
	var row EventRow
	res := q.Select(rowSelect).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*EventRow, error) {
	return r.scanOne(r.base(ctx).Where("ev.id = ? AND ev.school_id = ?", id, schoolID))
}

func (r *gormRepository) FindAny(ctx context.Context, id uuid.UUID) (*EventRow, error) {
	return r.scanOne(r.base(ctx).Where("ev.id = ?", id))
}

func (r *gormRepository) Lock(ctx context.Context, id uuid.UUID) (*Event, error) {
	var e Event
	res := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Limit(1).Find(&e)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &e, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]EventRow, int64, error) {
	q := r.base(ctx).Where("ev.school_id = ?", f.SchoolID)
	if f.SemesterID != nil {
		q = q.Where("ev.semester_id = ?", *f.SemesterID)
	}
	if f.Status != "" {
		q = q.Where("ev.status = ?", f.Status)
	}
	if f.Category != "" {
		q = q.Where("ev.category = ?", f.Category)
	}
	if f.Search != "" {
		q = q.Where("ev.name ILIKE ?", pagination.ContainsPattern(f.Search))
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []EventRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(rowSelect).Order("ev.starts_on DESC, ev.created_at DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Update(ctx context.Context, e *Event) error {
	res := r.conn(ctx).Model(e).Where("school_id = ?", e.SchoolID).
		Select("name", "category", "semester_id", "academic_year_id", "starts_on", "ends_on").Updates(e)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) UpdateFields(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	res := r.conn(ctx).Model(&Event{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Event{})
	if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
		return ErrInUse
	}
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Classes(ctx context.Context, eventID uuid.UUID) ([]ClassRef, error) {
	rows := []ClassRef{}
	err := r.conn(ctx).Table("exam_event_classes eec").
		Joins("JOIN classes c ON c.id = eec.class_id").
		Where("eec.event_id = ?", eventID).
		Select("c.id, c.name, c.grade_level").Order("c.grade_level, c.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ReplaceClasses(ctx context.Context, eventID uuid.UUID, items []EventClass) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("event_id = ?", eventID).Delete(&EventClass{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Create(&items).Error
	}))
}

// activeStudentsSQL memilih siswa aktif di kelas sasaran pada semester event (parameter: event_id).
const activeStudentsSQL = `
	SELECT DISTINCT ON (cs.student_id) cs.student_id, cs.school_id, cs.class_id
	FROM exam_events ev
	JOIN exam_event_classes eec ON eec.event_id = ev.id
	JOIN class_students cs      ON cs.class_id = eec.class_id AND cs.semester_id = ev.semester_id
	JOIN students s             ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
	WHERE ev.id = ?`

func (r *gormRepository) Counts(ctx context.Context, e *Event) (*Counts, error) {
	var c Counts
	err := r.conn(ctx).Raw(`
		SELECT (SELECT count(*) FROM exam_event_classes WHERE event_id = ?) AS target_classes,
		       (SELECT count(*) FROM (`+activeStudentsSQL+`) a) AS active_students,
		       (SELECT count(*) FROM exam_event_students WHERE event_id = ?) AS registered,
		       (SELECT count(*) FROM (`+activeStudentsSQL+`) a
		        WHERE NOT EXISTS (SELECT 1 FROM exam_event_students x
		                          WHERE x.event_id = ? AND x.student_id = a.student_id)) AS unregistered,
		       (SELECT count(*) FROM exam_schedules WHERE exam_event_id = ? AND status <> 'cancelled') AS schedules`,
		e.ID, e.ID, e.ID, e.ID, e.ID, e.ID).Scan(&c).Error
	return &c, err
}

func (r *gormRepository) StartedSchedules(ctx context.Context, eventID uuid.UUID, now time.Time) (int, error) {
	var n int
	err := r.conn(ctx).Raw(`
		SELECT count(*) FROM exam_schedules es
		WHERE es.exam_event_id = ? AND es.status <> 'cancelled'
		  AND (es.starts_at <= ? OR EXISTS (SELECT 1 FROM exam_attempts a WHERE a.schedule_id = es.id))`,
		eventID, now).Scan(&n).Error
	return n, err
}

func (r *gormRepository) SnapshotStudents(ctx context.Context, e *Event) (int, error) {
	res := r.conn(ctx).Exec(`
		INSERT INTO exam_event_students (event_id, student_id, school_id, class_id, source)
		SELECT ?, a.student_id, a.school_id, a.class_id, 'snapshot'
		FROM (`+activeStudentsSQL+`) a
		ON CONFLICT (event_id, student_id) DO NOTHING`, e.ID, e.ID)
	return int(res.RowsAffected), translate(res.Error)
}

func (r *gormRepository) SetInvoice(ctx context.Context, eventID, invoiceID uuid.UUID) error {
	return r.conn(ctx).Exec(`UPDATE exam_event_students SET invoice_id = ? WHERE event_id = ? AND invoice_id IS NULL`,
		invoiceID, eventID).Error
}

func (r *gormRepository) ActiveStudents(ctx context.Context, schoolID, semesterID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error) {
	out := map[uuid.UUID]*uuid.UUID{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID      uuid.UUID
		ClassID *uuid.UUID
	}
	err := r.conn(ctx).Raw(`
		SELECT s.id, cs.class_id
		FROM students s
		LEFT JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = ?
		WHERE s.id IN ? AND s.school_id = ? AND s.status = 'active' AND s.deleted_at IS NULL`,
		semesterID, ids, schoolID).Scan(&rows).Error
	for _, row := range rows {
		out[row.ID] = row.ClassID
	}
	return out, err
}

func (r *gormRepository) AddStudents(ctx context.Context, e *Event, students map[uuid.UUID]*uuid.UUID, invoiceID *uuid.UUID) (int, error) {
	type row struct {
		EventID   uuid.UUID  `gorm:"type:uuid"`
		StudentID uuid.UUID  `gorm:"type:uuid"`
		SchoolID  uuid.UUID  `gorm:"type:uuid"`
		ClassID   *uuid.UUID `gorm:"type:uuid"`
		Source    string
		InvoiceID *uuid.UUID `gorm:"type:uuid"`
	}
	items := make([]row, 0, len(students))
	for id, class := range students {
		items = append(items, row{EventID: e.ID, StudentID: id, SchoolID: e.SchoolID, ClassID: class,
			Source: SourceAddition, InvoiceID: invoiceID})
	}
	if len(items) == 0 {
		return 0, nil
	}
	res := r.conn(ctx).Table("exam_event_students").Clauses(clause.OnConflict{DoNothing: true}).Create(&items)
	return int(res.RowsAffected), translate(res.Error)
}

func (r *gormRepository) StudentCount(ctx context.Context, eventID uuid.UUID) (int, error) {
	var n int64
	err := r.conn(ctx).Table("exam_event_students").Where("event_id = ?", eventID).Count(&n).Error
	return int(n), err
}

func (r *gormRepository) Students(ctx context.Context, eventID uuid.UUID) ([]StudentRow, error) {
	rows := []StudentRow{}
	err := r.conn(ctx).Table("exam_event_students ees").
		Joins("JOIN students s ON s.id = ees.student_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Joins("LEFT JOIN classes c ON c.id = ees.class_id").
		Where("ees.event_id = ?", eventID).
		Select("ees.student_id, u.name, s.nis, s.nisn, ees.class_id, c.name AS class_name, ees.source, ees.invoice_id, ees.created_at").
		Order("c.name, u.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) CloseExpired(ctx context.Context, now time.Time) ([]ClosedEvent, error) {
	rows := []ClosedEvent{}
	err := r.conn(ctx).Raw(`
		UPDATE exam_events ev
		SET status = 'closed', closed_at = ?
		FROM schools sc
		WHERE sc.id = ev.school_id
		  AND ev.status = 'active'
		  AND ev.ends_on < (?::timestamptz AT TIME ZONE sc.timezone)::date
		RETURNING ev.id, ev.school_id, ev.name`, now, now).Scan(&rows).Error
	return rows, translate(err)
}

func (r *gormRepository) Registered(ctx context.Context, eventID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	if len(ids) == 0 {
		return out, nil
	}
	err := r.conn(ctx).Table("exam_event_students").Where("event_id = ? AND student_id IN ?", eventID, ids).
		Pluck("student_id", &out).Error
	return out, err
}

func (r *gormRepository) StudentLabels(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentLabel, error) {
	out := map[uuid.UUID]StudentLabel{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []StudentLabel
	err := r.conn(ctx).Table("students s").Joins("JOIN users u ON u.id = s.user_id").
		Where("s.id IN ?", ids).Select("s.id, u.name, s.nis").Scan(&rows).Error
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, err
}

func (r *gormRepository) UnpaidExpired(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	err := r.conn(ctx).Raw(`
		SELECT ev.id FROM exam_events ev
		JOIN schools sc ON sc.id = ev.school_id
		WHERE ev.status = 'awaiting_payment'
		  AND ev.ends_on < (?::timestamptz AT TIME ZONE sc.timezone)::date
		ORDER BY ev.ends_on`, now).Scan(&ids).Error
	return ids, err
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
