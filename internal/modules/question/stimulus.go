package question

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// ---- stimulus (teks bacaan) ----

func (s *Service) ListStimuli(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, search string, page, limit int) ([]StimulusResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(page, limit)
	items, total, err := s.repo.ListStimuli(ctx, StimulusFilter{SchoolID: schoolID, Search: strings.TrimSpace(search),
		Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]StimulusResponse, 0, len(items))
	for i := range items {
		out = append(out, toStimulusResponse(&items[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) GetStimulus(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*StimulusResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.FindStimulus(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	res := toStimulusResponse(st)
	return &res, nil
}

func (s *Service) CreateStimulus(ctx context.Context, actor identity.Identity, req StimulusRequest) (*StimulusResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if err := requireSchoolUser(actor); err != nil {
		return nil, err
	}
	st := &Stimulus{SchoolID: schoolID, Title: strings.TrimSpace(req.Title), Body: SanitizeHTML(req.Body), CreatedBy: actor.UserID}
	if strings.TrimSpace(st.Body) == "" {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "body", Message: "wajib diisi"}})
	}
	if err := s.repo.CreateStimulus(ctx, st); err != nil {
		return nil, mapRepoError(err)
	}
	res := toStimulusResponse(st)
	return &res, nil
}

// UpdateStimulus ditolak bila stimulus dipakai versi soal yang terkunci (aturan 7): buat salinan
// stimulus lalu arahkan versi baru ke salinan itu.
func (s *Service) UpdateStimulus(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req StimulusRequest) (*StimulusResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.FindStimulus(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if err := s.ensureStimulusOwner(actor, st); err != nil {
		return nil, err
	}
	locked, err := s.repo.StimulusLocked(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if locked {
		return nil, apperror.Conflict("Teks bacaan dipakai soal yang sudah terkunci ujian; buat salinan teks bacaan untuk mengubahnya")
	}
	st.Title, st.Body = strings.TrimSpace(req.Title), SanitizeHTML(req.Body)
	if err := s.repo.UpdateStimulus(ctx, st); err != nil {
		return nil, mapRepoError(err)
	}
	res := toStimulusResponse(st)
	return &res, nil
}

// DeleteStimulus (soft delete) ditolak bila masih dipakai versi aktif soal mana pun.
func (s *Service) DeleteStimulus(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return err
	}
	st, err := s.repo.FindStimulus(ctx, schoolID, id)
	if err != nil {
		return mapRepoError(err)
	}
	if err := s.ensureStimulusOwner(actor, st); err != nil {
		return err
	}
	used, err := s.repo.StimulusInUse(ctx, id)
	if err != nil {
		return apperror.Internal(err)
	}
	if used {
		return apperror.Conflict("Teks bacaan masih dipakai soal sehingga tidak dapat dihapus")
	}
	return mapRepoError(s.repo.DeleteStimulus(ctx, schoolID, id))
}

// ensureStimulusOwner: teks bacaan dipakai bersama di sekolah, tetapi hanya pembuatnya (atau
// admin) yang boleh mengubah/menghapus.
func (s *Service) ensureStimulusOwner(actor identity.Identity, st *Stimulus) error {
	if manageAll(actor) || st.CreatedBy == actor.UserID {
		return nil
	}
	return apperror.Forbidden("Teks bacaan milik guru lain hanya dapat dipakai, tidak dapat diubah")
}
