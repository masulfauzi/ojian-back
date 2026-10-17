package attendance

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TimeOfDay adalah kolom PostgreSQL `time` (tanpa zona waktu) dengan presisi menit. JSON "HH:MM".
type TimeOfDay struct {
	Minutes int // menit sejak tengah malam (0..1439)
}

func ParseTimeOfDay(s string) (TimeOfDay, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return TimeOfDay{}, fmt.Errorf("format jam harus HH:MM")
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 || len(parts[1]) != 2 {
		return TimeOfDay{}, fmt.Errorf("format jam harus HH:MM")
	}
	return TimeOfDay{Minutes: h*60 + m}, nil
}

func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", t.Minutes/60, t.Minutes%60) }

// Duration adalah offset dari tengah malam lokal.
func (t TimeOfDay) Duration() time.Duration { return time.Duration(t.Minutes) * time.Minute }

func (t TimeOfDay) MarshalJSON() ([]byte, error) { return json.Marshal(t.String()) }

func (t *TimeOfDay) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("format jam harus \"HH:MM\"")
	}
	v, err := ParseTimeOfDay(s)
	if err != nil {
		return err
	}
	*t = v
	return nil
}

func (t TimeOfDay) Value() (driver.Value, error) { return t.String() + ":00", nil }

func (t *TimeOfDay) Scan(v any) error {
	switch x := v.(type) {
	case string:
		p, err := ParseTimeOfDay(x)
		*t = p
		return err
	case []byte:
		p, err := ParseTimeOfDay(string(x))
		*t = p
		return err
	case time.Time:
		*t = TimeOfDay{Minutes: x.Hour()*60 + x.Minute()}
		return nil
	default:
		return fmt.Errorf("TimeOfDay: tipe %T tidak didukung", v)
	}
}

// WorkDays adalah kolom smallint[] berisi hari kerja ISO (1 Senin ... 7 Minggu).
type WorkDays []int16

func (w WorkDays) Value() (driver.Value, error) {
	parts := make([]string, len(w))
	for i, d := range w {
		parts[i] = strconv.Itoa(int(d))
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func (w *WorkDays) Scan(v any) error {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case []byte:
		s = string(x)
	default:
		return fmt.Errorf("WorkDays: tipe %T tidak didukung", v)
	}
	s = strings.Trim(s, "{}")
	out := WorkDays{}
	if s != "" {
		for _, p := range strings.Split(s, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				return fmt.Errorf("WorkDays: nilai %q tidak valid", p)
			}
			out = append(out, int16(n))
		}
	}
	*w = out
	return nil
}

// Normalize mengurutkan dan memeriksa isi (1..7, tanpa duplikat, tidak kosong).
func (w WorkDays) Normalize() (WorkDays, error) {
	if len(w) == 0 {
		return nil, fmt.Errorf("minimal satu hari kerja")
	}
	seen := map[int16]bool{}
	out := make(WorkDays, 0, len(w))
	for _, d := range w {
		if d < 1 || d > 7 {
			return nil, fmt.Errorf("hari kerja harus 1 (Senin) sampai 7 (Minggu)")
		}
		if seen[d] {
			return nil, fmt.Errorf("hari kerja tidak boleh ganda")
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}
