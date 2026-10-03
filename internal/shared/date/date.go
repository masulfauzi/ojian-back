// Package date menyediakan tipe tanggal tanpa jam untuk kolom PostgreSQL `date`.
// JSON dan string memakai format YYYY-MM-DD.
package date

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// Layout adalah format tanggal di JSON, query string, dan validator (`datetime=2006-01-02`).
const Layout = "2006-01-02"

// Date adalah tanggal kalender (jam selalu 00:00 UTC).
type Date struct {
	time.Time
}

// Parse membaca string YYYY-MM-DD.
func Parse(s string) (Date, error) {
	t, err := time.Parse(Layout, s)
	if err != nil {
		return Date{}, err
	}
	return Date{t}, nil
}

// MustParse dipakai di test.
func MustParse(s string) Date {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Of mengambil bagian tanggal dari t (zona waktu t dipertahankan untuk menentukan tanggalnya).
func Of(t time.Time) Date {
	return Date{time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)}
}

func (d Date) String() string { return d.Format(Layout) }

// Before/After/Equal membandingkan dua tanggal kalender.
func (d Date) Before(o Date) bool { return d.Time.Before(o.Time) }
func (d Date) After(o Date) bool  { return d.Time.After(o.Time) }
func (d Date) Equal(o Date) bool  { return d.Time.Equal(o.Time) }

func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	parsed, err := Parse(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Value menyimpan sebagai string YYYY-MM-DD agar tidak terpengaruh zona waktu.
func (d Date) Value() (driver.Value, error) {
	return d.String(), nil
}

func (d *Date) Scan(v any) error {
	switch x := v.(type) {
	case time.Time:
		*d = Of(x)
		return nil
	case string:
		parsed, err := Parse(x)
		*d = parsed
		return err
	case []byte:
		parsed, err := Parse(string(x))
		*d = parsed
		return err
	default:
		return fmt.Errorf("date: tipe %T tidak didukung", v)
	}
}
