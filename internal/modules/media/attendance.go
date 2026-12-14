package media

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// CodeSelfieDuplicate: berkas yang persis sama pernah diunggah oleh pengguna yang sama.
const CodeSelfieDuplicate apperror.Code = "SELFIE_DUPLICATE"

// orphanProofAge: bukti izin yang tidak dilampirkan ke pengajuan dibersihkan setelah ini.
const orphanProofAge = 24 * time.Hour

// proofMaxDimension: bukti izin hanya dibatasi sisi terpanjangnya (tetap terbaca).
const proofMaxDimension = 1600

// AttendanceOptions mengatur unggahan presensi (selfie) dan bukti izin.
type AttendanceOptions struct {
	Clock          clock.Clock
	SignedURLTTL   time.Duration
	MaxSelfieBytes int64
	MaxProofBytes  int64
	Selfie         ImageLimits
	Concurrency    int
}

// ConfigureAttendance mengaktifkan pipeline gambar untuk presensi. Dipanggil saat wiring.
func (s *Service) ConfigureAttendance(o AttendanceOptions) {
	s.att = o
	s.images = newImagePipeline(o.Concurrency)
	if o.Clock != nil {
		s.now = o.Clock.Now
	}
}

// SelfieInput adalah foto presensi yang belum diproses.
type SelfieInput struct {
	SchoolID   uuid.UUID
	StudentID  uuid.UUID
	UploadedBy uuid.UUID
	// Date adalah tanggal presensi (lokal sekolah), dipakai pada kunci penyimpanan.
	Date      time.Time
	Data      []byte
	Size      int64
	ExpiresAt time.Time
}

// StoreSelfie menjalankan pipeline selfie dan menyimpan hasilnya (tanpa EXIF, diperkecil).
func (s *Service) StoreSelfie(ctx context.Context, in SelfieInput) (uuid.UUID, error) {
	if in.Size > s.att.MaxSelfieBytes || int64(len(in.Data)) > s.att.MaxSelfieBytes {
		return uuid.Nil, tooLarge(s.att.MaxSelfieBytes)
	}
	img, err := s.images.Process(ctx, in.Data, s.att.Selfie)
	if err != nil {
		return uuid.Nil, err
	}
	dup, err := s.repo.HashExists(ctx, in.UploadedBy, img.SHA256)
	if err != nil {
		return uuid.Nil, apperror.Internal(err)
	}
	if dup {
		return uuid.Nil, apperror.Coded(CodeSelfieDuplicate, http.StatusUnprocessableEntity,
			"Foto yang sama pernah diunggah; ambil foto baru")
	}
	id := uuid.New()
	// Akhiran id mencegah bentrok kunci bila siswa presensi ulang di hari yang sama setelah
	// barisnya dihapus admin (storage_key unik).
	key := "selfie/" + in.SchoolID.String() + "/" + in.Date.Format("2006/01") + "/" +
		in.StudentID.String() + "-" + in.Date.Format("2006-01-02") + "-" + id.String()[:8] + ".jpg"
	expires := in.ExpiresAt
	m := &MediaFile{ID: id, SchoolID: in.SchoolID, Purpose: PurposeSelfie, StorageKey: key,
		OriginalName: in.Date.Format("2006-01-02") + ".jpg", MimeType: "image/jpeg", SizeBytes: int64(len(img.Data)),
		Width: &img.Width, Height: &img.Height, UploadedBy: in.UploadedBy, SHA256: &img.SHA256, ExpiresAt: &expires}
	if err := s.store(ctx, m, img.Data); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// UploadLeaveProof menyimpan bukti izin: gambar diproses ulang (metadata dibuang), PDF disimpan
// apa adanya. Bukti tidak diberi expires_at.
func (s *Service) UploadLeaveProof(ctx context.Context, actor identity.Identity, filename string, size int64, data []byte) (*MediaResponse, error) {
	if actor.SchoolID == nil {
		return nil, apperror.Forbidden("Bukti izin hanya dapat diunggah oleh pengguna sekolah")
	}
	if size > s.att.MaxProofBytes || int64(len(data)) > s.att.MaxProofBytes {
		return nil, tooLarge(s.att.MaxProofBytes)
	}
	if len(data) == 0 {
		return nil, apperror.BadRequest("Berkas kosong")
	}
	id := uuid.New()
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	m := &MediaFile{ID: id, SchoolID: *actor.SchoolID, Purpose: PurposeLeaveProof, UploadedBy: actor.UserID}
	sha := sha256Hex(data)
	m.SHA256 = &sha

	payload := data
	if detectType(data) == "application/pdf" {
		m.MimeType, m.OriginalName = "application/pdf", base+".pdf"
	} else {
		img, err := s.images.Process(ctx, data, ImageLimits{MaxPixels: s.att.Selfie.MaxPixels,
			MaxDimension: proofMaxDimension, Quality: 85})
		if apperror.HasCode(err, CodeUnsupportedType) {
			return nil, apperror.Coded(CodeUnsupportedType, http.StatusUnsupportedMediaType,
				"Jenis berkas tidak didukung. Gunakan JPEG, PNG, WebP, atau PDF")
		}
		if err != nil {
			return nil, err
		}
		payload = img.Data
		m.MimeType, m.OriginalName = "image/jpeg", base+".jpg"
		m.Width, m.Height = &img.Width, &img.Height
	}
	m.SizeBytes = int64(len(payload))
	ext := filepath.Ext(m.OriginalName)
	m.StorageKey = m.SchoolID.String() + "/" + PurposeLeaveProof + "/" + id.String() + ext
	if err := s.store(ctx, m, payload); err != nil {
		return nil, err
	}
	m.CreatedAt = s.now()
	url, expires, err := s.sign(ctx, m)
	if err != nil {
		return nil, err
	}
	res := toResponse(m, url, expires)
	return &res, nil
}

func (s *Service) store(ctx context.Context, m *MediaFile, data []byte) error {
	if err := s.storage.Put(ctx, m.StorageKey, bytes.NewReader(data), int64(len(data)), m.MimeType); err != nil {
		return apperror.Internal(err)
	}
	if err := s.repo.Create(ctx, m); err != nil {
		_ = s.storage.Remove(ctx, m.StorageKey)
		return apperror.Internal(err)
	}
	return nil
}

// SignedURL membuat URL bertanda tangan berumur pendek untuk media milik sekolah. Pemeriksaan hak
// akses dilakukan pemanggil. PDF dipaksa diunduh (tidak dirender inline).
func (s *Service) SignedURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error) {
	m, err := s.repo.Find(ctx, schoolID, mediaID)
	if err != nil {
		return "", time.Time{}, mapRepoError(err)
	}
	return s.sign(ctx, m)
}

func (s *Service) sign(ctx context.Context, m *MediaFile) (string, time.Time, error) {
	var (
		url string
		err error
	)
	if m.MimeType == "application/pdf" {
		url, err = s.storage.PresignDownload(ctx, m.StorageKey, s.att.SignedURLTTL, m.OriginalName)
	} else {
		url, err = s.storage.PresignGet(ctx, m.StorageKey, s.att.SignedURLTTL, m.OriginalName)
	}
	if err != nil {
		return "", time.Time{}, apperror.Internal(err)
	}
	return url, s.now().Add(s.att.SignedURLTTL), nil
}

// ProofInfo adalah ringkasan bukti izin untuk modul leave.
type ProofInfo struct {
	ID           uuid.UUID
	OriginalName string
	MimeType     string
	SizeBytes    int64
}

// LeaveProofs mengembalikan bukti izin aktif yang diunggah uploader di sekolah itu.
func (s *Service) LeaveProofs(ctx context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]ProofInfo, error) {
	rows, err := s.repo.LeaveProofs(ctx, schoolID, uploader, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]ProofInfo, 0, len(rows))
	for _, m := range rows {
		out = append(out, ProofInfo{ID: m.ID, OriginalName: m.OriginalName, MimeType: m.MimeType, SizeBytes: m.SizeBytes})
	}
	return out, nil
}

// CleanupExpired menghapus berkas yang masa simpannya lewat (job media:cleanup_expired).
func (s *Service) CleanupExpired(ctx context.Context) (int, error) {
	return s.repo.SweepExpired(ctx, s.now(), 1000, s.removeObject(ctx))
}

// CleanupOrphans menghapus bukti izin yang tidak pernah dilampirkan (job media:cleanup_orphans).
func (s *Service) CleanupOrphans(ctx context.Context) (int, error) {
	return s.repo.SweepOrphanProofs(ctx, s.now().Add(-orphanProofAge), 1000, s.removeObject(ctx))
}

func (s *Service) removeObject(ctx context.Context) func(MediaFile) error {
	return func(m MediaFile) error { return s.storage.Remove(ctx, m.StorageKey) }
}
