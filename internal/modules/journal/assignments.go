package journal

import (
	"context"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Sumber pilihan kelas & mapel jurnal.
const (
	OptionsAssignments = "assignments" // dari pembagian tugas mengajar (Administrasi aktif)
	OptionsFree        = "free"        // bebas isi (perilaku tanpa Administrasi)
)

// WarningOutsideAssignment adalah peringatan (tidak memblokir) untuk jurnal di luar tugas mengajar.
const WarningOutsideAssignment = "Kelas dan mapel ini tidak ada di pembagian tugas mengajar Anda pada semester ini"

// AssignedPair adalah satu kelas-mapel dari pembagian tugas mengajar guru.
type AssignedPair struct {
	ClassID      uuid.UUID
	ClassName    string
	SubjectID    uuid.UUID
	SubjectName  string
	HoursPerWeek int16
	Role         string
}

// AssignmentSource memberi tugas mengajar guru dari produk Administrasi (lewat adapter).
// ok=false bila Administrasi sekolah tidak aktif atau guru belum punya tugas mengajar pada semester
// itu; jurnal lalu berjalan bebas isi seperti biasa.
type AssignmentSource interface {
	TeacherAssignments(ctx context.Context, schoolID, teacherID, semesterID uuid.UUID) ([]AssignedPair, bool, error)
}

// UseAssignments memasang sumber tugas mengajar. Dipanggil saat perakitan di internal/app.
func (s *Service) UseAssignments(src AssignmentSource) { s.assignments = src }

type pairKey struct{ class, subject uuid.UUID }

// outsideChecker menandai jurnal di luar tugas mengajar; hasil per (guru, semester) disimpan
// selama satu permintaan.
type outsideChecker struct {
	s     *Service
	ctx   context.Context
	cache map[[2]uuid.UUID]map[pairKey]bool // nil map = tidak diperiksa
}

func (s *Service) outside(ctx context.Context) *outsideChecker {
	return &outsideChecker{s: s, ctx: ctx, cache: map[[2]uuid.UUID]map[pairKey]bool{}}
}

func (c *outsideChecker) check(schoolID, teacherID, semesterID, classID, subjectID uuid.UUID) (bool, error) {
	if c.s.assignments == nil {
		return false, nil
	}
	k := [2]uuid.UUID{teacherID, semesterID}
	pairs, done := c.cache[k]
	if !done {
		list, ok, err := c.s.assignments.TeacherAssignments(c.ctx, schoolID, teacherID, semesterID)
		if err != nil {
			return false, apperror.Internal(err)
		}
		if ok {
			pairs = map[pairKey]bool{}
			for _, p := range list {
				pairs[pairKey{p.ClassID, p.SubjectID}] = true
			}
		}
		c.cache[k] = pairs
	}
	if pairs == nil {
		return false, nil
	}
	return !pairs[pairKey{classID, subjectID}], nil
}

// flag mengisi outside_assignment dan warning pada respons jurnal.
func (c *outsideChecker) flag(res *JournalResponse, r *Row) error {
	out, err := c.check(r.SchoolID, r.TeacherID, r.SemesterID, r.ClassID, r.SubjectID)
	if err != nil {
		return err
	}
	if out {
		res.OutsideAssignment, res.Warning = true, WarningOutsideAssignment
	}
	return nil
}

// Options: pilihan kelas & mapel untuk form jurnal guru yang login. Bila Administrasi aktif dan
// guru punya tugas mengajar pada semester kerja, source=assignments dengan daftar kelas-mapelnya;
// selain itu source=free (frontend memakai daftar kelas dan mapel biasa). Tidak membatasi isian.
func (s *Service) Options(ctx context.Context, actor identity.Identity, semQuery, semHeader string) (*OptionsResponse, error) {
	schoolID, err := writer(actor)
	if err != nil {
		return nil, err
	}
	w, err := s.work(ctx, schoolID, semQuery, semHeader)
	if err != nil {
		return nil, err
	}
	res := &OptionsResponse{Semester: semesterRef(w.Semester), Source: OptionsFree, Items: []OptionItem{}}
	if s.assignments == nil {
		return res, nil
	}
	list, ok, err := s.assignments.TeacherAssignments(ctx, schoolID, actor.UserID, w.Semester.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return res, nil
	}
	res.Source = OptionsAssignments
	for _, p := range list {
		res.Items = append(res.Items, OptionItem{Class: Ref{ID: p.ClassID, Name: p.ClassName},
			Subject: Ref{ID: p.SubjectID, Name: p.SubjectName}, HoursPerWeek: p.HoursPerWeek, Role: p.Role})
	}
	return res, nil
}
