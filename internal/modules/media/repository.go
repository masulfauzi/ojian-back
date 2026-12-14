package media

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
)

var ErrNotFound = errors.New("media tidak ditemukan")

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel media_files.
type Repository interface {
	Create(ctx context.Context, m *MediaFile) error
	Find(ctx context.Context, schoolID, id uuid.UUID) (*MediaFile, error)
	// ExistingIDs mengembalikan ID media aktif milik sekolah dengan purpose tertentu.
	ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, purpose string) ([]uuid.UUID, error)
	Delete(ctx context.Context, schoolID, id uuid.UUID) error
	// HashExists: pengguna pernah mengunggah berkas dengan hash yang sama (deteksi selfie ulang).
	HashExists(ctx context.Context, uploader uuid.UUID, sha string) (bool, error)
	// LeaveProofs mengembalikan bukti izin aktif milik sekolah yang diunggah uploader.
	LeaveProofs(ctx context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]MediaFile, error)
	// SweepExpired mengunci berkas yang expires_at-nya lewat (query 9.11, SKIP LOCKED), memanggil
	// remove untuk menghapus objeknya, lalu mengisi deleted_at bagi yang berhasil, dalam satu transaksi.
	SweepExpired(ctx context.Context, now time.Time, limit int, remove func(MediaFile) error) (int, error)
	// SweepOrphanProofs seperti SweepExpired untuk bukti izin yang tidak pernah dilampirkan.
	SweepOrphanProofs(ctx context.Context, before time.Time, limit int, remove func(MediaFile) error) (int, error)
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

func (r *gormRepository) Create(ctx context.Context, m *MediaFile) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return r.conn(ctx).Create(m).Error
}

func (r *gormRepository) Find(ctx context.Context, schoolID, id uuid.UUID) (*MediaFile, error) {
	var m MediaFile
	err := r.conn(ctx).First(&m, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &m, err
}

func (r *gormRepository) ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, purpose string) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	if len(ids) == 0 {
		return out, nil
	}
	err := r.conn(ctx).Model(&MediaFile{}).
		Where("school_id = ? AND purpose = ? AND id IN ?", schoolID, purpose, ids).
		Pluck("id", &out).Error
	return out, err
}

// Delete melakukan soft delete; objek di penyimpanan dibiarkan untuk pembersihan berkala.
func (r *gormRepository) Delete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&MediaFile{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) HashExists(ctx context.Context, uploader uuid.UUID, sha string) (bool, error) {
	var n int64
	err := r.conn(ctx).Unscoped().Model(&MediaFile{}).Where("uploaded_by = ? AND sha256 = ?", uploader, sha).
		Limit(1).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) LeaveProofs(ctx context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]MediaFile, error) {
	out := []MediaFile{}
	if len(ids) == 0 {
		return out, nil
	}
	err := r.conn(ctx).Where("school_id = ? AND uploaded_by = ? AND purpose = ? AND id IN ?",
		schoolID, uploader, PurposeLeaveProof, ids).Find(&out).Error
	return out, err
}

func (r *gormRepository) sweep(ctx context.Context, query string, arg time.Time, limit int, remove func(MediaFile) error) (int, error) {
	done := 0
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		rows := []MediaFile{}
		if err := tx.Raw(query, arg, limit).Scan(&rows).Error; err != nil {
			return err
		}
		ok := make([]uuid.UUID, 0, len(rows))
		for _, m := range rows {
			if err := remove(m); err != nil {
				continue // dicoba lagi pada putaran berikutnya
			}
			ok = append(ok, m.ID)
		}
		if len(ok) == 0 {
			return nil
		}
		done = len(ok)
		return tx.Exec("UPDATE media_files SET deleted_at = now() WHERE id IN ?", ok).Error
	})
	return done, err
}

func (r *gormRepository) SweepExpired(ctx context.Context, now time.Time, limit int, remove func(MediaFile) error) (int, error) {
	return r.sweep(ctx, `
		SELECT id, school_id, storage_key
		FROM media_files
		WHERE expires_at IS NOT NULL AND expires_at < ? AND deleted_at IS NULL
		ORDER BY expires_at
		LIMIT ?
		FOR UPDATE SKIP LOCKED`, now, limit, remove)
}

func (r *gormRepository) SweepOrphanProofs(ctx context.Context, before time.Time, limit int, remove func(MediaFile) error) (int, error) {
	// leave_request_files hanya dibaca (milik modul leave).
	return r.sweep(ctx, `
		SELECT m.id, m.school_id, m.storage_key
		FROM media_files m
		WHERE m.purpose = 'leave_proof' AND m.deleted_at IS NULL AND m.created_at < ?
		  AND NOT EXISTS (SELECT 1 FROM leave_request_files f WHERE f.media_id = m.id)
		ORDER BY m.created_at
		LIMIT ?
		FOR UPDATE OF m SKIP LOCKED`, before, limit, remove)
}
