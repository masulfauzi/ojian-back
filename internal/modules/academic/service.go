package academic

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var yearNamePattern = regexp.MustCompile(`^[0-9]{4}/[0-9]{4}$`)

// Service berisi logika bisnis tahun pelajaran dan semester. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) ListYears(ctx context.Context, actor identity.Identity, q ListQuery) ([]YearResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	years, total, err := s.repo.ListYears(ctx, schoolID, p.Offset(), p.Limit)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items, err := s.withSemesters(ctx, years)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) GetYear(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*YearResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	y, err := s.repo.FindYear(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	items, err := s.withSemesters(ctx, []AcademicYear{*y})
	if err != nil {
		return nil, err
	}
	return &items[0], nil
}

// CreateYear membuat tahun pelajaran beserta dua semesternya dalam satu transaksi.
func (s *Service) CreateYear(ctx context.Context, actor identity.Identity, req CreateYearRequest) (*YearResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	y := &AcademicYear{SchoolID: schoolID}
	if err := s.applyYear(ctx, y, req.Name, req.StartDate, req.EndDate); err != nil {
		return nil, err
	}
	sems, err := buildSemesters(y, req.Semesters)
	if err != nil {
		return nil, err
	}
	if err := s.repo.CreateYear(ctx, y, sems); err != nil {
		return nil, mapRepoError(err)
	}
	res := toYearResponse(y, sems)
	return &res, nil
}

// UpdateYear mengubah nama dan rentang tahun. Rentang baru harus tetap memuat kedua semesternya.
func (s *Service) UpdateYear(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateYearRequest) (*YearResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	y, err := s.repo.FindYear(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.applyYear(ctx, y, req.Name, req.StartDate, req.EndDate); err != nil {
		return nil, err
	}
	sems, err := s.repo.SemestersOf(ctx, []uuid.UUID{y.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, sm := range sems {
		if sm.StartDate.Before(y.StartDate) || sm.EndDate.After(y.EndDate) {
			return nil, apperror.Validation([]apperror.FieldError{{
				Field:   "start_date",
				Message: "rentang tahun pelajaran harus memuat semester " + TermName(sm.Term),
			}})
		}
	}
	if err := s.repo.UpdateYear(ctx, y); err != nil {
		return nil, mapRepoError(err)
	}
	res := toYearResponse(y, sems)
	return &res, nil
}

// DeleteYear menghapus tahun beserta semesternya. Ditolak bila semesternya sedang aktif atau
// tahun pelajaran sudah dipakai kelas.
func (s *Service) DeleteYear(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	if _, err := s.repo.FindYear(ctx, schoolID, id); err != nil {
		return mapRepoError(err)
	}
	sems, err := s.repo.SemestersOf(ctx, []uuid.UUID{id})
	if err != nil {
		return apperror.Internal(err)
	}
	for _, sm := range sems {
		if sm.IsActive {
			return apperror.BadRequest("Tahun pelajaran yang semesternya sedang aktif tidak dapat dihapus")
		}
	}
	if err := s.repo.DeleteYear(ctx, schoolID, id); err != nil {
		if errors.Is(err, ErrInUse) {
			return apperror.Conflict("Tahun pelajaran sudah dipakai kelas atau keanggotaan siswa sehingga tidak dapat dihapus")
		}
		return mapRepoError(err)
	}
	return nil
}

func (s *Service) ListSemesters(ctx context.Context, actor identity.Identity, schoolParam, yearID *uuid.UUID) ([]SemesterResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sems, err := s.repo.ListSemesters(ctx, schoolID, yearID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	items := make([]SemesterResponse, 0, len(sems))
	for i := range sems {
		items = append(items, toSemesterResponse(&sems[i]))
	}
	return items, nil
}

func (s *Service) GetActiveSemester(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*ActiveSemesterResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sm, err := s.repo.ActiveSemester(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Belum ada semester aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	y, err := s.repo.FindYear(ctx, schoolID, sm.AcademicYearID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return &ActiveSemesterResponse{SemesterResponse: toSemesterResponse(sm), AcademicYearName: y.Name}, nil
}

// UpdateSemester mengubah tanggal semester; harus tetap di dalam rentang tahunnya dan tidak
// beririsan dengan semester lain.
func (s *Service) UpdateSemester(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateSemesterRequest) (*SemesterResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sm, err := s.repo.FindSemester(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	y, err := s.repo.FindYear(ctx, schoolID, sm.AcademicYearID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	start, end, err := parseRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	if start.Before(y.StartDate) || end.After(y.EndDate) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "start_date", Message: "semester harus berada di dalam rentang tahun pelajaran"}})
	}
	sm.StartDate, sm.EndDate = start, end
	if err := s.repo.UpdateSemesterDates(ctx, sm); err != nil {
		return nil, mapRepoError(err)
	}
	res := toSemesterResponse(sm)
	return &res, nil
}

// ActivateSemester menjadikan semester aktif (yang lama dinonaktifkan dalam transaksi yang sama).
func (s *Service) ActivateSemester(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*SemesterResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if err := s.Activate(ctx, schoolID, id); err != nil {
		return nil, err
	}
	sm, err := s.repo.FindSemester(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toSemesterResponse(sm)
	return &res, nil
}

// ---- dipakai modul lain lewat adapter (schoolID sudah ditentukan pemanggil) ----

// Semester mengembalikan ringkasan semester milik sekolah.
func (s *Service) Semester(ctx context.Context, schoolID, id uuid.UUID) (*SemesterRef, error) {
	sm, err := s.repo.FindSemester(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	ref := toRef(sm)
	return &ref, nil
}

// Active mengembalikan semester aktif sekolah, atau 404 bila belum ada.
func (s *Service) Active(ctx context.Context, schoolID uuid.UUID) (*SemesterRef, error) {
	sm, err := s.repo.ActiveSemester(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Belum ada semester aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	ref := toRef(sm)
	return &ref, nil
}

// YearExists memeriksa tahun pelajaran milik sekolah.
func (s *Service) YearExists(ctx context.Context, schoolID, id uuid.UUID) (bool, error) {
	_, err := s.repo.FindYear(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Activate mengaktifkan semester milik sekolah.
func (s *Service) Activate(ctx context.Context, schoolID, id uuid.UUID) error {
	if _, err := s.repo.FindSemester(ctx, schoolID, id); err != nil {
		return mapRepoError(err)
	}
	if err := s.repo.ActivateSemester(ctx, schoolID, id); err != nil {
		return mapRepoError(err)
	}
	return nil
}

// ---- helper ----

// applyYear memvalidasi nama (YYYY/YYYY+1), tanggal, dan keunikan nama, lalu mengisi entity.
func (s *Service) applyYear(ctx context.Context, y *AcademicYear, name, startStr, endStr string) error {
	name = strings.TrimSpace(name)
	if !validYearName(name) {
		return apperror.Validation([]apperror.FieldError{{Field: "name", Message: "format harus YYYY/YYYY dengan tahun kedua = tahun pertama + 1, misal 2026/2027"}})
	}
	start, end, err := parseRange(startStr, endStr)
	if err != nil {
		return err
	}
	if name != y.Name {
		exists, err := s.repo.YearNameExists(ctx, y.SchoolID, name, y.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			return apperror.Conflict("Tahun pelajaran " + name + " sudah ada")
		}
	}
	y.Name, y.StartDate, y.EndDate = name, start, end
	return nil
}

// buildSemesters memvalidasi tepat dua semester (Ganjil dan Genap), masing-masing di dalam
// rentang tahun, Ganjil sebelum Genap, dan tidak beririsan.
func buildSemesters(y *AcademicYear, inputs []SemesterInput) ([]Semester, error) {
	if len(inputs) != 2 {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "semesters", Message: "harus berisi tepat dua semester"}})
	}
	byTerm := map[int16]Semester{}
	for i, in := range inputs {
		field := "semesters[" + strconv.Itoa(i) + "]"
		if in.Term != TermGanjil && in.Term != TermGenap {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field + ".term", Message: "harus 1 (Ganjil) atau 2 (Genap)"}})
		}
		if _, dup := byTerm[in.Term]; dup {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field + ".term", Message: "semester Ganjil dan Genap masing-masing harus tepat satu"}})
		}
		start, end, err := parseRange(in.StartDate, in.EndDate)
		if err != nil {
			return nil, err
		}
		if start.Before(y.StartDate) || end.After(y.EndDate) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field, Message: "semester harus berada di dalam rentang tahun pelajaran"}})
		}
		byTerm[in.Term] = Semester{Term: in.Term, StartDate: start, EndDate: end}
	}
	ganjil, genap := byTerm[TermGanjil], byTerm[TermGenap]
	if !ganjil.EndDate.Before(genap.StartDate) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "semesters", Message: "semester Genap harus dimulai setelah semester Ganjil berakhir"}})
	}
	return []Semester{ganjil, genap}, nil
}

func parseRange(startStr, endStr string) (date.Date, date.Date, error) {
	start, err := date.Parse(startStr)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "start_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	end, err := date.Parse(endStr)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	if !end.After(start) {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "harus setelah tanggal mulai"}})
	}
	return start, end, nil
}

func validYearName(name string) bool {
	if !yearNamePattern.MatchString(name) {
		return false
	}
	first, _ := strconv.Atoi(name[:4])
	second, _ := strconv.Atoi(name[5:])
	return second == first+1
}

func (s *Service) withSemesters(ctx context.Context, years []AcademicYear) ([]YearResponse, error) {
	ids := make([]uuid.UUID, 0, len(years))
	for _, y := range years {
		ids = append(ids, y.ID)
	}
	sems, err := s.repo.SemestersOf(ctx, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	byYear := map[uuid.UUID][]Semester{}
	for _, sm := range sems {
		byYear[sm.AcademicYearID] = append(byYear[sm.AcademicYearID], sm)
	}
	items := make([]YearResponse, 0, len(years))
	for i := range years {
		items = append(items, toYearResponse(&years[i], byYear[years[i].ID]))
	}
	return items, nil
}

func mapRepoError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Tahun pelajaran atau semester tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Nama tahun pelajaran sudah digunakan")
	case errors.Is(err, ErrOverlap):
		return apperror.Conflict("Periode beririsan dengan tahun pelajaran atau semester lain")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Data masih dipakai sehingga tidak dapat dihapus")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data tidak memenuhi aturan tahun pelajaran/semester")
	default:
		return apperror.Internal(err)
	}
}
