package teachingassignment

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEffectiveWeeks(t *testing.T) {
	assert.Equal(t, 16.0, EffectiveWeeks(80, 5))
	assert.Equal(t, 13.3, EffectiveWeeks(80, 6))
	assert.Equal(t, 0.0, EffectiveWeeks(0, 5))
	assert.Equal(t, 0.0, EffectiveWeeks(10, 0))
}

func TestRealize(t *testing.T) {
	t1, t2 := uuid.New(), uuid.New()
	x1, x2 := uuid.New(), uuid.New()
	mtk, bin := uuid.New(), uuid.New()
	row := func(teacher uuid.UUID, tn string, class uuid.UUID, subject uuid.UUID, hours int16) AssignmentRow {
		return AssignmentRow{Assignment: Assignment{ID: uuid.New(), TeacherID: teacher, ClassID: class, SubjectID: subject,
			HoursPerWeek: hours}, TeacherName: tn}
	}
	assignments := []AssignmentRow{
		row(t1, "Bu Sari", x1, mtk, 4),  // jurnal 30 JP, jadwal 4 → cocok
		row(t1, "Bu Sari", x2, mtk, 4),  // tanpa jurnal, jadwal 2 → kurang
		row(t2, "Pak Budi", x1, bin, 3), // jurnal 12, tanpa jadwal
	}
	journals := []PairTotal{
		{TeacherID: t1, ClassID: x1, SubjectID: mtk, Hours: 30, Meetings: 15},
		{TeacherID: t2, ClassID: x1, SubjectID: bin, Hours: 12, Meetings: 6},
		{TeacherID: t2, ClassID: x2, SubjectID: bin, Hours: 2, Meetings: 1, TeacherName: "Pak Budi"}, // tanpa tugas
	}
	schedules := []PairTotal{
		{TeacherID: t1, ClassID: x1, SubjectID: mtk, Hours: 4},
		{TeacherID: t1, ClassID: x2, SubjectID: mtk, Hours: 2},
		{TeacherID: t2, ClassID: x2, SubjectID: mtk, Hours: 2, TeacherName: "Pak Budi"}, // tanpa tugas
	}
	rows, mismatches, unassigned := Realize(assignments, journals, schedules, 8.4)
	require.Len(t, rows, 3)
	assert.Equal(t, 33.6, rows[0].Planned)
	assert.Equal(t, 30, rows[0].Realized)
	assert.Equal(t, 15, rows[0].Meetings)
	assert.Equal(t, 89.3, rows[0].Percent)
	assert.Equal(t, ScheduleMatch, rows[0].Schedule)
	assert.Equal(t, 0, rows[1].Realized)
	assert.Equal(t, 0.0, rows[1].Percent)
	assert.Equal(t, ScheduleUnder, rows[1].Schedule)
	assert.Equal(t, 25.2, rows[2].Planned)
	assert.Equal(t, 47.6, rows[2].Percent)
	assert.Equal(t, ScheduleUnscheduled, rows[2].Schedule)

	require.Len(t, mismatches, 3)
	status := map[string]int{}
	for _, m := range mismatches {
		status[m.Status]++
	}
	assert.Equal(t, map[string]int{ScheduleUnder: 1, ScheduleUnscheduled: 1, ScheduleUnassigned: 1}, status)
	require.Len(t, unassigned, 1)
	assert.Equal(t, x2, unassigned[0].ClassID)

	assert.Equal(t, ScheduleOver, scheduleStatus(2, 3))
	rows, _, _ = Realize(assignments[:1], nil, nil, 0)
	assert.Equal(t, 0.0, rows[0].Percent, "tanpa minggu efektif tidak membagi nol")
}
