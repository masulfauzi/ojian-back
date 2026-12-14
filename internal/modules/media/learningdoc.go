package media

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

// LearningDocInput adalah berkas perangkat pembelajaran yang sudah divalidasi modul learningdoc
// (jenis dan ukuran). Berkas disimpan apa adanya.
type LearningDocInput struct {
	SchoolID   uuid.UUID
	UploadedBy uuid.UUID
	Filename   string
	MimeType   string
	Data       []byte
}

// StoreLearningDoc menyimpan berkas perangkat pembelajaran dan mengembalikan ID media.
func (s *Service) StoreLearningDoc(ctx context.Context, in LearningDocInput) (uuid.UUID, error) {
	if len(in.Data) == 0 {
		return uuid.Nil, apperror.BadRequest("Berkas kosong")
	}
	id := uuid.New()
	ext := strings.ToLower(filepath.Ext(in.Filename))
	sha := sha256Hex(in.Data)
	m := &MediaFile{ID: id, SchoolID: in.SchoolID, Purpose: PurposeLearningDoc, OriginalName: filepath.Base(in.Filename),
		MimeType: in.MimeType, SizeBytes: int64(len(in.Data)), UploadedBy: in.UploadedBy, SHA256: &sha,
		StorageKey: in.SchoolID.String() + "/" + PurposeLearningDoc + "/" + id.String() + ext}
	if err := s.store(ctx, m, in.Data); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// DiscardLearningDoc menandai berkas perangkat terhapus (soft delete); objeknya dibiarkan untuk
// pembersihan berkala. Dipanggil setelah tautan berkas ke pengumpulan dihapus.
func (s *Service) DiscardLearningDoc(ctx context.Context, schoolID, id uuid.UUID) error {
	return mapRepoError(s.repo.Delete(ctx, schoolID, id))
}

// DownloadURL membuat URL unduhan bertanda tangan (selalu attachment) untuk media milik sekolah.
// Pemeriksaan hak akses dilakukan pemanggil.
func (s *Service) DownloadURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error) {
	m, err := s.repo.Find(ctx, schoolID, mediaID)
	if err != nil {
		return "", time.Time{}, mapRepoError(err)
	}
	url, err := s.storage.PresignDownload(ctx, m.StorageKey, s.urlTTL, m.OriginalName)
	if err != nil {
		return "", time.Time{}, apperror.Internal(err)
	}
	return url, s.now().Add(s.urlTTL), nil
}
