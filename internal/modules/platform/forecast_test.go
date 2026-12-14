package platform

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForecastBucketing(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, loc) }
	a, b := uuid.New(), uuid.New()
	loads := []ScheduleLoad{
		{ID: uuid.New(), SchoolID: a, StartsAt: at(15, 7, 30), EndsAt: at(15, 9, 0), Participants: 100},  // jam 07, 08
		{ID: uuid.New(), SchoolID: a, StartsAt: at(15, 8, 0), EndsAt: at(15, 10, 0), Participants: 50},   // jam 08, 09
		{ID: uuid.New(), SchoolID: b, StartsAt: at(15, 8, 15), EndsAt: at(15, 8, 45), Participants: 30},  // jam 08
		{ID: uuid.New(), SchoolID: b, StartsAt: at(16, 23, 0), EndsAt: at(17, 1, 0), Participants: 10},   // lintas hari
		{ID: uuid.New(), SchoolID: b, StartsAt: at(14, 22, 0), EndsAt: at(15, 1, 0), Participants: 7},    // mulai sebelum rentang
		{ID: uuid.New(), SchoolID: a, StartsAt: at(20, 8, 0), EndsAt: at(20, 9, 0), Participants: 999},   // di luar rentang
		{ID: uuid.New(), SchoolID: a, StartsAt: at(15, 12, 0), EndsAt: at(15, 12, 0), Participants: 999}, // jendela kosong
	}
	days := Forecast(loads, at(15, 0, 0), at(17, 0, 0), loc)
	require.Len(t, days, 3)

	d15 := days[0]
	assert.Equal(t, "2026-12-15", d15.Date)
	assert.Equal(t, 4, d15.Schedules)
	assert.Equal(t, 2, d15.Schools)
	assert.Equal(t, 187, d15.Participants)
	assert.Equal(t, 180, d15.PeakConcurrent, "jam 08: 100 + 50 + 30")
	require.NotNil(t, d15.PeakHour)
	assert.True(t, d15.PeakHour.Equal(at(15, 8, 0)))
	got := map[int]int{}
	for _, h := range d15.Hours {
		got[h.Hour.In(loc).Hour()] = h.Participants
	}
	assert.Equal(t, map[int]int{0: 7, 7: 100, 8: 180, 9: 50}, got)

	d16, d17 := days[1], days[2]
	assert.Equal(t, 1, d16.Schedules)
	assert.Equal(t, 10, d16.PeakConcurrent)
	assert.Equal(t, 1, d17.Schedules, "jadwal lintas tengah malam dihitung di kedua hari")
	assert.Equal(t, 10, d17.Participants)
	require.Len(t, d17.Hours, 1)
	assert.True(t, d17.Hours[0].Hour.Equal(at(17, 0, 0)))
}

func TestForecastEmptyAndTies(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	day := time.Date(2026, 12, 15, 0, 0, 0, 0, loc)
	days := Forecast(nil, day, day.AddDate(0, 0, 1), loc)
	require.Len(t, days, 2)
	assert.Zero(t, days[0].PeakConcurrent)
	assert.Nil(t, days[0].PeakHour)
	assert.Empty(t, days[0].Hours)
	assert.Empty(t, Forecast(nil, day, day.AddDate(0, 0, -1), loc), "rentang terbalik")

	s := uuid.New()
	days = Forecast([]ScheduleLoad{
		{SchoolID: s, StartsAt: day.Add(8 * time.Hour), EndsAt: day.Add(9 * time.Hour), Participants: 40},
		{SchoolID: s, StartsAt: day.Add(10 * time.Hour), EndsAt: day.Add(11 * time.Hour), Participants: 40},
	}, day, day, loc)
	require.NotNil(t, days[0].PeakHour)
	assert.True(t, days[0].PeakHour.Equal(day.Add(8*time.Hour)), "seri: jam paling awal")
	assert.Equal(t, 1, days[0].Schools)
}
