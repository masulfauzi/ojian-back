package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/jpeg" // registrasi decoder
	_ "image/png"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp" // hanya decode

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

// Kode error unggahan (lihat issue-presensi.md, tabel kode error).
const (
	CodeFileTooLarge    apperror.Code = "FILE_TOO_LARGE"
	CodeUnsupportedType apperror.Code = "UNSUPPORTED_FILE_TYPE"
	CodeInvalidImage    apperror.Code = "INVALID_IMAGE"
	CodeImageBusy       apperror.Code = "IMAGE_PROCESSING_BUSY"
)

// imageQueueWait adalah lama menunggu slot pemrosesan sebelum dibalas 503.
const imageQueueWait = 5 * time.Second

// ImageLimits mengatur pipeline gambar presensi dan bukti izin.
type ImageLimits struct {
	MaxPixels    int
	MaxDimension int
	Quality      int
}

// ProcessedImage adalah hasil pipeline: JPEG baru tanpa metadata dan hash berkas asli.
type ProcessedImage struct {
	Data          []byte
	Width, Height int
	SHA256        string
}

// imagePipeline memvalidasi, membuang EXIF, memperkecil, dan meng-encode ulang gambar. Jumlah
// pemrosesan serentak dibatasi semafor agar lonjakan unggahan tidak menghabiskan memori.
type imagePipeline struct {
	sem chan struct{}
}

func newImagePipeline(concurrency int) *imagePipeline {
	if concurrency < 1 {
		concurrency = 1
	}
	return &imagePipeline{sem: make(chan struct{}, concurrency)}
}

var imageTypes = []string{"image/jpeg", "image/png", "image/webp"}

// detectType menentukan jenis dari isi berkas (bukan Content-Type klien atau ekstensi).
func detectType(data []byte) string {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	t := strings.SplitN(http.DetectContentType(head), ";", 2)[0]
	if t == "application/pdf" && !bytes.HasPrefix(data, []byte("%PDF-")) {
		return "application/octet-stream"
	}
	return t
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func tooLarge(max int64) error {
	return apperror.Coded(CodeFileTooLarge, http.StatusRequestEntityTooLarge,
		"Ukuran berkas maksimal "+strconv.FormatInt(max/1024/1024, 10)+" MB")
}

// Process menjalankan pipeline untuk data yang sudah dibatasi ukurannya oleh pemanggil.
func (p *imagePipeline) Process(ctx context.Context, data []byte, lim ImageLimits) (*ProcessedImage, error) {
	kind := detectType(data)
	if !containsStr(imageTypes, kind) {
		return nil, apperror.Coded(CodeUnsupportedType, http.StatusUnsupportedMediaType,
			"Jenis berkas tidak didukung. Gunakan JPEG, PNG, atau WebP")
	}
	hash := sha256Hex(data)

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, apperror.Coded(CodeInvalidImage, http.StatusUnprocessableEntity, "Berkas bukan gambar yang valid")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > lim.MaxPixels {
		return nil, apperror.Coded(CodeInvalidImage, http.StatusUnprocessableEntity, "Resolusi gambar terlalu besar")
	}

	wait, cancel := context.WithTimeout(ctx, imageQueueWait)
	defer cancel()
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-wait.Done():
		return nil, apperror.Coded(CodeImageBusy, http.StatusServiceUnavailable, "Server sedang sibuk memproses gambar, coba lagi")
	}

	// AutoOrientation menerapkan orientasi EXIF sebelum metadata dibuang oleh encode ulang.
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil, apperror.Coded(CodeInvalidImage, http.StatusUnprocessableEntity, "Berkas bukan gambar yang valid")
	}
	b := img.Bounds()
	if b.Dx() > lim.MaxDimension || b.Dy() > lim.MaxDimension {
		img = imaging.Fit(img, lim.MaxDimension, lim.MaxDimension, imaging.Lanczos)
	}
	// Ratakan di atas latar putih: PNG/WebP transparan tidak menjadi hitam saat menjadi JPEG.
	flat := imaging.New(img.Bounds().Dx(), img.Bounds().Dy(), color.White)
	flat = imaging.Overlay(flat, img, image.Pt(0, 0), 1.0)

	var buf bytes.Buffer
	if err := imaging.Encode(&buf, flat, imaging.JPEG, imaging.JPEGQuality(lim.Quality)); err != nil {
		return nil, apperror.Internal(err)
	}
	return &ProcessedImage{Data: buf.Bytes(), Width: flat.Bounds().Dx(), Height: flat.Bounds().Dy(), SHA256: hash}, nil
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
