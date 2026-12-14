package journal

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAssignments: ok=false meniru Administrasi tidak aktif atau guru tanpa tugas mengajar.
type fakeAssignments struct {
	pairs []AssignedPair
	ok    bool
	calls int
}

func (f *fakeAssignments) TeacherAssignments(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]AssignedPair, bool, error) {
	f.calls++
	return f.pairs, f.ok, nil
}

func TestJournalAssignmentOptionsAndWarning(t *testing.T) {
	ctx := context.Background()
	f := newFixture()

	// Tanpa sumber tugas mengajar: bebas isi, tanpa peringatan.
	res, err := f.svc.Options(ctx, f.teacher, "", "")
	require.NoError(t, err)
	assert.Equal(t, OptionsFree, res.Source)
	assert.Empty(t, res.Items)
	j, err := f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-19", 1, 2))
	require.NoError(t, err)
	assert.False(t, j.OutsideAssignment)

	// Administrasi tidak aktif / tanpa tugas: tetap bebas isi.
	src := &fakeAssignments{}
	f.svc.UseAssignments(src)
	res, err = f.svc.Options(ctx, f.teacher, "", "")
	require.NoError(t, err)
	assert.Equal(t, OptionsFree, res.Source)
	j, err = f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-16", 1, 2))
	require.NoError(t, err)
	assert.False(t, j.OutsideAssignment)
	assert.Empty(t, j.Warning)

	// Ada tugas mengajar: pilihan dari penugasan; jurnal di luar penugasan tetap tersimpan dengan peringatan.
	otherClass := uuid.New()
	src.ok = true
	src.pairs = []AssignedPair{{ClassID: f.class, ClassName: "XI RPL 1", SubjectID: f.subject, SubjectName: "Basis Data",
		HoursPerWeek: 4, Role: "main"}}
	res, err = f.svc.Options(ctx, f.teacher, "", "")
	require.NoError(t, err)
	assert.Equal(t, OptionsAssignments, res.Source)
	require.Len(t, res.Items, 1)
	assert.EqualValues(t, 4, res.Items[0].HoursPerWeek)

	j, err = f.svc.Create(ctx, f.teacher, "", "", f.req("2026-10-15", 1, 2))
	require.NoError(t, err)
	assert.False(t, j.OutsideAssignment, "sesuai penugasan")
	req := f.req("2026-10-14", 1, 2)
	req.ClassID = otherClass
	j, err = f.svc.Create(ctx, f.teacher, "", "", req)
	require.NoError(t, err, "tidak diblokir")
	assert.True(t, j.OutsideAssignment)
	assert.Equal(t, WarningOutsideAssignment, j.Warning)

	src.calls = 0
	list, _, err := f.svc.Mine(ctx, f.teacher, ListQuery{Page: 1, Limit: 50})
	require.NoError(t, err)
	outside := 0
	for _, it := range list.Items {
		if it.OutsideAssignment {
			outside++
		}
	}
	assert.Len(t, list.Items, 4)
	assert.Equal(t, 1, outside, "hanya jurnal di kelas lain")
	assert.Equal(t, 1, src.calls, "tugas mengajar dibaca sekali per guru dan semester")
}
