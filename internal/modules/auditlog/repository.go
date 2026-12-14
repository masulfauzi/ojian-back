package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

// ErrNotFound dikembalikan bila data audit tidak ditemukan.
var ErrNotFound = errors.New("data audit tidak ditemukan")

// Aksi dan entitas sesi impersonasi (sama dengan middleware.AuditAction*).
const (
	entityImpersonation = "impersonation"
	actionImpStart      = "impersonation.start"
	actionImpStop       = "impersonation.stop"
)

// Filter adalah kriteria daftar audit log.
type Filter struct {
	SchoolID       *uuid.UUID
	PlatformOnly   bool // hanya aksi tanpa sekolah (school_id IS NULL)
	ActorUserID    *uuid.UUID
	ImpersonatorID *uuid.UUID
	EntityType     string
	EntityID       string
	Action         string
	ActionPrefix   string
	From, To       *time.Time // [From, To)
	Offset, Limit  int
}

// Row adalah satu baris audit beserta nama pelaku, penyamar, dan sekolah.
type Row struct {
	ID                 uuid.UUID
	SchoolID           *uuid.UUID
	SchoolName         *string
	ActorUserID        *uuid.UUID
	ActorName          *string
	ActorRole          string
	ImpersonatorUserID *uuid.UUID
	ImpersonatorName   *string
	Action             string
	EntityType         string
	EntityID           *string
	Changes            database.JSON
	IP                 *string
	UserAgent          *string
	RequestID          *string
	CreatedAt          time.Time
}

// Session adalah entri mulai sesi impersonasi.
type Session struct {
	ID             uuid.UUID
	SchoolID       uuid.UUID
	UserID         uuid.UUID
	ImpersonatorID uuid.UUID
	Ended          bool
}

type Repository interface {
	List(ctx context.Context, f Filter) ([]Row, int64, error)
	Session(ctx context.Context, id uuid.UUID) (*Session, error)
	SessionEnded(ctx context.Context, id uuid.UUID) (bool, error)
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

const listSelect = `a.id, a.school_id, sc.name AS school_name, a.actor_user_id, au.name AS actor_name, a.actor_role,
	a.impersonator_user_id, iu.name AS impersonator_name, a.action, a.entity_type, a.entity_id, a.changes,
	a.ip, a.user_agent, a.request_id, a.created_at`

func (r *gormRepository) List(ctx context.Context, f Filter) ([]Row, int64, error) {
	q := database.Conn(ctx, r.db).Table("audit_logs a").
		Joins("LEFT JOIN schools sc ON sc.id = a.school_id").
		Joins("LEFT JOIN users au ON au.id = a.actor_user_id").
		Joins("LEFT JOIN users iu ON iu.id = a.impersonator_user_id")
	switch {
	case f.SchoolID != nil:
		q = q.Where("a.school_id = ?", *f.SchoolID)
	case f.PlatformOnly:
		q = q.Where("a.school_id IS NULL")
	}
	if f.ActorUserID != nil {
		q = q.Where("a.actor_user_id = ?", *f.ActorUserID)
	}
	if f.ImpersonatorID != nil {
		q = q.Where("a.impersonator_user_id = ?", *f.ImpersonatorID)
	}
	if f.EntityType != "" {
		q = q.Where("a.entity_type = ?", f.EntityType)
	}
	if f.EntityID != "" {
		q = q.Where("a.entity_id = ?", f.EntityID)
	}
	if f.Action != "" {
		q = q.Where("a.action = ?", f.Action)
	}
	if f.ActionPrefix != "" {
		q = q.Where("a.action LIKE ?", likePrefix(f.ActionPrefix))
	}
	if f.From != nil {
		q = q.Where("a.created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("a.created_at < ?", *f.To)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []Row{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select(listSelect).Order("a.created_at DESC, a.id DESC").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) Session(ctx context.Context, id uuid.UUID) (*Session, error) {
	var row struct {
		SchoolID    *uuid.UUID
		ActorUserID *uuid.UUID
		Changes     database.JSON
	}
	res := database.Conn(ctx, r.db).Table("audit_logs").Select("school_id, actor_user_id, changes").
		Where("entity_type = ? AND entity_id = ? AND action = ?", entityImpersonation, id.String(), actionImpStart).
		Limit(1).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 || row.SchoolID == nil || row.ActorUserID == nil {
		return nil, ErrNotFound
	}
	var changes struct {
		UserID uuid.UUID `json:"user_id"`
	}
	if err := json.Unmarshal(row.Changes, &changes); err != nil {
		return nil, err
	}
	ended, err := r.SessionEnded(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Session{ID: id, SchoolID: *row.SchoolID, UserID: changes.UserID, ImpersonatorID: *row.ActorUserID,
		Ended: ended}, nil
}

func (r *gormRepository) SessionEnded(ctx context.Context, id uuid.UUID) (bool, error) {
	var ended bool
	err := database.Conn(ctx, r.db).Raw(`SELECT EXISTS (SELECT 1 FROM audit_logs
		WHERE entity_type = ? AND entity_id = ? AND action = ?)`, entityImpersonation, id.String(), actionImpStop).
		Row().Scan(&ended)
	return ended, err
}

// likePrefix meloloskan wildcard LIKE pada prefix aksi lalu menambahkan %.
func likePrefix(s string) string {
	out := make([]rune, 0, len(s)+1)
	for _, r := range s {
		if r == '%' || r == '_' || r == '\\' {
			out = append(out, '\\')
		}
		out = append(out, r)
	}
	return string(out) + "%"
}
