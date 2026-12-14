package teachingschedule

import (
	"sort"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Alasan penolakan kandidat jadwal.
const (
	ReasonBelowThreshold     = "below_threshold"
	ReasonConflict           = "conflict"
	ReasonConflictWithManual = "conflict_with_manual"
)

// Entry adalah satu jurnal (hanya kolom yang dibutuhkan generator).
type Entry struct {
	TeacherID, ClassID, SubjectID uuid.UUID
	Date                          date.Date
	DayOfWeek                     int16
	PeriodFrom, PeriodTo          int16
}

// Candidate adalah pola sesi mengajar yang berulang pada hari dan rentang jam ke yang sama.
type Candidate struct {
	TeacherID, ClassID, SubjectID uuid.UUID
	DayOfWeek                     int16
	PeriodFrom, PeriodTo          int16
	Occurrences                   int
	FirstDate, LastDate           date.Date
}

// Slot adalah slot jadwal yang dipertahankan saat generate (manual atau terkunci).
type Slot struct {
	ID                   uuid.UUID
	TeacherID            uuid.UUID
	DayOfWeek            int16
	PeriodFrom, PeriodTo int16
}

// Rejected adalah kandidat yang tidak dijadikan jadwal beserta alasannya. Winner terisi untuk
// conflict (kandidat pemenang), WinnerSlot untuk conflict_with_manual.
type Rejected struct {
	Candidate
	Reason     string
	Winner     *Candidate
	WinnerSlot *Slot
}

func overlaps(aFrom, aTo, bFrom, bTo int16) bool { return aFrom <= bTo && bFrom <= aTo }

type sessionKey struct {
	teacher, class, subject uuid.UUID
	day                     string
}

type patternKey struct {
	teacher, class, subject uuid.UUID
	dow, from, to           int16
}

// BuildCandidates menggabungkan sesi yang bersambung pada tanggal yang sama (jam 1 dan jam 2 → 1-2),
// lalu mengelompokkan per (guru, kelas, mapel, hari, rentang) dengan occurrences = jumlah tanggal
// berbeda. Urutan hasil deterministik.
func BuildCandidates(entries []Entry) []Candidate {
	sessions := map[sessionKey][]Entry{}
	for _, e := range entries {
		k := sessionKey{e.TeacherID, e.ClassID, e.SubjectID, e.Date.String()}
		sessions[k] = append(sessions[k], e)
	}
	type agg struct {
		c     Candidate
		dates map[string]bool
	}
	patterns := map[patternKey]*agg{}
	for _, list := range sessions {
		sort.Slice(list, func(i, j int) bool { return list[i].PeriodFrom < list[j].PeriodFrom })
		merged := []Entry{list[0]}
		for _, e := range list[1:] {
			cur := &merged[len(merged)-1]
			if e.PeriodFrom <= cur.PeriodTo+1 {
				if e.PeriodTo > cur.PeriodTo {
					cur.PeriodTo = e.PeriodTo
				}
				continue
			}
			merged = append(merged, e)
		}
		for _, s := range merged {
			k := patternKey{s.TeacherID, s.ClassID, s.SubjectID, s.DayOfWeek, s.PeriodFrom, s.PeriodTo}
			a, ok := patterns[k]
			if !ok {
				a = &agg{c: Candidate{TeacherID: s.TeacherID, ClassID: s.ClassID, SubjectID: s.SubjectID,
					DayOfWeek: s.DayOfWeek, PeriodFrom: s.PeriodFrom, PeriodTo: s.PeriodTo, FirstDate: s.Date, LastDate: s.Date},
					dates: map[string]bool{}}
				patterns[k] = a
			}
			a.dates[s.Date.String()] = true
			if s.Date.Before(a.c.FirstDate) {
				a.c.FirstDate = s.Date
			}
			if s.Date.After(a.c.LastDate) {
				a.c.LastDate = s.Date
			}
		}
	}
	out := make([]Candidate, 0, len(patterns))
	for _, a := range patterns {
		a.c.Occurrences = len(a.dates)
		out = append(out, a.c)
	}
	sortCandidates(out)
	return out
}

func sortCandidates(c []Candidate) {
	sort.Slice(c, func(i, j int) bool {
		a, b := c[i], c[j]
		if a.TeacherID != b.TeacherID {
			return a.TeacherID.String() < b.TeacherID.String()
		}
		if a.DayOfWeek != b.DayOfWeek {
			return a.DayOfWeek < b.DayOfWeek
		}
		if a.PeriodFrom != b.PeriodFrom {
			return a.PeriodFrom < b.PeriodFrom
		}
		if a.ClassID != b.ClassID {
			return a.ClassID.String() < b.ClassID.String()
		}
		return a.SubjectID.String() < b.SubjectID.String()
	})
}

// ApplyThreshold memisahkan kandidat dengan occurrences < min (alasan below_threshold).
func ApplyThreshold(c []Candidate, min int) (pass []Candidate, rejected []Rejected) {
	for _, x := range c {
		if x.Occurrences < min {
			rejected = append(rejected, Rejected{Candidate: x, Reason: ReasonBelowThreshold})
			continue
		}
		pass = append(pass, x)
	}
	return pass, rejected
}

// ResolveConflicts memilih kandidat per (guru, hari): occurrences menurun, last_date menurun, lalu
// period_from menaik. Kandidat diterima bila tidak beririsan dengan slot retained (manual/terkunci)
// maupun kandidat yang sudah diterima.
func ResolveConflicts(c []Candidate, retained []Slot) (accepted []Candidate, rejected []Rejected) {
	ordered := append([]Candidate(nil), c...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.TeacherID != b.TeacherID {
			return a.TeacherID.String() < b.TeacherID.String()
		}
		if a.DayOfWeek != b.DayOfWeek {
			return a.DayOfWeek < b.DayOfWeek
		}
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		if !a.LastDate.Equal(b.LastDate) {
			return a.LastDate.After(b.LastDate)
		}
		if a.PeriodFrom != b.PeriodFrom {
			return a.PeriodFrom < b.PeriodFrom
		}
		if a.ClassID != b.ClassID {
			return a.ClassID.String() < b.ClassID.String()
		}
		return a.SubjectID.String() < b.SubjectID.String()
	})
next:
	for _, x := range ordered {
		for i := range retained {
			s := retained[i]
			if s.TeacherID == x.TeacherID && s.DayOfWeek == x.DayOfWeek && overlaps(x.PeriodFrom, x.PeriodTo, s.PeriodFrom, s.PeriodTo) {
				rejected = append(rejected, Rejected{Candidate: x, Reason: ReasonConflictWithManual, WinnerSlot: &s})
				continue next
			}
		}
		for i := range accepted {
			a := accepted[i]
			if a.TeacherID == x.TeacherID && a.DayOfWeek == x.DayOfWeek && overlaps(x.PeriodFrom, x.PeriodTo, a.PeriodFrom, a.PeriodTo) {
				rejected = append(rejected, Rejected{Candidate: x, Reason: ReasonConflict, Winner: &a})
				continue next
			}
		}
		accepted = append(accepted, x)
	}
	sortCandidates(accepted)
	return accepted, rejected
}
