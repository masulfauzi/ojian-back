package attempt

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

var (
	ErrNotFound = errors.New("pengerjaan tidak ditemukan")
	// ErrActiveExists: siswa sudah punya pengerjaan in_progress (index unik ux_ea_active).
	ErrActiveExists = errors.New("pengerjaan aktif sudah ada")
)

// idRow menampung satu kolom id; GORM tidak dapat memindai kolom tunggal langsung ke uuid.UUID.
type idRow struct {
	ID uuid.UUID
}

func ids(rows []idRow) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

type QueueFilter struct {
	SchoolID       uuid.UUID
	ScheduleID     *uuid.UUID
	ExamQuestionID *uuid.UUID
	Offset         int
	Limit          int
}

// Repository adalah satu-satunya pemakai GORM untuk tabel exam_attempts dan answers. Tabel jadwal,
// peserta, dan soal paket hanya dibaca lewat join (penulisan lewat modul pemiliknya).
type Repository interface {
	MyExams(ctx context.Context, studentID uuid.UUID) ([]MyExamRow, error)
	Participant(ctx context.Context, scheduleID, studentID uuid.UUID) (*ParticipantState, error)
	// LockParticipant mengunci baris peserta agar dua permintaan mulai tidak berebut (query 9.3).
	LockParticipant(ctx context.Context, scheduleID, studentID uuid.UUID) error
	ActiveAttempt(ctx context.Context, scheduleID, studentID uuid.UUID) (*Attempt, error)
	// Start membuat percobaan dengan deadline dari jam database; ErrNotFound bila syarat tidak
	// terpenuhi, ErrActiveExists bila sudah ada pengerjaan aktif.
	Start(ctx context.Context, scheduleID, studentID uuid.UUID, ip, userAgent *string) (*Attempt, error)
	// CreateAnswers membuat baris jawaban dengan urutan per siswa (pengacakan per bagian dan stimulus).
	CreateAnswers(ctx context.Context, attemptID, examID uuid.UUID, shuffle bool) error
	Find(ctx context.Context, id uuid.UUID) (*Attempt, error)
	Answers(ctx context.Context, attemptID uuid.UUID) ([]AnswerRow, error)
	FindAnswer(ctx context.Context, attemptID, examQuestionID uuid.UUID) (*AnswerRow, error)
	// SaveAnswer hanya berhasil bila pengerjaan in_progress dan belum lewat deadline + toleransi.
	SaveAnswer(ctx context.Context, attemptID, examQuestionID uuid.UUID, answer database.JSON, flagged *bool, tolerance time.Duration) (bool, error)
	Submit(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	// SweepTimeouts mengumpulkan pengerjaan yang lewat deadline + toleransi (query 9.4).
	SweepTimeouts(ctx context.Context, tolerance time.Duration, limit int) ([]uuid.UUID, error)
	PendingGrading(ctx context.Context, olderThan time.Duration, limit int) ([]uuid.UUID, error)
	SaveGrades(ctx context.Context, attemptID uuid.UUID, updates []GradeUpdate) error
	RefreshTotals(ctx context.Context, attemptID uuid.UUID) error
	Void(ctx context.Context, id, by uuid.UUID, reason string) (bool, error)
	RecalcDeadlines(ctx context.Context, scheduleID uuid.UUID, studentID *uuid.UUID) error

	ExamQuestion(ctx context.Context, schoolID, examQuestionID uuid.UUID) (*ExamQuestionRef, error)
	Queue(ctx context.Context, f QueueFilter) ([]QueueRow, int64, error)
	SetManualScore(ctx context.Context, attemptID, examQuestionID uuid.UUID, score float64, detail database.JSON, feedback *string, by uuid.UUID) error
	// RegradeTargets: attempt yang punya jawaban soal ini dan sudah dikumpulkan.
	RegradeTargets(ctx context.Context, examQuestionID uuid.UUID) ([]uuid.UUID, error)
	OptionDistribution(ctx context.Context, examQuestionID uuid.UUID, multiple bool) ([]OptionCount, error)
	ItemStats(ctx context.Context, examQuestionID uuid.UUID) (*ItemStats, error)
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

func (r *gormRepository) MyExams(ctx context.Context, studentID uuid.UUID) ([]MyExamRow, error) {
	rows := []MyExamRow{}
	err := r.conn(ctx).Raw(`
		SELECT es.id AS schedule_id, es.title, e.title AS exam_title, sub.name AS subject_name,
		       es.starts_at, es.ends_at, es.duration_minutes, es.token_enabled, es.max_attempts,
		       p.extra_attempts, sc.timezone,
		       (SELECT count(*) FROM exam_attempts a
		        WHERE a.schedule_id = es.id AND a.student_id = p.student_id AND a.status <> 'voided') AS attempts,
		       att.id AS attempt_id, att.status AS attempt_status
		FROM exam_participants p
		JOIN exam_schedules es ON es.id = p.schedule_id AND es.status = 'published'
		JOIN exams e           ON e.id = es.exam_id
		JOIN subjects sub      ON sub.id = e.subject_id
		JOIN schools sc        ON sc.id = es.school_id
		LEFT JOIN LATERAL (
		    SELECT a.id, a.status
		    FROM exam_attempts a
		    WHERE a.schedule_id = es.id AND a.student_id = p.student_id AND a.status <> 'voided'
		    ORDER BY a.attempt_no DESC
		    LIMIT 1
		) att ON true
		WHERE p.student_id = ?
		  AND p.status = 'eligible'
		  AND es.ends_at > now() - interval '7 days'
		ORDER BY es.starts_at`, studentID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Participant(ctx context.Context, scheduleID, studentID uuid.UUID) (*ParticipantState, error) {
	var p ParticipantState
	res := r.conn(ctx).Raw(`
		SELECT p.status, p.extra_attempts,
		       (SELECT count(*) FROM exam_attempts a
		        WHERE a.schedule_id = p.schedule_id AND a.student_id = p.student_id AND a.status <> 'voided') AS attempts
		FROM exam_participants p
		WHERE p.schedule_id = ? AND p.student_id = ?`, scheduleID, studentID).Scan(&p)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &p, nil
}

func (r *gormRepository) LockParticipant(ctx context.Context, scheduleID, studentID uuid.UUID) error {
	var n int
	return r.conn(ctx).Raw(`SELECT 1 FROM exam_participants WHERE schedule_id = ? AND student_id = ? FOR UPDATE`,
		scheduleID, studentID).Scan(&n).Error
}

func (r *gormRepository) ActiveAttempt(ctx context.Context, scheduleID, studentID uuid.UUID) (*Attempt, error) {
	var a Attempt
	res := r.conn(ctx).Where("schedule_id = ? AND student_id = ? AND status = ?", scheduleID, studentID, StatusInProgress).
		Limit(1).Find(&a)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &a, nil
}

func (r *gormRepository) Start(ctx context.Context, scheduleID, studentID uuid.UUID, ip, userAgent *string) (*Attempt, error) {
	var row idRow
	res := r.conn(ctx).Raw(`
		INSERT INTO exam_attempts
		    (school_id, schedule_id, student_id, attempt_no, started_at, deadline_at, max_score, ip_address, user_agent)
		SELECT es.school_id, es.id, p.student_id,
		       COALESCE((SELECT max(a.attempt_no) FROM exam_attempts a
		                 WHERE a.schedule_id = es.id AND a.student_id = p.student_id), 0) + 1,
		       now(),
		       CASE WHEN es.hard_deadline
		            THEN LEAST(now() + (es.duration_minutes + p.extra_time_minutes) * interval '1 minute',
		                       es.ends_at + p.extra_time_minutes * interval '1 minute')
		            ELSE now() + (es.duration_minutes + p.extra_time_minutes) * interval '1 minute'
		       END,
		       e.total_points,
		       ?::inet, ?
		FROM exam_schedules es
		JOIN exams e             ON e.id = es.exam_id
		JOIN exam_events ev      ON ev.id = es.exam_event_id AND ev.status = 'active'
		JOIN exam_participants p ON p.schedule_id = es.id AND p.student_id = ?
		WHERE es.id = ?
		  AND es.status = 'published'
		  AND p.status = 'eligible'
		  AND now() >= es.starts_at AND now() < es.ends_at
		  AND (SELECT count(*) FROM exam_attempts a
		       WHERE a.schedule_id = es.id AND a.student_id = p.student_id AND a.status <> 'voided')
		      < es.max_attempts + p.extra_attempts
		RETURNING id`, ip, userAgent, studentID, scheduleID).Scan(&row)
	if errors.Is(res.Error, gorm.ErrDuplicatedKey) {
		return nil, ErrActiveExists
	}
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return r.Find(ctx, row.ID)
}

func (r *gormRepository) CreateAnswers(ctx context.Context, attemptID, examID uuid.UUID, shuffle bool) error {
	return r.conn(ctx).Exec(`
		WITH q AS (
		    SELECT eq.id, eq.school_id, eq.points, eq.position, eq.section_no,
		           COALESCE(v.stimulus_id::text, eq.id::text) AS group_key
		    FROM exam_questions eq
		    JOIN question_versions v ON v.id = eq.question_version_id
		    WHERE eq.exam_id = ?
		),
		g AS (
		    SELECT section_no, group_key,
		           CASE WHEN ?::boolean THEN random() ELSE min(position)::double precision END AS sort_key
		    FROM q
		    GROUP BY section_no, group_key
		)
		INSERT INTO answers (attempt_id, exam_question_id, school_id, position, shuffle_seed, max_score)
		SELECT ?, q.id, q.school_id,
		       row_number() OVER (ORDER BY q.section_no, g.sort_key, q.position),
		       floor(random() * 2147483647)::int,
		       q.points
		FROM q
		JOIN g ON g.section_no = q.section_no AND g.group_key = q.group_key`, examID, shuffle, attemptID).Error
}

func (r *gormRepository) Find(ctx context.Context, id uuid.UUID) (*Attempt, error) {
	var a Attempt
	res := r.conn(ctx).Where("id = ?", id).Limit(1).Find(&a)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &a, nil
}

func (r *gormRepository) answersQuery(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("answers a").
		Joins("JOIN exam_questions eq ON eq.id = a.exam_question_id").
		Joins("JOIN questions q ON q.id = eq.question_id").
		Select("a.*, eq.question_id, eq.question_version_id, eq.section_no, q.type_code")
}

func (r *gormRepository) Answers(ctx context.Context, attemptID uuid.UUID) ([]AnswerRow, error) {
	rows := []AnswerRow{}
	err := r.answersQuery(ctx).Where("a.attempt_id = ?", attemptID).Order("a.position").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) FindAnswer(ctx context.Context, attemptID, examQuestionID uuid.UUID) (*AnswerRow, error) {
	var row AnswerRow
	res := r.answersQuery(ctx).Where("a.attempt_id = ? AND a.exam_question_id = ?", attemptID, examQuestionID).
		Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) SaveAnswer(ctx context.Context, attemptID, examQuestionID uuid.UUID, answer database.JSON, flagged *bool, tolerance time.Duration) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE answers
		SET answer = ?, answered_at = now(), is_flagged = COALESCE(?, is_flagged)
		WHERE attempt_id = ? AND exam_question_id = ?
		  AND EXISTS (SELECT 1 FROM exam_attempts a
		              WHERE a.id = ? AND a.status = 'in_progress'
		                AND now() <= a.deadline_at + ? * interval '1 second')`,
		answer, flagged, attemptID, examQuestionID, attemptID, int(tolerance.Seconds()))
	return res.RowsAffected > 0, res.Error
}

func (r *gormRepository) Submit(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE exam_attempts SET status = 'submitted', submitted_at = LEAST(now(), deadline_at), submit_reason = ?
		WHERE id = ? AND status = 'in_progress'`, reason, id)
	return res.RowsAffected > 0, res.Error
}

func (r *gormRepository) SweepTimeouts(ctx context.Context, tolerance time.Duration, limit int) ([]uuid.UUID, error) {
	rows := []idRow{}
	err := r.conn(ctx).Raw(`
		UPDATE exam_attempts SET status = 'submitted', submitted_at = deadline_at, submit_reason = 'timeout'
		WHERE id IN (
		    SELECT id FROM exam_attempts
		    WHERE status = 'in_progress' AND deadline_at + ? * interval '1 second' < now()
		    ORDER BY deadline_at
		    LIMIT ?
		    FOR UPDATE SKIP LOCKED
		)
		RETURNING id`, int(tolerance.Seconds()), limit).Scan(&rows).Error
	return ids(rows), err
}

func (r *gormRepository) PendingGrading(ctx context.Context, olderThan time.Duration, limit int) ([]uuid.UUID, error) {
	rows := []idRow{}
	err := r.conn(ctx).Model(&Attempt{}).Select("id").
		Where("status = ? AND grading_status = ? AND submitted_at < ?", StatusSubmitted, GradingPending, time.Now().Add(-olderThan)).
		Order("submitted_at").Limit(limit).Scan(&rows).Error
	return ids(rows), err
}

func (r *gormRepository) SaveGrades(ctx context.Context, attemptID uuid.UUID, updates []GradeUpdate) error {
	db := r.conn(ctx)
	for _, u := range updates {
		// Jawaban yang sudah dinilai guru tetap 'graded' (manual_score menimpa auto_score).
		err := db.Exec(`
			UPDATE answers
			SET grading_status = CASE WHEN grading_status = 'graded' THEN 'graded' ELSE ? END,
			    auto_score = ?, grading_detail = COALESCE(?, grading_detail),
			    graded_version_id = ?, graded_at = now()
			WHERE attempt_id = ? AND exam_question_id = ?`,
			u.Status, u.AutoScore, u.Detail, u.GradedVersionID, attemptID, u.ExamQuestionID).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *gormRepository) RefreshTotals(ctx context.Context, attemptID uuid.UUID) error {
	return r.conn(ctx).Exec(`
		UPDATE exam_attempts a
		SET total_score = COALESCE((SELECT sum(final_score) FROM answers WHERE attempt_id = a.id), 0),
		    grading_status = CASE
		        WHEN EXISTS (SELECT 1 FROM answers
		                     WHERE attempt_id = a.id AND grading_status IN ('pending', 'needs_review'))
		        THEN 'partial' ELSE 'complete' END
		WHERE a.id = ?`, attemptID).Error
}

func (r *gormRepository) Void(ctx context.Context, id, by uuid.UUID, reason string) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE exam_attempts SET status = 'voided', voided_by = ?, voided_at = now(), void_reason = ?
		WHERE id = ? AND status <> 'voided'`, by, reason, id)
	return res.RowsAffected > 0, res.Error
}

func (r *gormRepository) RecalcDeadlines(ctx context.Context, scheduleID uuid.UUID, studentID *uuid.UUID) error {
	q := `
		UPDATE exam_attempts a
		SET deadline_at = CASE WHEN es.hard_deadline
		        THEN LEAST(a.started_at + (es.duration_minutes + p.extra_time_minutes) * interval '1 minute',
		                   es.ends_at + p.extra_time_minutes * interval '1 minute')
		        ELSE a.started_at + (es.duration_minutes + p.extra_time_minutes) * interval '1 minute'
		    END
		FROM exam_schedules es, exam_participants p
		WHERE es.id = a.schedule_id AND p.schedule_id = a.schedule_id AND p.student_id = a.student_id
		  AND a.schedule_id = ? AND a.status = 'in_progress'`
	args := []any{scheduleID}
	if studentID != nil {
		q += ` AND a.student_id = ?`
		args = append(args, *studentID)
	}
	return r.conn(ctx).Exec(q, args...).Error
}

func (r *gormRepository) ExamQuestion(ctx context.Context, schoolID, examQuestionID uuid.UUID) (*ExamQuestionRef, error) {
	var row ExamQuestionRef
	res := r.conn(ctx).Raw(`
		SELECT eq.id, eq.school_id, eq.exam_id, eq.question_id, eq.question_version_id, q.type_code, eq.points
		FROM exam_questions eq
		JOIN questions q ON q.id = eq.question_id
		WHERE eq.id = ? AND eq.school_id = ?`, examQuestionID, schoolID).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) Queue(ctx context.Context, f QueueFilter) ([]QueueRow, int64, error) {
	q := r.conn(ctx).Table("answers a").
		Joins("JOIN exam_attempts att ON att.id = a.attempt_id AND att.status = 'submitted'").
		Joins("JOIN exam_schedules es ON es.id = att.schedule_id").
		Joins("JOIN exam_questions eq ON eq.id = a.exam_question_id").
		Joins("JOIN questions q ON q.id = eq.question_id").
		Joins("JOIN students s ON s.id = att.student_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("a.school_id = ? AND a.grading_status IN ?", f.SchoolID, []string{AnswerPending, AnswerNeedsReview})
	if f.ScheduleID != nil {
		q = q.Where("att.schedule_id = ?", *f.ScheduleID)
	}
	if f.ExamQuestionID != nil {
		q = q.Where("a.exam_question_id = ?", *f.ExamQuestionID)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []QueueRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(`a.attempt_id, a.exam_question_id, att.schedule_id, es.title AS schedule_title,
		u.name AS student_name, s.nis, a.position, q.type_code, eq.question_version_id, a.answer,
		a.grading_status, a.auto_score, a.max_score`).
		Order("es.starts_at, u.name, a.position").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) SetManualScore(ctx context.Context, attemptID, examQuestionID uuid.UUID, score float64, detail database.JSON, feedback *string, by uuid.UUID) error {
	res := r.conn(ctx).Exec(`
		UPDATE answers
		SET manual_score = ?, grading_status = 'graded', grading_detail = COALESCE(?, grading_detail),
		    feedback = ?, graded_by = ?, graded_at = now()
		WHERE attempt_id = ? AND exam_question_id = ?`,
		score, detail, feedback, by, attemptID, examQuestionID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) RegradeTargets(ctx context.Context, examQuestionID uuid.UUID) ([]uuid.UUID, error) {
	rows := []idRow{}
	err := r.conn(ctx).Table("answers a").Select("a.attempt_id AS id").
		Joins("JOIN exam_attempts att ON att.id = a.attempt_id").
		Where("a.exam_question_id = ? AND att.status = ?", examQuestionID, StatusSubmitted).
		Scan(&rows).Error
	return ids(rows), err
}

func (r *gormRepository) OptionDistribution(ctx context.Context, examQuestionID uuid.UUID, multiple bool) ([]OptionCount, error) {
	rows := []OptionCount{}
	q := `
		SELECT a.answer->>'selected' AS option_id, count(*) AS total
		FROM answers a
		JOIN exam_attempts att ON att.id = a.attempt_id AND att.status = 'submitted'
		WHERE a.exam_question_id = ? AND a.answer IS NOT NULL AND a.answer->>'selected' IS NOT NULL
		GROUP BY 1
		ORDER BY total DESC, 1`
	if multiple {
		q = `
		SELECT o.option_id, count(*) AS total
		FROM answers a
		JOIN exam_attempts att ON att.id = a.attempt_id AND att.status = 'submitted'
		CROSS JOIN LATERAL jsonb_array_elements_text(a.answer->'selected') AS o(option_id)
		WHERE a.exam_question_id = ? AND jsonb_typeof(a.answer->'selected') = 'array'
		GROUP BY o.option_id
		ORDER BY total DESC, 1`
	}
	err := r.conn(ctx).Raw(q, examQuestionID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ItemStats(ctx context.Context, examQuestionID uuid.UUID) (*ItemStats, error) {
	var s ItemStats
	err := r.conn(ctx).Raw(`
		SELECT count(*) AS total,
		       count(*) FILTER (WHERE a.answer IS NULL) AS unanswered,
		       round(avg(a.final_score / NULLIF(a.max_score, 0)), 4) AS difficulty_index
		FROM answers a
		JOIN exam_attempts att ON att.id = a.attempt_id AND att.status = 'submitted'
		WHERE a.exam_question_id = ?`, examQuestionID).Scan(&s).Error
	return &s, err
}
