package teachingschedule

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

func entry(t, c, s uuid.UUID, day string, from, to int16) Entry {
	d := date.MustParse(day)
	dow := int16(d.Weekday())
	if dow == 0 {
		dow = 7
	}
	return Entry{TeacherID: t, ClassID: c, SubjectID: s, Date: d, DayOfWeek: dow, PeriodFrom: from, PeriodTo: to}
}

func TestBuildCandidatesMergesAndCounts(t *testing.T) {
	tA, tB, c1, c2, s := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	entries := []Entry{
		// Senin: jurnal jam 1 dan jam 2 terpisah → satu sesi 1-2 (tiga Senin berbeda).
		entry(tA, c1, s, "2026-10-05", 1, 1), entry(tA, c1, s, "2026-10-05", 2, 2),
		entry(tA, c1, s, "2026-10-12", 2, 2), entry(tA, c1, s, "2026-10-12", 1, 1),
		entry(tA, c1, s, "2026-10-19", 1, 2),
		// jam 4 tidak bersambung dengan 1-2 → sesi sendiri
		entry(tA, c1, s, "2026-10-19", 4, 4),
		// guru lain, kelas lain
		entry(tB, c2, s, "2026-10-06", 3, 4), entry(tB, c2, s, "2026-10-13", 3, 4),
	}
	got := BuildCandidates(entries)
	byKey := map[string]Candidate{}
	for _, c := range got {
		byKey[c.TeacherID.String()+string(rune('0'+c.PeriodFrom))+string(rune('0'+c.PeriodTo))] = c
	}
	a12 := byKey[tA.String()+"12"]
	assert.Equal(t, 3, a12.Occurrences, "tanggal berbeda, sesi bersambung digabung")
	assert.Equal(t, "2026-10-05", a12.FirstDate.String())
	assert.Equal(t, "2026-10-19", a12.LastDate.String())
	assert.Equal(t, int16(1), a12.DayOfWeek)
	assert.Equal(t, 1, byKey[tA.String()+"44"].Occurrences)
	assert.Equal(t, 2, byKey[tB.String()+"34"].Occurrences)
	assert.Len(t, got, 3)
	assert.Equal(t, got, BuildCandidates(entries), "deterministik")
}

func TestResolveConflicts(t *testing.T) {
	tA, c1, c2, c3, s := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mk := func(c uuid.UUID, dow, from, to int16, occ int, last string) Candidate {
		return Candidate{TeacherID: tA, ClassID: c, SubjectID: s, DayOfWeek: dow, PeriodFrom: from, PeriodTo: to,
			Occurrences: occ, FirstDate: date.MustParse("2026-07-20"), LastDate: date.MustParse(last)}
	}
	win := mk(c1, 1, 1, 2, 8, "2026-10-12")
	partial := mk(c2, 1, 2, 3, 3, "2026-10-12")   // beririsan sebagian dengan win
	tieNewer := mk(c3, 2, 1, 2, 4, "2026-10-13")  // Selasa: menang karena last_date lebih baru
	tieOlder := mk(c1, 2, 2, 2, 4, "2026-10-06")  // Selasa: kalah
	low := mk(c3, 3, 5, 5, 1, "2026-10-14")       // di bawah ambang
	manualHit := mk(c2, 4, 1, 1, 6, "2026-10-15") // Kamis: bentrok slot manual
	manual := Slot{ID: uuid.New(), TeacherID: tA, DayOfWeek: 4, PeriodFrom: 1, PeriodTo: 2}

	pass, below := ApplyThreshold([]Candidate{partial, win, tieOlder, tieNewer, low, manualHit}, 2)
	require.Len(t, below, 1)
	assert.Equal(t, ReasonBelowThreshold, below[0].Reason)

	accepted, rejected := ResolveConflicts(pass, []Slot{manual})
	assert.Equal(t, []Candidate{win, tieNewer}, accepted)
	require.Len(t, rejected, 3)
	reasons := map[int16]Rejected{}
	for _, r := range rejected {
		reasons[r.DayOfWeek] = r
	}
	assert.Equal(t, ReasonConflict, reasons[1].Reason, "bentrok sebagian dengan pemenang Senin")
	var tieLoser Rejected
	for _, r := range rejected {
		if r.DayOfWeek == 2 {
			tieLoser = r
		}
		if r.DayOfWeek == 1 {
			require.NotNil(t, r.Winner)
			assert.Equal(t, win.ClassID, r.Winner.ClassID, "menyebut slot pemenang")
		}
		if r.DayOfWeek == 4 {
			assert.Equal(t, ReasonConflictWithManual, r.Reason)
			assert.Equal(t, manual.ID, r.WinnerSlot.ID)
		}
	}
	assert.Equal(t, ReasonConflict, tieLoser.Reason)

	again, _ := ResolveConflicts([]Candidate{manualHit, tieNewer, partial, win, tieOlder}, []Slot{manual})
	assert.Equal(t, accepted, again, "urutan masukan tidak memengaruhi hasil")
}
