package platform

import (
	"sort"
	"time"

	"github.com/google/uuid"
)

// ScheduleLoad adalah satu jadwal ujian beserta jumlah peserta terdaftarnya (exam_participants
// eligible) untuk perkiraan beban.
type ScheduleLoad struct {
	ID           uuid.UUID
	SchoolID     uuid.UUID
	StartsAt     time.Time
	EndsAt       time.Time
	Participants int
}

// HourLoad adalah beban satu jam: jumlah peserta semua jadwal yang jendelanya beririsan dengan jam itu.
type HourLoad struct {
	Hour         time.Time `json:"hour" example:"2026-12-15T07:00:00+07:00"`
	Schedules    int       `json:"schedules" example:"4"`
	Participants int       `json:"participants" example:"620"`
}

// DayForecast adalah perkiraan beban satu hari (zona waktu konsol, WIB).
type DayForecast struct {
	Date string `json:"date" example:"2026-12-15"`
	// Schedules dan Schools: jadwal dan sekolah yang jendela jadwalnya beririsan dengan hari ini.
	Schedules int `json:"schedules" example:"12"`
	Schools   int `json:"schools" example:"3"`
	// Participants: jumlah peserta semua jadwal yang beririsan dengan hari ini (batas atas harian).
	Participants int `json:"participants" example:"1450"`
	// PeakConcurrent: maksimum per jam dari jumlah peserta jadwal yang beririsan dengan jam tersebut
	// (perkiraan peserta serentak; batas atas karena dihitung dari jendela jadwal, bukan durasi).
	PeakConcurrent int        `json:"peak_concurrent" example:"620"`
	PeakHour       *time.Time `json:"peak_hour" example:"2026-12-15T07:00:00+07:00"`
	// Hours: jam yang berbeban (> 0 peserta), berurutan.
	Hours []HourLoad `json:"hours"`
}

// Forecast menghitung beban harian dan per jam untuk rentang tanggal [from, to] (inklusif) dalam
// zona waktu loc. Jadwal dipotong ke rentang; jendela [StartsAt, EndsAt) masuk ke setiap jam yang
// beririsan. Hari tanpa jadwal tetap dikembalikan dengan nilai 0.
func Forecast(loads []ScheduleLoad, from, to time.Time, loc *time.Location) []DayForecast {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	endDay := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc)
	if endDay.Before(start) {
		return []DayForecast{}
	}
	days := make([]DayForecast, 0)
	dayStarts := make([]time.Time, 0)
	for d := start; !d.After(endDay); d = d.AddDate(0, 0, 1) {
		days = append(days, DayForecast{Date: d.Format("2006-01-02"), Hours: []HourLoad{}})
		dayStarts = append(dayStarts, d)
	}
	end := endDay.AddDate(0, 0, 1)

	type bucket struct{ schedules, participants int }
	hours := map[int64]*bucket{} // jam ke-n sejak start
	daySchools := make([]map[uuid.UUID]struct{}, len(days))

	for _, l := range loads {
		s, e := l.StartsAt, l.EndsAt
		if s.Before(start) {
			s = start
		}
		if e.After(end) {
			e = end
		}
		if !e.After(s) {
			continue
		}
		// Hari yang beririsan.
		for i, ds := range dayStarts {
			de := ds.AddDate(0, 0, 1)
			if s.Before(de) && e.After(ds) {
				days[i].Schedules++
				days[i].Participants += l.Participants
				if daySchools[i] == nil {
					daySchools[i] = map[uuid.UUID]struct{}{}
				}
				daySchools[i][l.SchoolID] = struct{}{}
			}
		}
		// Jam yang beririsan.
		for h := int64(s.Sub(start) / time.Hour); ; h++ {
			hs := start.Add(time.Duration(h) * time.Hour)
			if !hs.Before(e) {
				break
			}
			b := hours[h]
			if b == nil {
				b = &bucket{}
				hours[h] = b
			}
			b.schedules++
			b.participants += l.Participants
		}
	}

	keys := make([]int64, 0, len(hours))
	for h := range hours {
		keys = append(keys, h)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, h := range keys {
		b := hours[h]
		hs := start.Add(time.Duration(h) * time.Hour).In(loc)
		i := dayIndex(dayStarts, hs)
		if i < 0 {
			continue
		}
		days[i].Hours = append(days[i].Hours, HourLoad{Hour: hs, Schedules: b.schedules, Participants: b.participants})
		// Jam puncak: beban terbesar, jam paling awal bila sama.
		if days[i].PeakHour == nil || b.participants > days[i].PeakConcurrent {
			peak := hs
			days[i].PeakConcurrent, days[i].PeakHour = b.participants, &peak
		}
	}
	for i := range days {
		days[i].Schools = len(daySchools[i])
	}
	return days
}

func dayIndex(dayStarts []time.Time, t time.Time) int {
	for i := len(dayStarts) - 1; i >= 0; i-- {
		if !t.Before(dayStarts[i]) {
			return i
		}
	}
	return -1
}
