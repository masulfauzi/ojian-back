package billing

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func tp(s string) *time.Time {
	t := ts(s)
	return &t
}

func ent(status, source, from, until string) Entitlement {
	e := Entitlement{Status: status, Source: source, ValidFrom: ts(from)}
	if until != "" {
		e.ValidUntil = tp(until)
	}
	return e
}

func TestEvaluateValidity(t *testing.T) {
	sem1 := ent(StatusActive, SourcePayment, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z")

	st := Evaluate(ts("2026-09-01T00:00:00Z"), []Entitlement{sem1}, nil, 14*24*time.Hour)
	assert.True(t, st.Active)
	assert.Equal(t, StateActive, st.State)
	require.NotNil(t, st.Current)

	// valid_until eksklusif.
	st = Evaluate(ts("2026-12-19T17:00:00Z"), []Entitlement{sem1}, nil, 0)
	assert.False(t, st.Active)
	assert.Equal(t, StateExpired, st.State)

	// Belum mulai (dibayar untuk semester depan).
	st = Evaluate(ts("2026-07-01T00:00:00Z"), []Entitlement{sem1}, nil, 0)
	assert.False(t, st.Active)

	// Pending/cancelled diabaikan.
	st = Evaluate(ts("2026-09-01T00:00:00Z"), []Entitlement{
		ent(StatusPending, SourcePayment, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z"),
		ent(StatusCancelled, SourceManual, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z"),
	}, nil, 0)
	assert.False(t, st.Active)
	assert.Equal(t, StateNone, st.State)

	// Status expired tidak berlaku walau tanggalnya masih masuk.
	st = Evaluate(ts("2026-09-01T00:00:00Z"), []Entitlement{
		ent(StatusExpired, SourcePayment, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z")}, nil, 0)
	assert.False(t, st.Active)
	assert.Equal(t, StateExpired, st.State)
}

func TestEvaluateTrial(t *testing.T) {
	trial := ent(StatusActive, SourceTrial, "2026-12-01T00:00:00Z", "2026-12-31T00:00:00Z")
	st := Evaluate(ts("2026-12-15T00:00:00Z"), []Entitlement{trial}, nil, 14*24*time.Hour)
	assert.True(t, st.Active)
	assert.Equal(t, StateTrial, st.State)

	// Langganan berbayar mengalahkan trial bila keduanya berlaku.
	paid := ent(StatusActive, SourcePayment, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z")
	st = Evaluate(ts("2026-12-15T00:00:00Z"), []Entitlement{trial, paid}, nil, 0)
	assert.Equal(t, StateActive, st.State)

	// Trial habis tidak memberi masa tenggang walau semester baru dimulai.
	start := ts("2027-01-03T17:00:00Z")
	st = Evaluate(ts("2027-01-05T00:00:00Z"), []Entitlement{trial}, &start, 14*24*time.Hour)
	assert.False(t, st.Active)
	assert.Equal(t, StateExpired, st.State)
}

// Langganan berbayar/manual mengalahkan trial apa pun urutan dan tanggal akhirnya; akses tidak
// terputus saat langganan habis sementara trial masih berjalan.
func TestEvaluatePaidBeatsLongerTrial(t *testing.T) {
	trial := ent(StatusActive, SourceTrial, "2026-12-15T00:00:00Z", "2027-01-14T00:00:00Z")
	for _, source := range []string{SourcePayment, SourceManual} {
		short := ent(StatusActive, source, "2026-07-12T17:00:00Z", "2026-12-18T17:00:00Z")
		paid := ent(StatusActive, source, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z")
		for name, ents := range map[string][]Entitlement{
			"trial dulu":    {trial, short, paid},
			"berbayar dulu": {paid, short, trial},
			"trial tengah":  {short, trial, paid},
		} {
			st := Evaluate(ts("2026-12-16T00:00:00Z"), ents, nil, 0)
			assert.Equal(t, StateActive, st.State, "%s %s", source, name)
			require.NotNil(t, st.Current)
			assert.Equal(t, source, st.Current.Source, "%s %s", source, name)
			assert.Equal(t, *paid.ValidUntil, *st.Current.ValidUntil, "sesama berbayar: akhir paling lambat (%s)", name)

			// Tepat saat langganan habis: kembali trial, tetap boleh menulis.
			st = Evaluate(ts("2026-12-19T17:00:00Z"), ents, nil, 0)
			assert.True(t, st.Active, name)
			assert.Equal(t, StateTrial, st.State, name)
			assert.Equal(t, *trial.ValidUntil, *st.Current.ValidUntil, name)
		}
	}
	// Langganan yang belum mulai tidak mengalahkan trial yang berjalan.
	next := ent(StatusActive, SourcePayment, "2027-01-03T17:00:00Z", "2027-06-30T17:00:00Z")
	st := Evaluate(ts("2026-12-16T00:00:00Z"), []Entitlement{next, trial}, nil, 0)
	assert.Equal(t, StateTrial, st.State)
}

func TestEvaluateGrace(t *testing.T) {
	grace := 14 * 24 * time.Hour
	start := ts("2027-01-03T17:00:00Z") // 4 Jan 2027 00:00 WIB
	prev := ent(StatusExpired, SourcePayment, "2026-07-12T17:00:00Z", "2026-12-19T17:00:00Z")

	st := Evaluate(ts("2027-01-10T00:00:00Z"), []Entitlement{prev}, &start, grace)
	assert.True(t, st.Active)
	assert.Equal(t, StateGrace, st.State)
	require.NotNil(t, st.GraceUntil)
	assert.Equal(t, ts("2027-01-17T17:00:00Z"), *st.GraceUntil)

	// Batas akhir masa tenggang eksklusif.
	st = Evaluate(ts("2027-01-17T17:00:00Z"), []Entitlement{prev}, &start, grace)
	assert.False(t, st.Active)
	assert.Equal(t, StateExpired, st.State)

	// Sebelum semester dimulai (libur): tidak ada tenggang.
	st = Evaluate(ts("2026-12-25T00:00:00Z"), []Entitlement{prev}, &start, grace)
	assert.False(t, st.Active)

	// Tanpa langganan sebelumnya: tidak ada tenggang.
	st = Evaluate(ts("2027-01-10T00:00:00Z"), nil, &start, grace)
	assert.False(t, st.Active)
	assert.Equal(t, StateNone, st.State)

	// Langganan terakhir terlalu lama (lebih dari GraceLookback sebelum semester): tidak ada tenggang.
	old := ent(StatusExpired, SourceManual, "2025-07-12T17:00:00Z", "2025-12-19T17:00:00Z")
	st = Evaluate(ts("2027-01-10T00:00:00Z"), []Entitlement{old}, &start, grace)
	assert.False(t, st.Active)

	// Tenggang dimatikan (0 hari).
	st = Evaluate(ts("2027-01-10T00:00:00Z"), []Entitlement{prev}, &start, 0)
	assert.False(t, st.Active)
}

func TestInvoiceNumbering(t *testing.T) {
	assert.Equal(t, "INV/2026/12/0001", FormatNumber("2026/12", 1))
	assert.Equal(t, "INV/2026/12/0123", FormatNumber("2026/12", 123))
	assert.Equal(t, "INV/2026/12/12345", FormatNumber("2026/12", 12345))
	// Periode menurut WIB: 31 Des 2026 18:00 UTC = 1 Jan 2027 01:00 WIB.
	assert.Equal(t, "2027/01", InvoicePeriod(ts("2026-12-31T18:00:00Z")))
	assert.Equal(t, "2026/12", InvoicePeriod(ts("2026-12-31T16:59:59Z")))
}

func TestQuantityAndAmount(t *testing.T) {
	l, err := ParseLimits([]byte(`{"quantity":"active_students","min_quantity":100}`))
	require.NoError(t, err)
	assert.Equal(t, 412, l.QuantityFor(412))
	assert.Equal(t, 100, l.QuantityFor(37), "minimal 100")
	flat, _ := ParseLimits([]byte(`{"quantity":"flat"}`))
	assert.Equal(t, 1, flat.QuantityFor(999))
	empty, _ := ParseLimits(nil)
	assert.Equal(t, 1, empty.QuantityFor(10), "bawaan flat")
	assert.Equal(t, 1648000.0, Amount(412, 4000))
	assert.Equal(t, 0.3, Amount(3, 0.1))
}

func TestSemesterWindow(t *testing.T) {
	from, until := SemesterWindow(date.MustParse("2026-07-13"), date.MustParse("2026-12-19"), "Asia/Jakarta")
	assert.Equal(t, ts("2026-07-12T17:00:00Z"), from.UTC())
	assert.Equal(t, ts("2026-12-19T17:00:00Z"), until.UTC(), "eksklusif: awal hari setelah akhir semester")
}

func TestRupiah(t *testing.T) {
	assert.Equal(t, "Rp0", Rupiah(0))
	assert.Equal(t, "Rp1.500", Rupiah(1500))
	assert.Equal(t, "Rp1.648.000", Rupiah(1648000))
	assert.Equal(t, "Rp1.234,50", Rupiah(1234.5))
}
