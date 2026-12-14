package media

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct{ items map[uuid.UUID]*MediaFile }

func (r *fakeRepo) Create(_ context.Context, m *MediaFile) error {
	cp := *m
	r.items[m.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*MediaFile, error) {
	m, ok := r.items[id]
	if !ok || m.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return m, nil
}

func (r *fakeRepo) ExistingIDs(_ context.Context, schoolID uuid.UUID, ids []uuid.UUID, _ string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if m, ok := r.items[id]; ok && m.SchoolID == schoolID {
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.items, id)
	return nil
}

func (r *fakeRepo) HashExists(_ context.Context, uploader uuid.UUID, sha string) (bool, error) {
	for _, m := range r.items {
		if m.UploadedBy == uploader && m.SHA256 != nil && *m.SHA256 == sha {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) LeaveProofs(_ context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]MediaFile, error) {
	out := []MediaFile{}
	for _, id := range ids {
		if m, ok := r.items[id]; ok && m.SchoolID == schoolID && m.UploadedBy == uploader && m.Purpose == PurposeLeaveProof {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (r *fakeRepo) SweepExpired(_ context.Context, now time.Time, _ int, remove func(MediaFile) error) (int, error) {
	n := 0
	for id, m := range r.items {
		if m.ExpiresAt != nil && m.ExpiresAt.Before(now) && remove(*m) == nil {
			delete(r.items, id)
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) SweepOrphanProofs(context.Context, time.Time, int, func(MediaFile) error) (int, error) {
	return 0, nil
}

type fakeStorage struct{ objects map[string][]byte }

func (s *fakeStorage) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, _ := io.ReadAll(r)
	s.objects[key] = b
	return nil
}

func (s *fakeStorage) PresignDownload(ctx context.Context, key string, ttl time.Duration, name string) (string, error) {
	return s.PresignGet(ctx, key, ttl, name)
}

func (s *fakeStorage) PresignGet(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return "https://storage.test/" + key + "?sig=x", nil
}

func (s *fakeStorage) Remove(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

type fakeUsage map[uuid.UUID]bool

func (f fakeUsage) MediaInUse(_ context.Context, id uuid.UUID) (bool, error) { return f[id], nil }

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30))))
	return buf.Bytes()
}

func TestUploadValidatesAndStores(t *testing.T) {
	repo, store, usage := &fakeRepo{items: map[uuid.UUID]*MediaFile{}}, &fakeStorage{objects: map[string][]byte{}}, fakeUsage{}
	svc := NewService(repo, store, usage, 15*time.Minute, 1024*1024)
	school := uuid.New()
	actor := identity.Identity{UserID: uuid.New(), SchoolID: &school}
	ctx := context.Background()

	res, err := svc.Upload(ctx, actor, UploadInput{Filename: "Diagram.PNG", Data: pngBytes(t)})
	require.NoError(t, err)
	assert.Equal(t, "image/png", res.MimeType)
	assert.Equal(t, 40, *res.Width)
	assert.Equal(t, 30, *res.Height)
	assert.Contains(t, res.URL, school.String()+"/question/")
	assert.Len(t, store.objects, 1)

	_, err = svc.Upload(ctx, actor, UploadInput{Filename: "gambar.svg", Data: []byte("<svg onload=alert(1)>")})
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "SVG ditolak")

	_, err = svc.Upload(ctx, actor, UploadInput{Filename: "palsu.png", Data: []byte("bukan gambar sama sekali")})
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "isi tidak cocok dengan ekstensi")

	_, err = svc.Upload(ctx, actor, UploadInput{Filename: "besar.png", Data: pngBytes(t), Size: 2 * 1024 * 1024})
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "terlalu besar")

	platform := identity.Identity{UserID: uuid.New()}
	_, err = svc.Upload(ctx, platform, UploadInput{SchoolID: &school, Filename: "a.png", Data: pngBytes(t)})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "akun platform tidak bisa mengunggah")

	// Media yang masih dipakai soal tidak bisa dihapus.
	usage[res.ID] = true
	err = svc.Delete(ctx, actor, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
	usage[res.ID] = false
	require.NoError(t, svc.Delete(ctx, actor, nil, res.ID))

	// Sekolah lain tidak bisa melihat media.
	other := uuid.New()
	_, err = svc.Get(ctx, identity.Identity{UserID: uuid.New(), SchoolID: &other}, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))
}
