package schedule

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
	ErrNotFound = errors.New("jadwal tidak ditemukan")
	ErrInvalid  = errors.New("data jadwal tidak konsisten")
	ErrInUse    = errors.New("jadwal masih dipakai")
)

// GuardError membawa pesan trigger penjaga jadwal (EX001).
type GuardError struct{ Message string }

func (e *GuardError) Error() string { return e.Message }

type ListFilter struct {
	SchoolID    uuid.UUID
	ExamID      *uuid.UUID
	ExamEventID *uuid.UUID
	SemesterID  *uuid.UUID
	Status      string
	Search      string
	CreatedBy   *uuid.UUID
	Offset      int
	Limit       int
}

// Repository adalah satu-satunya pemakai GORM untuk tabel exam_schedules, exam_schedule_classes,
// dan exam_participants. Tabel lain hanya dibaca lewat join.
type Repository interface {
	Create(ctx context.Context, s *Schedule) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error)
	// FindForUpdate mengunci baris jadwal sampai transaksi selesai.
	FindForUpdate(ctx context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error)
	List(ctx context.Context, f ListFilter) ([]ScheduleRow, int64, error)
	Update(ctx context.Context, s *Schedule) error
	UpdateFields(ctx context.Context, schoolID, id uuid.UUID, fields map[string]any) error
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
	AttemptCount(ctx context.Context, scheduleID uuid.UUID) (int64, error)
	QuestionCount(ctx context.Context, examID uuid.UUID) (int, error)

	Classes(ctx context.Context, scheduleID uuid.UUID) ([]ClassRef, error)
	ReplaceClasses(ctx context.Context, scheduleID uuid.UUID, items []ScheduleClass) error
	Conflicts(ctx context.Context, classIDs []uuid.UUID, excludeID uuid.UUID, startsAt, endsAt time.Time) ([]Conflict, error)

	Participants(ctx context.Context, scheduleID uuid.UUID) ([]ParticipantRow, error)
	// PreviewParticipants menghitung peserta dari kelas target yang belum tersimpan (jadwal draft).
	PreviewParticipants(ctx context.Context, scheduleID uuid.UUID) ([]ParticipantRow, error)
	FindParticipant(ctx context.Context, scheduleID, studentID uuid.UUID) (*Participant, error)
	CreateParticipants(ctx context.Context, items []Participant) error
	UpdateParticipant(ctx context.Context, p *Participant) error
	// SyncParticipants menambah siswa aktif kelas target yang sudah menjadi peserta event.
	SyncParticipants(ctx context.Context, scheduleID uuid.UUID) (int64, error)
	// UnregisteredCount: siswa aktif kelas target yang belum menjadi peserta event (dilewati sync).
	UnregisteredCount(ctx context.Context, scheduleID uuid.UUID) (int64, error)
	// EventStudent: siswa terdaftar sebagai peserta event (exam_event_students).
	EventStudent(ctx context.Context, eventID, studentID uuid.UUID) (bool, error)
	EligibleCount(ctx context.Context, scheduleID uuid.UUID) (int64, error)
	// StudentActive: siswa ada di sekolah dan berstatus aktif; mengembalikan kelasnya pada semester.
	StudentActive(ctx context.Context, schoolID, studentID, semesterID uuid.UUID) (bool, *uuid.UUID, error)
	RemedialCandidates(ctx context.Context, scheduleID uuid.UUID, threshold *float64) ([]Participant, error)

	Monitor(ctx context.Context, scheduleID uuid.UUID) ([]MonitorRow, error)
	Results(ctx context.Context, scheduleID uuid.UUID, policy string) ([]ResultRow, error)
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

func (r *gormRepository) Create(ctx context.Context, s *Schedule) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(s).Error)
}

const rowSelect = "es.*, e.title AS exam_title, e.subject_id, sb.name AS subject_name, " +
	"u.name AS creator_name, sc.timezone, ev.name AS exam_event_name, ev.status AS exam_event_status"

func (r *gormRepository) base(ctx context.Context, schoolID uuid.UUID) *gorm.DB {
	return r.conn(ctx).Table("exam_schedules es").
		Joins("JOIN exams e ON e.id = es.exam_id").
		Joins("JOIN subjects sb ON sb.id = e.subject_id").
		Joins("JOIN users u ON u.id = es.created_by").
		Joins("JOIN schools sc ON sc.id = es.school_id").
		Joins("JOIN exam_events ev ON ev.id = es.exam_event_id").
		Where("es.school_id = ?", schoolID)
}

func (r *gormRepository) find(ctx context.Context, schoolID, id uuid.UUID, lock bool) (*ScheduleRow, error) {
	if lock {
		// Kunci baris jadwal saja; join hanya untuk tampilan.
		var s Schedule
		res := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND school_id = ?", id, schoolID).Limit(1).Find(&s)
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 0 {
			return nil, ErrNotFound
		}
	}
	var row ScheduleRow
	res := r.base(ctx, schoolID).Where("es.id = ?", id).Select(rowSelect).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error) {
	return r.find(ctx, schoolID, id, false)
}

func (r *gormRepository) FindForUpdate(ctx context.Context, schoolID, id uuid.UUID) (*ScheduleRow, error) {
	return r.find(ctx, schoolID, id, true)
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]ScheduleRow, int64, error) {
	q := r.base(ctx, f.SchoolID)
	if f.ExamID != nil {
		q = q.Where("es.exam_id = ?", *f.ExamID)
	}
	if f.ExamEventID != nil {
		q = q.Where("es.exam_event_id = ?", *f.ExamEventID)
	}
	if f.SemesterID != nil {
		q = q.Where("es.semester_id = ?", *f.SemesterID)
	}
	if f.Status != "" {
		q = q.Where("es.status = ?", f.Status)
	}
	if f.CreatedBy != nil {
		q = q.Where("es.created_by = ?", *f.CreatedBy)
	}
	if f.Search != "" {
		p := pagination.ContainsPattern(f.Search)
		q = q.Where("(es.title ILIKE ? OR e.title ILIKE ?)", p, p)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ScheduleRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(rowSelect).Order("es.starts_at DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Update(ctx context.Context, s *Schedule) error {
	res := r.conn(ctx).Model(s).Where("school_id = ?", s.SchoolID).Select(
		"exam_id", "exam_event_id", "semester_id", "academic_year_id", "title", "category", "starts_at", "ends_at",
		"duration_minutes", "hard_deadline", "shuffle_questions", "shuffle_options", "token_enabled",
		"token_length", "token_rotate_minutes", "token_secret", "max_attempts", "score_policy",
		"passing_score", "result_visibility", "review_visibility",
	).Updates(s)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) UpdateFields(ctx context.Context, schoolID, id uuid.UUID, fields map[string]any) error {
	res := r.conn(ctx).Model(&Schedule{}).Where("id = ? AND school_id = ?", id, schoolID).Updates(fields)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("schedule_id = ?", id).Delete(&Participant{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ? AND school_id = ?", id, schoolID).Delete(&Schedule{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
	// Dirujuk pengerjaan atau jadwal remedial.
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return ErrInUse
	}
	return translate(err)
}

func (r *gormRepository) AttemptCount(ctx context.Context, scheduleID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn(ctx).Table("exam_attempts").Where("schedule_id = ?", scheduleID).Count(&n).Error
	return n, err
}

func (r *gormRepository) QuestionCount(ctx context.Context, examID uuid.UUID) (int, error) {
	var n int64
	err := r.conn(ctx).Table("exam_questions").Where("exam_id = ?", examID).Count(&n).Error
	return int(n), err
}

func (r *gormRepository) Classes(ctx context.Context, scheduleID uuid.UUID) ([]ClassRef, error) {
	rows := []ClassRef{}
	err := r.conn(ctx).Table("exam_schedule_classes esc").
		Joins("JOIN classes c ON c.id = esc.class_id").
		Where("esc.schedule_id = ?", scheduleID).
		Select("c.id, c.name, c.grade_level").Order("c.grade_level, c.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ReplaceClasses(ctx context.Context, scheduleID uuid.UUID, items []ScheduleClass) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("schedule_id = ?", scheduleID).Delete(&ScheduleClass{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Create(&items).Error
	}))
}

func (r *gormRepository) Conflicts(ctx context.Context, classIDs []uuid.UUID, excludeID uuid.UUID, startsAt, endsAt time.Time) ([]Conflict, error) {
	rows := []Conflict{}
	if len(classIDs) == 0 {
		return rows, nil
	}
	err := r.conn(ctx).Raw(`
		SELECT DISTINCT es.id, es.title, es.starts_at, es.ends_at
		FROM exam_schedule_classes esc
		JOIN exam_schedules es ON es.id = esc.schedule_id
		WHERE esc.class_id IN ?
		  AND es.status <> 'cancelled'
		  AND es.id <> ?
		  AND tstzrange(es.starts_at, es.ends_at) && tstzrange(?, ?)
		ORDER BY es.starts_at`, classIDs, excludeID, startsAt, endsAt).Scan(&rows).Error
	return rows, err
}

const participantSelect = `p.*, u.name, s.nis, s.nisn, c.name AS class_name,
	(SELECT count(*) FROM exam_attempts a WHERE a.schedule_id = p.schedule_id AND a.student_id = p.student_id) AS attempts`

func (r *gormRepository) Participants(ctx context.Context, scheduleID uuid.UUID) ([]ParticipantRow, error) {
	rows := []ParticipantRow{}
	err := r.conn(ctx).Table("exam_participants p").
		Joins("JOIN students s ON s.id = p.student_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Joins("LEFT JOIN classes c ON c.id = p.class_id").
		Where("p.schedule_id = ?", scheduleID).
		Select(participantSelect).Order("c.name, u.name").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) PreviewParticipants(ctx context.Context, scheduleID uuid.UUID) ([]ParticipantRow, error) {
	rows := []ParticipantRow{}
	err := r.conn(ctx).Raw(`
		SELECT es.id AS schedule_id, cs.student_id, cs.school_id, cs.class_id, 'class' AS source,
		       'eligible' AS status, 0 AS extra_time_minutes, 0 AS extra_attempts,
		       u.name, s.nis, s.nisn, c.name AS class_name, true AS preview
		FROM exam_schedules es
		JOIN exam_schedule_classes esc ON esc.schedule_id = es.id
		JOIN class_students cs         ON cs.class_id = esc.class_id AND cs.semester_id = es.semester_id
		JOIN students s                ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN exam_event_students ees   ON ees.event_id = es.exam_event_id AND ees.student_id = cs.student_id
		JOIN users u                   ON u.id = s.user_id
		JOIN classes c                 ON c.id = cs.class_id
		WHERE es.id = ?
		  AND NOT EXISTS (SELECT 1 FROM exam_participants p
		                  WHERE p.schedule_id = es.id AND p.student_id = cs.student_id)
		ORDER BY c.name, u.name`, scheduleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) FindParticipant(ctx context.Context, scheduleID, studentID uuid.UUID) (*Participant, error) {
	var p Participant
	res := r.conn(ctx).Where("schedule_id = ? AND student_id = ?", scheduleID, studentID).Limit(1).Find(&p)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &p, nil
}

func (r *gormRepository) CreateParticipants(ctx context.Context, items []Participant) error {
	if len(items) == 0 {
		return nil
	}
	return translate(r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&items, 500).Error)
}

func (r *gormRepository) UpdateParticipant(ctx context.Context, p *Participant) error {
	res := r.conn(ctx).Model(&Participant{}).
		Where("schedule_id = ? AND student_id = ?", p.ScheduleID, p.StudentID).
		Updates(map[string]any{
			"status": p.Status, "extra_time_minutes": p.ExtraTimeMinutes,
			"extra_attempts": p.ExtraAttempts, "note": p.Note,
		})
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) SyncParticipants(ctx context.Context, scheduleID uuid.UUID) (int64, error) {
	res := r.conn(ctx).Exec(`
		INSERT INTO exam_participants (schedule_id, student_id, school_id, class_id, source)
		SELECT es.id, cs.student_id, cs.school_id, cs.class_id, 'class'
		FROM exam_schedules es
		JOIN exam_schedule_classes esc ON esc.schedule_id = es.id
		JOIN class_students cs         ON cs.class_id = esc.class_id AND cs.semester_id = es.semester_id
		JOIN students s                ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN exam_event_students ees   ON ees.event_id = es.exam_event_id AND ees.student_id = cs.student_id
		WHERE es.id = ?
		ON CONFLICT (schedule_id, student_id) DO NOTHING`, scheduleID)
	return res.RowsAffected, translate(res.Error)
}

func (r *gormRepository) UnregisteredCount(ctx context.Context, scheduleID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn(ctx).Raw(`
		SELECT count(DISTINCT cs.student_id)
		FROM exam_schedules es
		JOIN exam_schedule_classes esc ON esc.schedule_id = es.id
		JOIN class_students cs         ON cs.class_id = esc.class_id AND cs.semester_id = es.semester_id
		JOIN students s                ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		WHERE es.id = ?
		  AND NOT EXISTS (SELECT 1 FROM exam_event_students ees
		                  WHERE ees.event_id = es.exam_event_id AND ees.student_id = cs.student_id)`,
		scheduleID).Scan(&n).Error
	return n, err
}

func (r *gormRepository) EventStudent(ctx context.Context, eventID, studentID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("exam_event_students").Where("event_id = ? AND student_id = ?", eventID, studentID).
		Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) EligibleCount(ctx context.Context, scheduleID uuid.UUID) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&Participant{}).
		Where("schedule_id = ? AND status = ?", scheduleID, ParticipantEligible).Count(&n).Error
	return n, err
}

func (r *gormRepository) StudentActive(ctx context.Context, schoolID, studentID, semesterID uuid.UUID) (bool, *uuid.UUID, error) {
	var row struct {
		ID      uuid.UUID
		ClassID *uuid.UUID
	}
	res := r.conn(ctx).Raw(`
		SELECT s.id, cs.class_id
		FROM students s
		LEFT JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = ?
		WHERE s.id = ? AND s.school_id = ? AND s.status = 'active' AND s.deleted_at IS NULL`,
		semesterID, studentID, schoolID).Scan(&row)
	if res.Error != nil {
		return false, nil, res.Error
	}
	return res.RowsAffected > 0, row.ClassID, nil
}

func (r *gormRepository) RemedialCandidates(ctx context.Context, scheduleID uuid.UUID, threshold *float64) ([]Participant, error) {
	rows := []Participant{}
	err := r.conn(ctx).Raw(`
		SELECT p.student_id, p.school_id, p.class_id
		FROM exam_participants p
		JOIN students s ON s.id = p.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		LEFT JOIN (
		    SELECT student_id, max(score_percent) AS best
		    FROM exam_attempts
		    WHERE schedule_id = ? AND status = 'submitted'
		    GROUP BY student_id
		) b ON b.student_id = p.student_id
		WHERE p.schedule_id = ?
		  AND p.status = 'eligible'
		  AND (b.best IS NULL
		       OR b.best < COALESCE(?::numeric, (SELECT passing_score FROM exam_schedules WHERE id = ?)))`,
		scheduleID, scheduleID, threshold, scheduleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Monitor(ctx context.Context, scheduleID uuid.UUID) ([]MonitorRow, error) {
	rows := []MonitorRow{}
	err := r.conn(ctx).Raw(`
		SELECT p.student_id, u.name, s.nis, c.name AS class_name, p.extra_time_minutes,
		       COALESCE(att.status, 'not_started') AS state,
		       att.id AS attempt_id, att.attempt_no, att.started_at, att.deadline_at, att.submitted_at,
		       (SELECT count(*) FROM answers a WHERE a.attempt_id = att.id AND a.answer IS NOT NULL) AS answered
		FROM exam_participants p
		JOIN students s ON s.id = p.student_id
		JOIN users u    ON u.id = s.user_id
		LEFT JOIN classes c ON c.id = p.class_id
		LEFT JOIN LATERAL (
		    SELECT a.id, a.status, a.attempt_no, a.started_at, a.deadline_at, a.submitted_at
		    FROM exam_attempts a
		    WHERE a.schedule_id = p.schedule_id AND a.student_id = p.student_id AND a.status <> 'voided'
		    ORDER BY a.attempt_no DESC
		    LIMIT 1
		) att ON true
		WHERE p.schedule_id = ? AND p.status = 'eligible'
		ORDER BY c.name, u.name`, scheduleID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Results(ctx context.Context, scheduleID uuid.UUID, policy string) ([]ResultRow, error) {
	order := "a.score_percent DESC NULLS LAST, a.attempt_no DESC" // best
	switch policy {
	case "latest":
		order = "a.attempt_no DESC"
	case "first":
		order = "a.attempt_no ASC"
	}
	rows := []ResultRow{}
	err := r.conn(ctx).Raw(`
		SELECT * FROM (
		    SELECT DISTINCT ON (a.student_id)
		           a.student_id, u.name, s.nis, c.name AS class_name, a.id AS attempt_id, a.attempt_no,
		           a.total_score, a.max_score, a.score_percent, a.grading_status, a.submitted_at
		    FROM exam_attempts a
		    JOIN students s ON s.id = a.student_id
		    JOIN users u    ON u.id = s.user_id
		    LEFT JOIN exam_participants p ON p.schedule_id = a.schedule_id AND p.student_id = a.student_id
		    LEFT JOIN classes c ON c.id = p.class_id
		    WHERE a.schedule_id = ? AND a.status = 'submitted'
		    ORDER BY a.student_id, `+order+`
		) r ORDER BY r.class_name, r.name`, scheduleID).Scan(&rows).Error
	return rows, err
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
