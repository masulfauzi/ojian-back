package subject

import (
	"time"

	"github.com/google/uuid"
)

// Subject adalah entity GORM untuk tabel subjects (mata pelajaran per sekolah).
type Subject struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID  uuid.UUID `gorm:"type:uuid"`
	Code      string
	Name      string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Subject) TableName() string { return "subjects" }
