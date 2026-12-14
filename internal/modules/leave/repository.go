package leave

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

var (
	ErrNotFound = errors.New("izin tidak ditemukan")
	// ErrOverlap: tumpang tindih dengan izin aktif lain (EXCLUDE ex_lr_no_overlap, kode 23P01).
	ErrOverlap = errors.New("izin tumpang tindih")
)

type ListFilter struct {
	SchoolID  uuid.UUID
	StudentID *uuid.UUID
	Status    string
	ClassID   *uuid.UUID
	Search    string
	From, To  *date.Date
	Offset    int
	Limit     int
}

// Repository adalah satu-satunya pemakai GORM untuk leave_requests dan leave_request_files.
// students, users, classes, class_students, semesters, dan media_files hanya dibaca.
type Repository interface {
	StudentByUser(ctx context.Context, userID uuid.UUID) (*StudentRef, error)
	// AttachedMedia mengembalikan media yang sudah terlampir pada izin mana pun.
	AttachedMedia(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Create(ctx context.Context, r *Request, mediaIDs []uuid.UUID) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error)
	List(ctx context.Context, f ListFilter) ([]Row, int64, error)
	Files(ctx context.Context, leaveIDs []uuid.UUID) ([]FileRow, error)
	// Approve menjalankan query 9.2 (status pending → approved); nil bila sudah tidak pending.
	Approve(ctx context.Context, schoolID, id, admin uuid.UUID, note *string, at time.Time) (*Request, error)
	Reject(ctx context.Context, schoolID, id, admin uuid.UUID, note string, at time.Time) (bool, error)
	// Cancel mengubah status dari `from` menjadi cancelled; false bila status sudah berubah.
	Cancel(ctx context.Context, schoolID, id, by uuid.UUID, from string, note *string, at time.Time) (bool, error)
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

// conn memakai transaksi dari context bila ada (lihat database.Transactor).
func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

func (r *gormRepository) StudentByUser(ctx context.Context, userID uuid.UUID) (*StudentRef, error) {
	var s StudentRef
	res := r.conn(ctx).Raw(`SELECT id, school_id FROM students
		WHERE user_id = ? AND status = 'active' AND deleted_at IS NULL`, userID).Scan(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (r *gormRepository) AttachedMedia(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows := []struct{ MediaID uuid.UUID }{}
	if len(ids) == 0 {
		return nil, nil
	}
	err := r.conn(ctx).Raw(`SELECT media_id FROM leave_request_files WHERE media_id IN ?`, ids).Scan(&rows).Error
	out := make([]uuid.UUID, len(rows))
	for i, x := range rows {
		out[i] = x.MediaID
	}
	return out, err
}

func (r *gormRepository) Create(ctx context.Context, req *Request, mediaIDs []uuid.UUID) error {
	if req.ID == uuid.Nil {
		req.ID = uuid.New()
	}
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(req).Error; err != nil {
			return err
		}
		if len(mediaIDs) == 0 {
			return nil
		}
		files := make([]File, len(mediaIDs))
		for i, id := range mediaIDs {
			files[i] = File{LeaveRequestID: req.ID, MediaID: id, SchoolID: req.SchoolID}
		}
		return tx.Create(&files).Error
	})
	if database.IsExclusionViolation(err) {
		return ErrOverlap
	}
	return err
}

func (r *gormRepository) base(ctx context.Context) *gorm.DB {
	// Kelas siswa diambil dari semester yang memuat start_date (query 9.10).
	return r.conn(ctx).Table("leave_requests lr").
		Joins("JOIN students s ON s.id = lr.student_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Joins("LEFT JOIN semesters sm ON sm.school_id = lr.school_id AND lr.start_date BETWEEN sm.start_date AND sm.end_date").
		Joins("LEFT JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = sm.id").
		Joins("LEFT JOIN classes c ON c.id = cs.class_id").
		Joins("LEFT JOIN users du ON du.id = lr.decided_by").
		Joins("LEFT JOIN users cu ON cu.id = lr.cancelled_by")
}

const rowSelect = `lr.*, u.name AS student_name, s.nis, c.name AS class_name, du.name AS decider_name,
	cu.name AS canceller_name,
	(SELECT count(*) FROM leave_request_files f WHERE f.leave_request_id = lr.id) AS file_count`

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*Row, error) {
	var row Row
	res := r.base(ctx).Where("lr.id = ? AND lr.school_id = ?", id, schoolID).Select(rowSelect).Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]Row, int64, error) {
	q := r.base(ctx).Where("lr.school_id = ?", f.SchoolID)
	if f.StudentID != nil {
		q = q.Where("lr.student_id = ?", *f.StudentID)
	}
	if f.Status != "" {
		q = q.Where("lr.status = ?", f.Status)
	}
	if f.ClassID != nil {
		q = q.Where("cs.class_id = ?", *f.ClassID)
	}
	if f.Search != "" {
		q = q.Where("(u.name ILIKE ? OR s.nis ILIKE ?)", "%"+f.Search+"%", "%"+f.Search+"%")
	}
	if f.From != nil {
		q = q.Where("lr.end_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("lr.start_date <= ?", *f.To)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []Row{}
	if total == 0 {
		return rows, 0, nil
	}
	// Antrean pending: yang paling lama diajukan lebih dulu; selain itu terbaru dulu.
	order := "lr.submitted_at DESC"
	if f.Status == StatusPending {
		order = "lr.submitted_at"
	}
	err := q.Select(rowSelect).Order(order).Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Files(ctx context.Context, leaveIDs []uuid.UUID) ([]FileRow, error) {
	rows := []FileRow{}
	if len(leaveIDs) == 0 {
		return rows, nil
	}
	err := r.conn(ctx).Raw(`
		SELECT f.leave_request_id, f.media_id, m.original_name, m.mime_type, m.size_bytes
		FROM leave_request_files f JOIN media_files m ON m.id = f.media_id
		WHERE f.leave_request_id IN ? ORDER BY f.created_at, m.original_name`, leaveIDs).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Approve(ctx context.Context, schoolID, id, admin uuid.UUID, note *string, at time.Time) (*Request, error) {
	var rows []Request
	// Query 9.2; decided_at dari Clock (parameter).
	err := r.conn(ctx).Raw(`
		UPDATE leave_requests
		SET status = 'approved', decided_by = ?, decided_at = ?, decision_note = ?
		WHERE id = ? AND school_id = ? AND status = 'pending'
		RETURNING *`, admin, at, note, id, schoolID).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *gormRepository) Reject(ctx context.Context, schoolID, id, admin uuid.UUID, note string, at time.Time) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE leave_requests
		SET status = 'rejected', decided_by = ?, decided_at = ?, decision_note = ?
		WHERE id = ? AND school_id = ? AND status = 'pending'`, admin, at, note, id, schoolID)
	return res.RowsAffected > 0, res.Error
}

func (r *gormRepository) Cancel(ctx context.Context, schoolID, id, by uuid.UUID, from string, note *string, at time.Time) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE leave_requests
		SET status = 'cancelled', cancelled_by = ?, cancelled_at = ?, cancel_note = ?
		WHERE id = ? AND school_id = ? AND status = ?`, by, at, note, id, schoolID, from)
	return res.RowsAffected > 0, res.Error
}
