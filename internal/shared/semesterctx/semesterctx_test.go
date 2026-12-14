package semesterctx

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

type fakeReader struct {
	byID   map[uuid.UUID]*Semester
	active *Semester
}

func (f fakeReader) SemesterByID(_ context.Context, _, id uuid.UUID) (*Semester, error) {
	return f.byID[id], nil
}
func (f fakeReader) ActiveSemester(context.Context, uuid.UUID) (*Semester, error) {
	return f.active, nil
}

func TestResolve(t *testing.T) {
	s1 := &Semester{ID: uuid.New(), Term: 1, AcademicYear: "2026/2027", IsActive: true,
		StartDate: date.MustParse("2026-07-13"), EndDate: date.MustParse("2026-12-19")}
	s2 := &Semester{ID: uuid.New(), Term: 2, AcademicYear: "2025/2026"}
	r := fakeReader{byID: map[uuid.UUID]*Semester{s1.ID: s1, s2.ID: s2}, active: s1}
	ctx := context.Background()

	got, err := Resolve(ctx, r, uuid.New(), "", "")
	require.NoError(t, err)
	assert.Equal(t, s1.ID, got.ID, "bawaan: semester aktif")
	got, _ = Resolve(ctx, r, uuid.New(), "", s2.ID.String())
	assert.Equal(t, s2.ID, got.ID, "header")
	got, _ = Resolve(ctx, r, uuid.New(), s1.ID.String(), s2.ID.String())
	assert.Equal(t, s1.ID, got.ID, "query diutamakan")

	_, err = Resolve(ctx, r, uuid.New(), uuid.NewString(), "")
	assert.True(t, apperror.HasCode(err, CodeNotFound))
	_, err = Resolve(ctx, r, uuid.New(), "bukan-uuid", "")
	assert.True(t, apperror.HasCode(err, CodeNotFound))
	_, err = Resolve(ctx, fakeReader{}, uuid.New(), "", "")
	ae, _ := apperror.As(err)
	require.NotNil(t, ae)
	assert.Equal(t, CodeNoActive, ae.Code)
	assert.Equal(t, 409, ae.HTTPStatus())

	assert.True(t, s1.Contains(date.MustParse("2026-12-19")))
	assert.False(t, s1.Contains(date.MustParse("2026-12-20")))
	assert.Equal(t, "2026/2027 Ganjil", s1.Label())
	assert.Equal(t, "Genap", s2.TermName())
}
