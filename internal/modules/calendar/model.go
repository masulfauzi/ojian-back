package calendar

import (
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Holiday adalah hari libur sekolah; libur satu hari ditulis dengan StartDate = EndDate.
type Holiday struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	SchoolID  uuid.UUID `gorm:"type:uuid"`
	Name      string
	StartDate date.Date `gorm:"type:date"`
	EndDate   date.Date `gorm:"type:date"`
	CreatedBy uuid.UUID `gorm:"type:uuid"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Holiday) TableName() string { return "school_holidays" }
