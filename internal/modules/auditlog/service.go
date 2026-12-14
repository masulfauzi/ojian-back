package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// displayTZ: tanggal filter from/to ditafsirkan dalam WIB (sama dengan daftar invoice platform).
const displayTZ = "Asia/Jakarta"

// Service membaca audit log. Penulisan dilakukan modul lain lewat audit.Recorder.
type Service struct {
	repo Repository
	loc  *time.Location
}

func NewService(repo Repository) *Service {
	loc, err := time.LoadLocation(displayTZ)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	return &Service{repo: repo, loc: loc}
}

// PlatformList: audit log semua sekolah dan aksi platform (hanya pengguna platform).
func (s *Service) PlatformList(ctx context.Context, actor identity.Identity, q Query) ([]LogResponse, pagination.Meta, error) {
	if !actor.IsPlatform() {
		return nil, pagination.Meta{}, apperror.Forbidden("Hanya pengguna platform yang dapat melihat audit log platform")
	}
	f, p, err := s.filter(q)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	f.SchoolID = q.SchoolID
	f.PlatformOnly = q.SchoolID == nil && q.Scope == ScopePlatform
	return s.list(ctx, f, p)
}

// SchoolList: audit log satu sekolah. Pengguna sekolah selalu sekolahnya sendiri; pengguna platform
// wajib menyebut school_id.
func (s *Service) SchoolList(ctx context.Context, actor identity.Identity, q Query) ([]LogResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	f, p, err := s.filter(q)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	f.SchoolID = &schoolID
	return s.list(ctx, f, p)
}

func (s *Service) list(ctx context.Context, f Filter, p pagination.Params) ([]LogResponse, pagination.Meta, error) {
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]LogResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toResponse(&rows[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) filter(q Query) (Filter, pagination.Params, error) {
	var fields []apperror.FieldError
	f := Filter{ActorUserID: q.ActorUserID, ImpersonatorID: q.ImpersonatorID,
		EntityType: strings.TrimSpace(q.EntityType), EntityID: strings.TrimSpace(q.EntityID),
		Action: strings.TrimSpace(q.Action), ActionPrefix: strings.TrimSpace(q.ActionPrefix)}
	if q.From != "" {
		d, err := date.Parse(q.From)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "from", Message: "format tanggal YYYY-MM-DD"})
		} else {
			from := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.loc)
			f.From = &from
		}
	}
	if q.To != "" {
		d, err := date.Parse(q.To)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "to", Message: "format tanggal YYYY-MM-DD"})
		} else {
			to := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.loc).AddDate(0, 0, 1)
			f.To = &to
		}
	}
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		fields = append(fields, apperror.FieldError{Field: "to", Message: "tidak boleh sebelum from"})
	}
	if q.Scope != "" && q.Scope != ScopePlatform {
		fields = append(fields, apperror.FieldError{Field: "scope", Message: "hanya platform"})
	}
	if len(fields) > 0 {
		return f, pagination.Params{}, apperror.Validation(fields)
	}
	p := pagination.New(q.Page, q.Limit)
	f.Offset, f.Limit = p.Offset(), p.Limit
	return f, p, nil
}

// Session dan SessionEnded dipakai modul auth dan guard (lewat adapter) untuk sesi impersonasi.
func (s *Service) Session(ctx context.Context, id uuid.UUID) (*Session, error) {
	return s.repo.Session(ctx, id)
}

func (s *Service) SessionEnded(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.repo.SessionEnded(ctx, id)
}

// IsNotFound memeriksa ErrNotFound (untuk adapter).
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

func toResponse(r *Row) LogResponse {
	changes := json.RawMessage(r.Changes)
	if len(changes) == 0 {
		changes = json.RawMessage("{}")
	}
	return LogResponse{ID: r.ID, SchoolID: r.SchoolID, SchoolName: r.SchoolName, ActorUserID: r.ActorUserID,
		ActorName: r.ActorName, ActorRole: r.ActorRole, ImpersonatorUserID: r.ImpersonatorUserID,
		ImpersonatorName: r.ImpersonatorName, Action: r.Action, EntityType: r.EntityType, EntityID: r.EntityID,
		Changes: changes, IP: r.IP, UserAgent: r.UserAgent, RequestID: r.RequestID, CreatedAt: r.CreatedAt}
}
