package attendance

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvaluateBoundaries(t *testing.T) {
	w := Window{Opens: 5*time.Hour + 30*time.Minute, OnTimeUntil: 7 * time.Hour, Closes: 9 * time.Hour}
	for _, tz := range []string{"Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura"} {
		loc, err := time.LoadLocation(tz)
		require.NoError(t, err)
		at := func(h, m, s int) time.Time { return time.Date(2026, 10, 19, h, m, s, 0, loc).UTC() }
		cases := []struct {
			name  string
			t     time.Time
			state string
			late  int
		}{
			{"1 detik sebelum buka", at(5, 29, 59), StateNotOpen, 0},
			{"tepat buka", at(5, 30, 0), StatePresent, 0},
			{"tepat batas tepat waktu", at(7, 0, 0), StatePresent, 0},
			{"1 detik terlambat dibulatkan 1 menit", at(7, 0, 1), StateLate, 1},
			{"12 menit 3 detik → 13", at(7, 12, 3), StateLate, 13},
			{"tepat tutup", at(9, 0, 0), StateLate, 120},
			{"1 detik setelah tutup", at(9, 0, 1), StateClosed, 0},
		}
		for _, c := range cases {
			state, late := Evaluate(c.t, loc, w)
			assert.Equal(t, c.state, state, "%s %s", tz, c.name)
			assert.Equal(t, c.late, late, "%s %s", tz, c.name)
		}
	}
	// 06:30 WIB sama dengan 07:30 WITA: status berbeda menurut zona sekolah.
	wib, _ := time.LoadLocation("Asia/Jakarta")
	wita, _ := time.LoadLocation("Asia/Makassar")
	moment := time.Date(2026, 10, 19, 6, 30, 0, 0, wib)
	s1, _ := Evaluate(moment, wib, w)
	s2, l2 := Evaluate(moment, wita, w)
	assert.Equal(t, StatePresent, s1)
	assert.Equal(t, StateLate, s2)
	assert.Equal(t, 30, l2)
}

func TestLocalDate(t *testing.T) {
	jayapura, _ := time.LoadLocation("Asia/Jayapura")
	// 16:30 UTC tanggal 18 = 01:30 WIT tanggal 19
	d := localDate(time.Date(2026, 10, 18, 16, 30, 0, 0, time.UTC), jayapura)
	assert.Equal(t, "2026-10-19", d.Format("2006-01-02"))
}

func TestHaversine(t *testing.T) {
	assert.InDelta(t, 0, Haversine(-6.2, 106.8, -6.2, 106.8), 0.001)
	d := Haversine(-6.200, 106.8, -6.201, 106.8)
	assert.InDelta(t, 111.2, d, 0.5, "0,001 derajat lintang ≈ 111 m")
	assert.Less(t, Haversine(-6.2, 106.8, -6.2005, 106.8003), 100.0, "di dalam radius 100 m")
	assert.Greater(t, Haversine(-6.2, 106.8, -6.21, 106.8), 1000.0, "di luar radius")
}

func TestTimeOfDayAndWorkDaysMapping(t *testing.T) {
	var tod TimeOfDay
	require.NoError(t, tod.Scan("07:05:00"))
	assert.Equal(t, "07:05", tod.String())
	v, _ := tod.Value()
	assert.Equal(t, "07:05:00", v)
	require.NoError(t, tod.Scan([]byte("13:30:00")))
	b, _ := json.Marshal(tod)
	assert.Equal(t, `"13:30"`, string(b))
	require.Error(t, json.Unmarshal([]byte(`"25:00"`), &tod))
	require.Error(t, json.Unmarshal([]byte(`"7:5"`), &tod))

	var wd WorkDays
	require.NoError(t, wd.Scan("{1,2,3,4,5,6}"))
	assert.Equal(t, WorkDays{1, 2, 3, 4, 5, 6}, wd)
	val, _ := wd.Value()
	assert.Equal(t, "{1,2,3,4,5,6}", val)
	n, err := WorkDays{5, 1, 3}.Normalize()
	require.NoError(t, err)
	assert.Equal(t, WorkDays{1, 3, 5}, n)
	_, err = WorkDays{1, 1}.Normalize()
	assert.Error(t, err)
	_, err = WorkDays{0}.Normalize()
	assert.Error(t, err)
	_, err = WorkDays{}.Normalize()
	assert.Error(t, err)
}
