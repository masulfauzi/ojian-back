package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

// Batas panjang kolom (lihat migrasi 000051); nilai dari klien dipotong agar insert tidak gagal.
const (
	maxIP        = 64
	maxUserAgent = 500
	maxRequestID = 100
	maxEntityID  = 100
)

// Log adalah satu baris audit_logs.
type Log struct {
	ID                 uuid.UUID     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	SchoolID           *uuid.UUID    `gorm:"type:uuid"`
	ActorUserID        *uuid.UUID    `gorm:"type:uuid"`
	ActorRole          string
	ImpersonatorUserID *uuid.UUID    `gorm:"type:uuid"`
	Action             string
	EntityType         string
	EntityID           *string
	Changes            database.JSON `gorm:"type:jsonb"`
	IP                 *string
	UserAgent          *string
	RequestID          *string
	CreatedAt          time.Time `gorm:"default:now()"`
}

func (Log) TableName() string { return "audit_logs" }

// Store adalah Recorder berbasis GORM yang ikut transaksi di context (database.Conn).
type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

// Build menyusun baris audit dari entri dan Meta di context (dipisah agar mudah diuji).
func Build(ctx context.Context, e Entry) (*Log, error) {
	if e.Action == "" || e.EntityType == "" {
		return nil, errors.New("audit: action dan entity_type wajib diisi")
	}
	m, _ := MetaFrom(ctx)
	role := m.ActorRole
	switch {
	case m.ActorUserID == nil:
		role = RoleSystem
	case role == "":
		role = "unknown"
	}
	changes := []byte("{}")
	if e.Changes != nil {
		raw, err := json.Marshal(e.Changes)
		if err != nil {
			return nil, fmt.Errorf("audit: serialisasi changes: %w", err)
		}
		if string(raw) != "null" {
			changes = raw
		}
	}
	return &Log{
		SchoolID: e.SchoolID, ActorUserID: m.ActorUserID, ActorRole: role, ImpersonatorUserID: m.ImpersonatorID,
		Action: e.Action, EntityType: e.EntityType, EntityID: clip(e.EntityID, maxEntityID),
		Changes: database.JSON(changes), IP: clip(m.IP, maxIP), UserAgent: clip(m.UserAgent, maxUserAgent),
		RequestID: clip(m.RequestID, maxRequestID),
	}, nil
}

// Record menulis satu entri. Dipanggil di dalam transaksi perubahan agar keduanya atomik.
func (s *Store) Record(ctx context.Context, e Entry) error {
	row, err := Build(ctx, e)
	if err != nil {
		return err
	}
	if err := database.Conn(ctx, s.db).Create(row).Error; err != nil {
		return fmt.Errorf("audit: menyimpan %s: %w", e.Action, err)
	}
	return nil
}

// clip memotong string ke n rune; string kosong menjadi NULL.
func clip(s string, n int) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return &s
}
