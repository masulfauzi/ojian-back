package media

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	PurposeQuestion   = "question"
	PurposeAnswer     = "answer"
	PurposeSelfie     = "selfie"
	PurposeLeaveProof = "leave_proof"
	// PurposeLearningDoc: berkas perangkat pembelajaran (modul learningdoc).
	PurposeLearningDoc = "learning_doc"
)

// MediaFile adalah entity GORM untuk tabel media_files. File-nya sendiri ada di penyimpanan
// objek (MinIO/S3) dengan kunci StorageKey.
type MediaFile struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID        uuid.UUID `gorm:"type:uuid"`
	Purpose         string
	StorageKey      string
	OriginalName    string
	MimeType        string
	SizeBytes       int64
	Width           *int
	Height          *int
	DurationSeconds *int
	UploadedBy      uuid.UUID `gorm:"type:uuid"`
	// SHA256 adalah hash berkas asli (sebelum diproses); dipakai mendeteksi selfie yang diunggah ulang.
	SHA256 *string `gorm:"column:sha256"`
	// ExpiresAt: berkas dihapus otomatis oleh job pembersihan setelah waktu ini (selfie).
	ExpiresAt *time.Time
	CreatedAt time.Time
	DeletedAt gorm.DeletedAt
}

func (MediaFile) TableName() string { return "media_files" }

// allowedTypes memetakan ekstensi ke tipe MIME yang disimpan dan hasil deteksi isi file yang
// diterima. SVG sengaja tidak didukung (bisa memuat skrip).
var allowedTypes = map[string]struct {
	mime     string
	detected []string
}{
	"png":  {"image/png", []string{"image/png"}},
	"jpg":  {"image/jpeg", []string{"image/jpeg"}},
	"jpeg": {"image/jpeg", []string{"image/jpeg"}},
	"gif":  {"image/gif", []string{"image/gif"}},
	"webp": {"image/webp", []string{"image/webp"}},
	"mp3":  {"audio/mpeg", []string{"audio/mpeg"}},
	"ogg":  {"audio/ogg", []string{"application/ogg", "audio/ogg"}},
	"wav":  {"audio/wav", []string{"audio/wave", "audio/wav", "audio/x-wav"}},
	"mp4":  {"video/mp4", []string{"video/mp4"}},
	"webm": {"video/webm", []string{"video/webm"}},
	"pdf":  {"application/pdf", []string{"application/pdf"}},
}
