// Package audit mencatat jejak perubahan penting ke tabel audit_logs (append-only).
//
// Data permintaan (pelaku, role, penyamar, IP, user agent, request id) dipasang ke context oleh
// guard.Authenticated lewat WithMeta, sehingga service cukup memanggil Recorder.Record(ctx, Entry)
// — sebaiknya di dalam transaksi perubahan yang dicatat (Recorder memakai database.Conn sehingga
// ikut transaksi yang sedang berjalan). Context tanpa Meta dicatat sebagai aksi sistem (job berkala).
package audit

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"

	"github.com/google/uuid"
)

// RoleSystem adalah actor_role untuk aksi tanpa pengguna (job berkala, webhook).
const RoleSystem = "system"

// Meta adalah data permintaan yang ikut dicatat di setiap entri.
type Meta struct {
	ActorUserID    *uuid.UUID
	ActorRole      string
	ImpersonatorID *uuid.UUID
	IP             string
	UserAgent      string
	RequestID      string
}

type metaKey struct{}

// WithMeta menyimpan Meta di context.
func WithMeta(ctx context.Context, m Meta) context.Context {
	return context.WithValue(ctx, metaKey{}, m)
}

// MetaFrom mengambil Meta dari context. Bila tidak ada, Meta sistem dikembalikan (ok = false).
func MetaFrom(ctx context.Context) (Meta, bool) {
	if ctx != nil {
		if m, ok := ctx.Value(metaKey{}).(Meta); ok {
			return m, true
		}
	}
	return Meta{ActorRole: RoleSystem}, false
}

// Entry adalah satu kejadian yang dicatat.
type Entry struct {
	// SchoolID nil berarti aksi level platform (mis. ubah paket harga).
	SchoolID   *uuid.UUID
	Action     string // <entitas>.<aksi>, mis. invoice.mark_paid
	EntityType string
	EntityID   string
	// Changes diserialisasi ke JSON: ringkasan, atau before/after dari Diff.
	Changes any
}

// Recorder mencatat entri audit. Implementasi wajib ikut transaksi yang ada di context.
type Recorder interface {
	Record(ctx context.Context, e Entry) error
}

// Nop tidak mencatat apa pun (default service sebelum UseAudit dipanggil, dan unit test).
type Nop struct{}

func (Nop) Record(context.Context, Entry) error { return nil }

// OrNop mengembalikan r, atau Nop bila r nil.
func OrNop(r Recorder) Recorder {
	if r == nil {
		return Nop{}
	}
	return r
}

// ID mengubah UUID menjadi entity_id.
func ID(id uuid.UUID) string { return id.String() }

// School mengembalikan pointer ke salinan id sekolah (untuk Entry.SchoolID).
func School(id uuid.UUID) *uuid.UUID { return &id }

// Change adalah pasangan nilai sebelum dan sesudah untuk Diff.
type Change struct {
	Before map[string]any `json:"before"`
	After  map[string]any `json:"after"`
}

// Diff membandingkan dua nilai (struct/map yang bisa di-JSON-kan) dan hanya menyimpan field yang
// berubah, agar entri tetap ringkas. Bila tidak ada yang berubah, Before dan After kosong.
func Diff(before, after any) Change {
	b, a := toMap(before), toMap(after)
	out := Change{Before: map[string]any{}, After: map[string]any{}}
	keys := map[string]struct{}{}
	for k := range b {
		keys[k] = struct{}{}
	}
	for k := range a {
		keys[k] = struct{}{}
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		bv, bok := b[k]
		av, aok := a[k]
		if bok && aok && reflect.DeepEqual(bv, av) {
			continue
		}
		out.Before[k] = bv
		out.After[k] = av
	}
	return out
}

// Empty bernilai true bila Diff tidak menemukan perubahan.
func (c Change) Empty() bool { return len(c.Before) == 0 && len(c.After) == 0 }

func toMap(v any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	// Lewat JSON agar map dan struct dibandingkan dengan tipe yang sama (angka → float64).
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}
