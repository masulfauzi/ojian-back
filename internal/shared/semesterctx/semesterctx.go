// Package semesterctx menentukan "semester kerja" sebuah permintaan tanpa menyimpan status di
// server: semester_id dari query (diutamakan) atau header X-Semester-ID, dan bila keduanya kosong
// dipakai semester aktif sekolah. Hanya membaca; data diambil lewat Reader milik modul pemakai.
package semesterctx

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Header adalah nama header alternatif untuk memilih semester.
const Header = "X-Semester-ID"

const (
	CodeNotFound apperror.Code = "SEMESTER_NOT_FOUND"
	CodeNoActive apperror.Code = "NO_ACTIVE_SEMESTER"
)

// Semester adalah semester kerja yang sudah dipastikan milik sekolah.
type Semester struct {
	ID             uuid.UUID
	AcademicYearID uuid.UUID
	AcademicYear   string // mis. 2026/2027
	Term           int16  // 1 Ganjil, 2 Genap
	StartDate      date.Date
	EndDate        date.Date
	IsActive       bool
}

// Reader membaca semester milik sekolah; nil (tanpa error) bila tidak ada.
type Reader interface {
	SemesterByID(ctx context.Context, schoolID, id uuid.UUID) (*Semester, error)
	ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*Semester, error)
}

// Resolve menentukan semester kerja dari query atau header.
func Resolve(ctx context.Context, r Reader, schoolID uuid.UUID, queryID, headerID string) (*Semester, error) {
	raw := strings.TrimSpace(queryID)
	if raw == "" {
		raw = strings.TrimSpace(headerID)
	}
	if raw == "" {
		s, err := r.ActiveSemester(ctx, schoolID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if s == nil {
			return nil, apperror.Coded(CodeNoActive, http.StatusConflict, "Sekolah belum memiliki semester aktif; pilih semester")
		}
		return s, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, notFound()
	}
	s, err := r.SemesterByID(ctx, schoolID, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if s == nil {
		return nil, notFound()
	}
	return s, nil
}

func notFound() error {
	return apperror.Coded(CodeNotFound, http.StatusNotFound, "Semester tidak ditemukan")
}

// Contains: tanggal berada dalam rentang semester (inklusif).
func (s *Semester) Contains(d date.Date) bool {
	return !d.Before(s.StartDate) && !d.After(s.EndDate)
}

// TermName mengembalikan Ganjil atau Genap.
func (s *Semester) TermName() string {
	if s.Term == 2 {
		return "Genap"
	}
	return "Ganjil"
}

// Label mis. "2026/2027 Ganjil".
func (s *Semester) Label() string { return s.AcademicYear + " " + s.TermName() }
