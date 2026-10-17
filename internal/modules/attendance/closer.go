package attendance

import (
	"context"
	"time"
)

// closeGrace: hari ditutup (alpa dibuat) 5 menit setelah closes_at, memberi waktu permintaan
// presensi terakhir yang sedang diproses.
const closeGrace = 5 * time.Minute

// CloseDays menutup hari yang sudah lewat jam tutup, termasuk susulan hingga 14 hari ke belakang
// (job attendance:close_days). Idempoten: tabel attendance_day_closures menjamin satu penutupan.
func (s *Service) CloseDays(ctx context.Context) (closedDays, absents int, err error) {
	targets, err := s.repo.CloseTargets(ctx, s.clock.Now(), closeGrace)
	if err != nil {
		return 0, 0, err
	}
	for _, t := range targets {
		n, closedNow, err := s.repo.CloseDay(ctx, t.SchoolID, t.AttendanceDate)
		if err != nil {
			return closedDays, absents, err
		}
		if closedNow {
			closedDays++
			absents += n
		}
	}
	return closedDays, absents, nil
}
