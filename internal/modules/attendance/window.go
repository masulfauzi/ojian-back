package attendance

import (
	"math"
	"time"
)

// Hasil Evaluate.
const (
	StateNotOpen = "not_open"
	StatePresent = "present"
	StateLate    = "late"
	StateClosed  = "closed"
)

// Window adalah jendela presensi sebagai offset dari tengah malam lokal sekolah.
type Window struct{ Opens, OnTimeUntil, Closes time.Duration }

func windowOf(s *Settings) Window {
	return Window{Opens: s.OpensAt.Duration(), OnTimeUntil: s.OnTimeUntil.Duration(), Closes: s.ClosesAt.Duration()}
}

// Evaluate menentukan status presensi dari waktu server pada zona waktu sekolah (bagian 6).
// Batas on_time_until dan closes_at inklusif; menit terlambat dibulatkan ke atas.
func Evaluate(now time.Time, loc *time.Location, w Window) (state string, lateMinutes int) {
	local := now.In(loc)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	elapsed := local.Sub(midnight)
	switch {
	case elapsed < w.Opens:
		return StateNotOpen, 0
	case elapsed <= w.OnTimeUntil:
		return StatePresent, 0
	case elapsed <= w.Closes:
		late := elapsed - w.OnTimeUntil
		return StateLate, int(math.Ceil(late.Minutes()))
	default:
		return StateClosed, 0
	}
}

// localDate mengembalikan tanggal (tengah malam UTC) menurut zona waktu sekolah.
func localDate(now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}
