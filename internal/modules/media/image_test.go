package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

var testLimits = ImageLimits{MaxPixels: 16_000_000, MaxDimension: 640, Quality: 65}

// exifSegment membuat segmen APP1 EXIF (TIFF big-endian) dengan Orientation dan IFD GPS.
func exifSegment(orientation uint16) []byte {
	var t bytes.Buffer
	be := binary.BigEndian
	t.WriteString("MM")
	_ = binary.Write(&t, be, uint16(42))
	_ = binary.Write(&t, be, uint32(8)) // offset IFD0
	// IFD0: 2 entri (Orientation, GPS pointer)
	_ = binary.Write(&t, be, uint16(2))
	_ = binary.Write(&t, be, [6]uint16{0x0112, 3, 0, 1, orientation, 0})
	gpsOffset := uint32(8 + 2 + 12*2 + 4)
	_ = binary.Write(&t, be, uint16(0x8825))
	_ = binary.Write(&t, be, uint16(4))
	_ = binary.Write(&t, be, uint32(1))
	_ = binary.Write(&t, be, gpsOffset)
	_ = binary.Write(&t, be, uint32(0)) // tidak ada IFD berikutnya
	// IFD GPS: GPSLatitudeRef = "S"
	_ = binary.Write(&t, be, uint16(1))
	_ = binary.Write(&t, be, uint16(0x0001))
	_ = binary.Write(&t, be, uint16(2))
	_ = binary.Write(&t, be, uint32(2))
	t.Write([]byte{'S', 0, 0, 0})
	_ = binary.Write(&t, be, uint32(0))

	payload := append([]byte("Exif\x00\x00"), t.Bytes()...)
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(payload)+2))
	return append(seg, payload...)
}

func jpegWithExif(t *testing.T, w, h int, orientation uint16) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}))
	raw := buf.Bytes()
	// sisipkan APP1 tepat setelah SOI
	out := append([]byte{}, raw[:2]...)
	out = append(out, exifSegment(orientation)...)
	return append(out, raw[2:]...)
}

func TestImagePipelineStripsExifAndAppliesOrientation(t *testing.T) {
	p := newImagePipeline(2)
	src := jpegWithExif(t, 40, 20, 6) // orientasi 6: putar 90 derajat searah jarum jam
	require.True(t, bytes.Contains(src, []byte("Exif")))

	out, err := p.Process(context.Background(), src, testLimits)
	require.NoError(t, err)
	assert.False(t, bytes.Contains(out.Data, []byte("Exif")), "EXIF (termasuk GPS) dibuang")
	assert.Equal(t, 20, out.Width, "orientasi EXIF diterapkan")
	assert.Equal(t, 40, out.Height)
	assert.Equal(t, sha256Hex(src), out.SHA256, "hash dari berkas asli")
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out.Data))
	require.NoError(t, err)
	assert.Equal(t, "jpeg", format)
	assert.Equal(t, 20, cfg.Width)
}

func TestImagePipelineResizeAndTransparency(t *testing.T) {
	p := newImagePipeline(1)
	big := image.NewNRGBA(image.Rect(0, 0, 1600, 800)) // seluruhnya transparan
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, big))
	out, err := p.Process(context.Background(), buf.Bytes(), testLimits)
	require.NoError(t, err)
	assert.Equal(t, 640, out.Width, "diperkecil ke sisi terpanjang 640")
	assert.Equal(t, 320, out.Height)
	img, err := jpeg.Decode(bytes.NewReader(out.Data))
	require.NoError(t, err)
	r, g, b, _ := img.At(10, 10).RGBA()
	assert.Greater(t, r>>8, uint32(245), "transparan menjadi latar putih")
	assert.Greater(t, g>>8, uint32(245))
	assert.Greater(t, b>>8, uint32(245))

	small := image.NewRGBA(image.Rect(0, 0, 100, 50))
	buf.Reset()
	require.NoError(t, png.Encode(&buf, small))
	out, err = p.Process(context.Background(), buf.Bytes(), testLimits)
	require.NoError(t, err)
	assert.Equal(t, 100, out.Width, "gambar kecil tidak diperbesar")
}

func TestImagePipelineRejects(t *testing.T) {
	p := newImagePipeline(1)
	var g bytes.Buffer
	require.NoError(t, gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 10, 10), []color.Color{color.Black}), nil))
	_, err := p.Process(context.Background(), g.Bytes(), testLimits)
	assert.True(t, apperror.HasCode(err, CodeUnsupportedType), "GIF ditolak")

	_, err = p.Process(context.Background(), []byte("<html><script>x</script></html>"), testLimits)
	assert.True(t, apperror.HasCode(err, CodeUnsupportedType), "berkas samaran ditolak")

	fake := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 600)...)
	_, err = p.Process(context.Background(), fake, testLimits)
	assert.True(t, apperror.HasCode(err, CodeInvalidImage), "header JPEG tanpa isi valid")

	var huge bytes.Buffer
	require.NoError(t, png.Encode(&huge, image.NewGray(image.Rect(0, 0, 5000, 4000))))
	_, err = p.Process(context.Background(), huge.Bytes(), testLimits)
	ae, ok := apperror.As(err)
	require.True(t, ok)
	assert.Equal(t, CodeInvalidImage, ae.Code, "melebihi batas piksel")
	assert.Equal(t, 422, ae.HTTPStatus())
}

func newAttendanceMedia(t *testing.T) (*Service, *fakeRepo, *fakeStorage, *clock.Fake) {
	t.Helper()
	repo := &fakeRepo{items: map[uuid.UUID]*MediaFile{}}
	st := &fakeStorage{objects: map[string][]byte{}}
	svc := NewService(repo, st, fakeUsage{}, time.Minute, 20<<20)
	clk := clock.NewFake(time.Date(2026, 10, 19, 0, 10, 0, 0, time.UTC))
	svc.ConfigureAttendance(AttendanceOptions{Clock: clk, SignedURLTTL: 5 * time.Minute, MaxSelfieBytes: 3 << 20,
		MaxProofBytes: 5 << 20, Selfie: testLimits, Concurrency: 2})
	return svc, repo, st, clk
}

func TestStoreSelfieAndDuplicate(t *testing.T) {
	svc, repo, st, clk := newAttendanceMedia(t)
	school, student, user := uuid.New(), uuid.New(), uuid.New()
	date := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	src := jpegWithExif(t, 40, 20, 1)
	in := SelfieInput{SchoolID: school, StudentID: student, UploadedBy: user, Date: date, Data: src,
		Size: int64(len(src)), ExpiresAt: clk.Now().Add(30 * 24 * time.Hour)}

	id, err := svc.StoreSelfie(context.Background(), in)
	require.NoError(t, err)
	m := repo.items[id]
	assert.Equal(t, PurposeSelfie, m.Purpose)
	assert.Contains(t, m.StorageKey, "selfie/"+school.String()+"/2026/10/"+student.String()+"-2026-10-19")
	assert.False(t, bytes.Contains(st.objects[m.StorageKey], []byte("Exif")))
	require.NotNil(t, m.ExpiresAt)

	_, err = svc.StoreSelfie(context.Background(), in)
	assert.True(t, apperror.HasCode(err, CodeSelfieDuplicate), "berkas yang sama ditolak")

	in.Size = 4 << 20
	_, err = svc.StoreSelfie(context.Background(), in)
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, 413, ae.HTTPStatus())

	clk.Advance(31 * 24 * time.Hour)
	n, err := svc.CleanupExpired(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Empty(t, st.objects, "objek kedaluwarsa dihapus")
}

func TestUploadLeaveProof(t *testing.T) {
	svc, repo, _, _ := newAttendanceMedia(t)
	school := uuid.New()
	student := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleStudent}

	pdf := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 100)...)
	res, err := svc.UploadLeaveProof(context.Background(), student, "surat dokter.pdf", int64(len(pdf)), pdf)
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", res.MimeType)
	assert.Equal(t, PurposeLeaveProof, repo.items[res.ID].Purpose)
	assert.Nil(t, repo.items[res.ID].ExpiresAt, "bukti izin tidak kedaluwarsa otomatis")

	img := jpegWithExif(t, 2000, 1000, 1)
	res, err = svc.UploadLeaveProof(context.Background(), student, "foto.jpg", int64(len(img)), img)
	require.NoError(t, err)
	assert.Equal(t, 1600, *res.Width, "bukti gambar dibatasi 1600 px")

	_, err = svc.UploadLeaveProof(context.Background(), student, "a.exe", 10, []byte("MZ\x90\x00binary"))
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, 415, ae.HTTPStatus())

	proofs, err := svc.LeaveProofs(context.Background(), school, student.UserID, []uuid.UUID{res.ID, uuid.New()})
	require.NoError(t, err)
	assert.Len(t, proofs, 1)
	other := uuid.New()
	proofs, _ = svc.LeaveProofs(context.Background(), school, other, []uuid.UUID{res.ID})
	assert.Empty(t, proofs, "bukti milik pengguna lain tidak dikembalikan")
}
