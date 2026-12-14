package calendar

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// maxHolidaySpan mengikuti constraint sh_dates_check (end_date - start_date <= 366).
const maxHolidaySpan = 366

// Service berisi logika hari libur. Hari sekolah dihitung fungsi SQL school_days(); menambah atau
// mengubah libur tidak menghapus baris presensi yang sudah ada (aturan 11).
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]HolidayResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	f := ListFilter{SchoolID: schoolID}
	for field, raw := range map[string]string{"from": q.From, "to": q.To} {
		if raw == "" {
			continue
		}
		d, err := date.Parse(raw)
		if err != nil {
			return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: field, Message: "format tanggal harus YYYY-MM-DD"}})
		}
		if field == "from" {
			f.From = &d
		} else {
			f.To = &d
		}
	}
	p := pagination.New(q.Page, q.Limit)
	f.Offset, f.Limit = p.Offset(), p.Limit
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]HolidayResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toResponse(&rows[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*HolidayResponse, error) {
	h, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	res := toResponse(h)
	return &res, nil
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req HolidayRequest) (*HolidayResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Hari libur hanya dapat dibuat oleh pengguna sekolah")
	}
	h := &Holiday{SchoolID: schoolID, CreatedBy: actor.UserID}
	if err := apply(h, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, h); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &schoolID, h.ID)
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req HolidayRequest) (*HolidayResponse, error) {
	h, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := apply(h, req); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, h); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &h.SchoolID, id)
}

func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	h, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return err
	}
	return mapRepoError(s.repo.Delete(ctx, h.SchoolID, id))
}

func (s *Service) find(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*Holiday, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	h, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return h, nil
}

func apply(h *Holiday, req HolidayRequest) error {
	start, err := date.Parse(req.StartDate)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "start_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	end, err := date.Parse(req.EndDate)
	if err != nil {
		return apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	if end.Before(start) {
		return apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "tidak boleh sebelum tanggal mulai"}})
	}
	if end.Sub(start.Time).Hours()/24 > maxHolidaySpan {
		return apperror.Validation([]apperror.FieldError{{Field: "end_date", Message: "rentang libur maksimal 367 hari"}})
	}
	h.Name, h.StartDate, h.EndDate = strings.TrimSpace(req.Name), start, end
	return nil
}

func mapRepoError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Hari libur tidak ditemukan")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data hari libur tidak valid")
	default:
		return apperror.Internal(err)
	}
}
