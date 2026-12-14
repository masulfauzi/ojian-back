package calendar

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct{ items map[uuid.UUID]*Holiday }

func (r *fakeRepo) Create(_ context.Context, h *Holiday) error {
	h.ID = uuid.New()
	cp := *h
	r.items[h.ID] = &cp
	return nil
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*Holiday, error) {
	h, ok := r.items[id]
	if !ok || h.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	cp := *h
	return &cp, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]Holiday, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Update(_ context.Context, h *Holiday) error {
	cp := *h
	r.items[h.ID] = &cp
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.items, id)
	return nil
}

func TestHolidayRules(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{items: map[uuid.UUID]*Holiday{}}
	svc := NewService(repo)
	school := uuid.New()
	admin := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}

	h, err := svc.Create(ctx, admin, HolidayRequest{Name: " Libur semester ", StartDate: "2026-12-21", EndDate: "2027-01-02"})
	require.NoError(t, err)
	assert.Equal(t, "Libur semester", h.Name)
	assert.Equal(t, 13, h.Days)
	assert.Equal(t, admin.UserID, h.CreatedBy)

	one, err := svc.Create(ctx, admin, HolidayRequest{Name: "Maulid", StartDate: "2026-09-04", EndDate: "2026-09-04"})
	require.NoError(t, err)
	assert.Equal(t, 1, one.Days)

	_, err = svc.Create(ctx, admin, HolidayRequest{Name: "Salah", StartDate: "2026-09-05", EndDate: "2026-09-04"})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	_, err = svc.Create(ctx, admin, HolidayRequest{Name: "Terlalu panjang", StartDate: "2026-01-01", EndDate: "2027-06-01"})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))

	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	_, err = svc.Create(ctx, platform, HolidayRequest{SchoolID: &school, Name: "X", StartDate: "2026-09-04", EndDate: "2026-09-04"})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))

	other := uuid.New()
	outsider := identity.Identity{UserID: uuid.New(), SchoolID: &other, RoleCode: identity.RoleSchoolAdmin}
	assert.True(t, apperror.HasCode(svc.Delete(ctx, outsider, nil, one.ID), apperror.CodeNotFound))
	require.NoError(t, svc.Delete(ctx, admin, nil, one.ID))
}
