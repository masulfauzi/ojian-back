package school

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// School adalah entity GORM untuk tabel schools.
type School struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
	Code           string
	NPSN           *string `gorm:"column:npsn"`
	Name           string
	EducationLevel string
	Ownership      *string
	Address        *string
	City           *string
	Province       *string
	PostalCode     *string
	Phone          *string
	Email          *string
	LogoURL        *string `gorm:"column:logo_url"`
	// Timezone menentukan tampilan waktu (Asia/Jakarta, Asia/Makassar, Asia/Jayapura).
	Timezone  string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt
}

func (School) TableName() string { return "schools" }
