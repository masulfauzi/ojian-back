package billing

import (
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Aturan murni (tanpa database) agar mudah diuji: status produk, masa tenggang, nomor invoice,
// dan kuantitas tagihan.

// ProductState adalah hasil evaluasi hak pakai produk semester (admin/learning) sebuah sekolah.
type ProductState struct {
	// Active: write diizinkan (aktif, trial, atau masa tenggang).
	Active bool
	// State: active | trial | grace | expired | none.
	State string
	// Current: entitlement yang sedang berlaku (nil saat grace/expired/none).
	Current *Entitlement
	// GraceUntil diisi saat State = grace.
	GraceUntil *time.Time
}

// Evaluate menentukan status produk pada waktu now dari entitlement sekolah (status active/expired;
// pending dan cancelled diabaikan).
//
// Aturan:
//   - Berlaku bila ada entitlement status active dengan valid_from <= now < valid_until. Bila ada
//     beberapa: berbayar/manual selalu mengalahkan trial (urutan dan tanggal akhir tidak berpengaruh),
//     lalu yang berakhir paling akhir. Bila yang berbayar habis dan trial masih berjalan, status
//     kembali trial sehingga akses tidak hilang.
//   - Masa tenggang: bila tidak ada yang berlaku, now berada di [awal semester aktif, awal + grace),
//     dan sekolah punya entitlement non-trial (berbayar/manual) untuk produk ini yang berakhir paling
//     lama GraceLookback sebelum awal semester (langganan semester sebelumnya), produk tetap aktif.
//     Trial tidak memberi masa tenggang agar trial tidak bisa diperpanjang gratis.
//   - Selain itu read-only: expired bila pernah punya entitlement, none bila belum pernah.
func Evaluate(now time.Time, ents []Entitlement, semesterStart *time.Time, grace time.Duration) ProductState {
	var current *Entitlement
	var lastPaidUntil *time.Time
	hadAny := false
	for i := range ents {
		e := &ents[i]
		if e.Status != StatusActive && e.Status != StatusExpired {
			continue
		}
		hadAny = true
		if e.Source != SourceTrial && !e.ValidFrom.After(now) && e.ValidUntil != nil &&
			(lastPaidUntil == nil || e.ValidUntil.After(*lastPaidUntil)) {
			lastPaidUntil = e.ValidUntil
		}
		if e.Status != StatusActive || e.ValidFrom.After(now) || (e.ValidUntil != nil && !now.Before(*e.ValidUntil)) {
			continue
		}
		if current == nil || outranks(e, current) {
			current = e
		}
	}
	if current != nil {
		state := StateActive
		if current.Source == SourceTrial {
			state = StateTrial
		}
		return ProductState{Active: true, State: state, Current: current}
	}
	if lastPaidUntil != nil && semesterStart != nil && grace > 0 &&
		!lastPaidUntil.Before(semesterStart.Add(-GraceLookback)) {
		end := semesterStart.Add(grace)
		if !now.Before(*semesterStart) && now.Before(end) {
			return ProductState{Active: true, State: StateGrace, GraceUntil: &end}
		}
	}
	if hadAny {
		return ProductState{State: StateExpired}
	}
	return ProductState{State: StateNone}
}

// GraceLookback: langganan yang berakhir paling lama selama ini sebelum awal semester dianggap
// langganan semester sebelumnya (dasar masa tenggang).
const GraceLookback = 120 * 24 * time.Hour

// outranks: a lebih diutamakan daripada b di antara entitlement yang sama-sama berlaku.
func outranks(a, b *Entitlement) bool {
	if aTrial, bTrial := a.Source == SourceTrial, b.Source == SourceTrial; aTrial != bTrial {
		return bTrial
	}
	return later(a.ValidUntil, b.ValidUntil)
}

// later: a berakhir lebih lambat dari b (nil = tanpa batas).
func later(a, b *time.Time) bool {
	if a == nil {
		return b != nil
	}
	return b != nil && a.After(*b)
}

// numberLocation: nomor invoice memakai bulan menurut WIB.
var numberLocation = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*3600)
	}
	return loc
})

// InvoicePeriod mengembalikan periode penomoran (YYYY/MM, WIB) untuk waktu terbit t.
func InvoicePeriod(t time.Time) string {
	return t.In(numberLocation()).Format("2006/01")
}

// FormatNumber membentuk nomor invoice manusiawi, mis. INV/2026/12/0001.
func FormatNumber(period string, seq int) string {
	return fmt.Sprintf("INV/%s/%04d", period, seq)
}

// ParseLimits membaca plans.limits; kosong = {}.
func ParseLimits(raw []byte) (Limits, error) {
	var l Limits
	if len(raw) == 0 {
		return l, nil
	}
	err := json.Unmarshal(raw, &l)
	return l, err
}

// Quantity menghitung kuantitas tagihan langganan semester menurut limits paket.
// activeStudents dipakai untuk aturan active_students.
func (l Limits) QuantityFor(activeStudents int) int {
	q := 1
	if l.Quantity == QuantityActiveStudents {
		q = activeStudents
	}
	if q < l.MinQuantity {
		q = l.MinQuantity
	}
	return q
}

// Amount = kuantitas × harga, dibulatkan ke sen.
func Amount(qty int, price float64) float64 {
	return math.Round(float64(qty)*price*100) / 100
}

// SemesterWindow mengubah tanggal semester (zona waktu sekolah) menjadi [awal, akhir) timestamptz.
func SemesterWindow(start, end date.Date, tz string) (time.Time, time.Time) {
	loc := location(tz)
	from := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	until := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	return from, until
}

var locations sync.Map

// location memuat zona waktu (tersimpan di cache); zona tidak dikenal → UTC.
func location(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc = time.UTC
	}
	locations.Store(name, loc)
	return loc
}
