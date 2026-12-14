package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // registrasi decoder untuk image.DecodeConfig
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Storage adalah penyimpanan objek privat (diimplementasikan internal/storage.MinIO).
type Storage interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error)
	PresignDownload(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error)
	Remove(ctx context.Context, key string) error
}

// UsageChecker memeriksa apakah media masih dipakai versi soal (modul question).
type UsageChecker interface {
	MediaInUse(ctx context.Context, mediaID uuid.UUID) (bool, error)
}

// Service berisi logika unggah dan akses media. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo     Repository
	storage  Storage
	usage    UsageChecker
	urlTTL   time.Duration
	maxBytes int64
	now      func() time.Time
	// att dan images diisi ConfigureAttendance (presensi selfie dan bukti izin).
	att    AttendanceOptions
	images *imagePipeline
}

func NewService(repo Repository, storage Storage, usage UsageChecker, urlTTL time.Duration, maxBytes int64) *Service {
	return &Service{repo: repo, storage: storage, usage: usage, urlTTL: urlTTL, maxBytes: maxBytes, now: time.Now,
		images: newImagePipeline(1)}
}

// Upload menyimpan file soal. Tipe divalidasi dari ekstensi dan isi file (bukan dari klien).
func (s *Service) Upload(ctx context.Context, actor identity.Identity, in UploadInput) (*MediaResponse, error) {
	schoolID, err := actor.SchoolScope(in.SchoolID)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		// uploaded_by memakai FK (user, sekolah); akun platform tidak terikat sekolah.
		return nil, apperror.Forbidden("Media hanya dapat diunggah oleh pengguna sekolah")
	}
	if in.Size > s.maxBytes || int64(len(in.Data)) > s.maxBytes {
		return nil, apperror.BadRequest("Ukuran file maksimal " + strconv.FormatInt(s.maxBytes/1024/1024, 10) + " MB")
	}
	if len(in.Data) == 0 {
		return nil, apperror.BadRequest("File kosong")
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in.Filename)), ".")
	kind, ok := allowedTypes[ext]
	if !ok {
		return nil, apperror.BadRequest("Jenis file tidak didukung. Gunakan png, jpg, gif, webp, mp3, ogg, wav, mp4, webm, atau pdf")
	}
	detected := strings.SplitN(http.DetectContentType(in.Data), ";", 2)[0]
	if !slices.Contains(kind.detected, detected) {
		return nil, apperror.BadRequest("Isi file tidak sesuai dengan ekstensi ." + ext)
	}

	m := &MediaFile{
		ID: uuid.New(), SchoolID: schoolID, Purpose: PurposeQuestion, OriginalName: filepath.Base(in.Filename),
		MimeType: kind.mime, SizeBytes: int64(len(in.Data)), UploadedBy: actor.UserID,
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(in.Data)); err == nil {
		m.Width, m.Height = &cfg.Width, &cfg.Height
	}
	m.StorageKey = schoolID.String() + "/" + PurposeQuestion + "/" + m.ID.String() + "." + ext

	if err := s.storage.Put(ctx, m.StorageKey, bytes.NewReader(in.Data), m.SizeBytes, m.MimeType); err != nil {
		return nil, apperror.Internal(err)
	}
	if err := s.repo.Create(ctx, m); err != nil {
		_ = s.storage.Remove(ctx, m.StorageKey)
		return nil, apperror.Internal(err)
	}
	return s.withURL(ctx, m)
}

// Get mengembalikan metadata media beserta URL bertanda tangan berumur pendek.
func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*MediaResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.withURL(ctx, m)
}

// Delete melakukan soft delete; media yang masih dipakai versi soal ditolak (aturan 13).
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	if _, err := s.repo.Find(ctx, schoolID, id); err != nil {
		return mapRepoError(err)
	}
	used, err := s.usage.MediaInUse(ctx, id)
	if err != nil {
		return apperror.Internal(err)
	}
	if used {
		return apperror.Conflict("Media masih dipakai soal sehingga tidak dapat dihapus")
	}
	return mapRepoError(s.repo.Delete(ctx, schoolID, id))
}

// ExistingIDs dipakai modul question untuk memvalidasi media yang direferensikan soal.
func (s *Service) ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.ExistingIDs(ctx, schoolID, ids, PurposeQuestion)
}

func (s *Service) withURL(ctx context.Context, m *MediaFile) (*MediaResponse, error) {
	url, err := s.storage.PresignGet(ctx, m.StorageKey, s.urlTTL, m.OriginalName)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toResponse(m, url, s.now().Add(s.urlTTL))
	return &res, nil
}

func mapRepoError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Media tidak ditemukan")
	default:
		return apperror.Internal(err)
	}
}
