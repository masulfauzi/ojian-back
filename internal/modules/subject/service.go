package subject

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// Service berisi logika bisnis mata pelajaran. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]SubjectResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	items, total, err := s.repo.List(ctx, ListFilter{SchoolID: schoolID, Search: strings.TrimSpace(q.Search),
		IsActive: q.IsActive, Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]SubjectResponse, 0, len(items))
	for i := range items {
		out = append(out, toResponse(&items[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*SubjectResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sub, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sub)
	return &res, nil
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateSubjectRequest) (*SubjectResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	sub := &Subject{SchoolID: schoolID, IsActive: true}
	if err := s.apply(ctx, sub, req.Code, req.Name); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, sub); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sub)
	return &res, nil
}

func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateSubjectRequest) (*SubjectResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sub, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.apply(ctx, sub, req.Code, req.Name); err != nil {
		return nil, err
	}
	sub.IsActive = *req.IsActive
	if err := s.repo.Update(ctx, sub); err != nil {
		return nil, mapRepoError(err)
	}
	res := toResponse(sub)
	return &res, nil
}

// Delete menghapus permanen; mata pelajaran yang sudah dipakai soal ditolak (aturan 16).
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	return mapRepoError(s.repo.Delete(ctx, schoolID, id))
}

// IsUsable dipakai modul question: mapel ada di sekolah dan aktif.
func (s *Service) IsUsable(ctx context.Context, schoolID, id uuid.UUID) (bool, error) {
	sub, err := s.repo.Find(ctx, schoolID, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return sub.IsActive, nil
}

func (s *Service) apply(ctx context.Context, sub *Subject, code, name string) error {
	code, name = strings.TrimSpace(code), strings.TrimSpace(name)
	for column, value := range map[string]string{"code": code, "name": name} {
		exists, err := s.repo.Exists(ctx, sub.SchoolID, column, value, sub.ID)
		if err != nil {
			return apperror.Internal(err)
		}
		if exists {
			label := "Kode"
			if column == "name" {
				label = "Nama"
			}
			return apperror.Conflict(label + " mata pelajaran " + value + " sudah digunakan")
		}
	}
	sub.Code, sub.Name = code, name
	return nil
}

func mapRepoError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Mata pelajaran tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Kode atau nama mata pelajaran sudah digunakan")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Mata pelajaran sudah dipakai soal sehingga tidak dapat dihapus; nonaktifkan saja")
	default:
		return apperror.Internal(err)
	}
}
