package subject

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct {
	items map[uuid.UUID]*Subject
	inUse map[uuid.UUID]bool
}

func (r *fakeRepo) Create(_ context.Context, s *Subject) error {
	s.ID = uuid.New()
	cp := *s
	r.items[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Subject, error) {
	s, ok := r.items[id]
	if !ok || s.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]Subject, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Exists(_ context.Context, schoolID uuid.UUID, column, value string, excludeID uuid.UUID) (bool, error) {
	for _, s := range r.items {
		v := s.Code
		if column == "name" {
			v = s.Name
		}
		if s.SchoolID == schoolID && s.ID != excludeID && strings.EqualFold(v, value) {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) Update(_ context.Context, s *Subject) error {
	cp := *s
	r.items[s.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	if r.inUse[id] {
		return ErrInUse
	}
	delete(r.items, id)
	return nil
}

func TestSubjectRules(t *testing.T) {
	repo := &fakeRepo{items: map[uuid.UUID]*Subject{}, inUse: map[uuid.UUID]bool{}}
	svc := NewService(repo)
	ctx := context.Background()
	school := uuid.New()
	actor := identity.Identity{UserID: uuid.New(), SchoolID: &school}

	mtk, err := svc.Create(ctx, actor, CreateSubjectRequest{Code: " MTK ", Name: "Matematika"})
	require.NoError(t, err)
	assert.Equal(t, "MTK", mtk.Code)
	assert.True(t, mtk.IsActive)

	_, err = svc.Create(ctx, actor, CreateSubjectRequest{Code: "mtk", Name: "Matematika Lanjut"})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "kode unik tanpa beda huruf")
	_, err = svc.Create(ctx, actor, CreateSubjectRequest{Code: "MTK2", Name: "matematika"})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "nama unik tanpa beda huruf")

	// Sekolah lain boleh memakai kode yang sama.
	other := uuid.New()
	_, err = svc.Create(ctx, identity.Identity{UserID: uuid.New(), SchoolID: &other}, CreateSubjectRequest{Code: "MTK", Name: "Matematika"})
	require.NoError(t, err)

	usable, _ := svc.IsUsable(ctx, school, mtk.ID)
	assert.True(t, usable)
	inactive := false
	_, err = svc.Update(ctx, actor, nil, mtk.ID, UpdateSubjectRequest{Code: "MTK", Name: "Matematika", IsActive: &inactive})
	require.NoError(t, err)
	usable, _ = svc.IsUsable(ctx, school, mtk.ID)
	assert.False(t, usable, "mapel nonaktif tidak bisa dipakai soal baru")

	repo.inUse[mtk.ID] = true
	err = svc.Delete(ctx, actor, nil, mtk.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
}
