package media

import (
	"time"

	"github.com/google/uuid"
)

// UploadInput adalah file yang diunggah (diisi handler dari multipart).
type UploadInput struct {
	SchoolID *uuid.UUID
	Filename string
	Size     int64
	Data     []byte
}

type MediaResponse struct {
	ID           uuid.UUID `json:"id" example:"3f1c2a4e-8b7d-4c1e-9a2f-6d5e4c3b2a10"`
	Purpose      string    `json:"purpose" example:"question"`
	OriginalName string    `json:"original_name" example:"diagram.png"`
	MimeType     string    `json:"mime_type" example:"image/png"`
	SizeBytes    int64     `json:"size_bytes" example:"20480"`
	Width        *int      `json:"width" example:"800"`
	Height       *int      `json:"height" example:"600"`
	// URL bertanda tangan berumur pendek untuk menampilkan/mengunduh file.
	URL          string    `json:"url" example:"http://localhost:9000/exam-media/...&X-Amz-Signature=..."`
	URLExpiresAt time.Time `json:"url_expires_at" example:"2025-01-15T08:15:00Z"`
	CreatedAt    time.Time `json:"created_at" example:"2025-01-15T08:00:00Z"`
}

func toResponse(m *MediaFile, url string, expires time.Time) MediaResponse {
	return MediaResponse{
		ID: m.ID, Purpose: m.Purpose, OriginalName: m.OriginalName, MimeType: m.MimeType, SizeBytes: m.SizeBytes,
		Width: m.Width, Height: m.Height, URL: url, URLExpiresAt: expires, CreatedAt: m.CreatedAt,
	}
}
