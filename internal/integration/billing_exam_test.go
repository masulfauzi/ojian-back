//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/academic"
	"github.com/masulfauzi/ojian-back/internal/modules/billing"
	"github.com/masulfauzi/ojian-back/internal/modules/examevent"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// ---- adapter uji billing ↔ examevent (padanan internal/app/adapters.go) ----

type testPrices struct{ b *billing.Service }

func (a testPrices) PricePerParticipant(ctx context.Context, schoolID uuid.UUID) (float64, error) {
	return a.b.ExamPrice(ctx, schoolID)
}

type testInvoices struct{ b *billing.Service }

func issued(inv *billing.IssuedInvoice) *examevent.IssuedInvoice {
	return &examevent.IssuedInvoice{ID: inv.ID, Number: inv.Number, UnitPrice: inv.UnitPrice, Amount: inv.Amount, Paid: inv.Paid}
}

func (a testInvoices) IssueEventInvoice(ctx context.Context, r examevent.InvoiceRequest) (*examevent.IssuedInvoice, error) {
	inv, err := a.b.IssueEventInvoice(ctx, billing.EventInvoiceInput{SchoolID: r.SchoolID, EventID: r.EventID,
		EventName: r.EventName, Participants: r.Participants, PricePerParticipant: r.PricePerParticipant})
	if err != nil {
		return nil, err
	}
	return issued(inv), nil
}

func (a testInvoices) IssueAddonInvoice(ctx context.Context, r examevent.AddonInvoiceRequest) (*examevent.IssuedInvoice, error) {
	st := make([]billing.AddonStudent, len(r.Students))
	for i, s := range r.Students {
		st[i] = billing.AddonStudent{ID: s.ID, Name: s.Name, NIS: s.NIS}
	}
	inv, err := a.b.IssueAddonInvoice(ctx, billing.AddonInvoiceInput{SchoolID: r.SchoolID, EventID: r.EventID,
		EventName: r.EventName, PricePerParticipant: r.PricePerParticipant, Students: st})
	if err != nil {
		return nil, err
	}
	return issued(inv), nil
}

func (a testInvoices) VoidEventInvoices(ctx context.Context, id uuid.UUID, reason string) error {
	return a.b.VoidEventInvoices(ctx, id, reason)
}

type testEvents struct{ e *examevent.Service }

func (a *testEvents) Activate(ctx context.Context, id uuid.UUID) error { return a.e.Activate(ctx, id) }
func (a *testEvents) AddParticipants(ctx context.Context, id uuid.UUID, ids []uuid.UUID, inv *uuid.UUID) (int, error) {
	return a.e.AddParticipants(ctx, id, ids, inv)
}
func (a *testEvents) CancelUnpaid(ctx context.Context, id uuid.UUID, reason string) error {
	return a.e.CancelUnpaid(ctx, id, reason)
}

func billingAndEvents(db *gorm.DB, clk clock.Clock, trialMax int) (*billing.Service, *examevent.Service) {
	tx := database.NewTransactor(db)
	evAdapter := &testEvents{}
	b := billing.NewService(billing.NewRepository(db), evAdapter, tx, clk, billing.Options{
		GracePeriod: 14 * 24 * time.Hour, TrialPeriod: 30 * 24 * time.Hour, TrialExamMaxParticipants: trialMax,
		DuePeriod: 14 * 24 * time.Hour, CacheTTL: time.Minute})
	e := examevent.NewService(examevent.NewRepository(db), eventCalendar{academic: academic.NewService(academic.NewRepository(db))},
		testPrices{b: b}, testInvoices{b: b}, tx, clk)
	evAdapter.e = e
	return b, e
}

type invRow struct {
	ID       uuid.UUID
	Number   string
	Kind     string
	Status   string
	Quantity int
	Amount   float64
	Provider *string
}

func eventInvoices(t *testing.T, db *gorm.DB, eventID uuid.UUID) []invRow {
	t.Helper()
	var rows []invRow
	require.NoError(t, db.Raw(`SELECT id, number, kind, status, quantity, amount, provider FROM invoices
		WHERE ref_id = ? ORDER BY issued_at, number`, eventID).Scan(&rows).Error)
	return rows
}

func examPlanPrice(t *testing.T, db *gorm.DB) float64 {
	var p float64
	require.NoError(t, db.Raw(`SELECT price FROM plans WHERE product = 'exam' AND is_active`).Row().Scan(&p))
	return p
}

// platformActor membuat pengguna platform sungguhan (invoices.paid_by FK ke users).
func platformActor(t *testing.T, db *gorm.DB) identity.Identity {
	t.Helper()
	id := uuid.New()
	exec(t, db, `INSERT INTO users (id, name, username, password_hash) VALUES (?, 'Platform', ?, 'x')`, id, "p"+id.String()[:8])
	return identity.Identity{UserID: id, RoleCode: identity.RoleSuperAdmin}
}

func newEvent(t *testing.T, svc *examevent.Service, w *world, starts, ends string) uuid.UUID {
	t.Helper()
	ev, err := svc.Create(context.Background(), adminOf(w), examevent.EventRequest{Name: "Event " + starts, Category: "midterm",
		SemesterID: w.sem1, StartsOn: starts, EndsOn: ends, ClassIDs: []uuid.UUID{w.class}})
	require.NoError(t, err)
	return ev.ID
}

// TestBillingExamEvents: trial ≤ batas langsung aktif; event berikutnya → invoice → lunas → aktif
// (idempoten); peserta tambahan lewat invoice addon; void membatalkan event; job membatalkan event
// yang tidak dibayar sampai ends_on lewat.
func TestBillingExamEvents(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC))
	b, svc := billingAndEvents(db, clk, 50)
	require.NoError(t, b.StartTrial(ctx, w.school))
	price := examPlanPrice(t, db)
	platformUser := platformActor(t, db)

	// 1) Jatah trial: 2 peserta ≤ 50 → invoice Rp0 lunas, event langsung aktif.
	trialEv := newEvent(t, svc, w, "2026-11-02", "2026-11-10")
	got, err := svc.Submit(ctx, adminOf(w), nil, trialEv)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusActive, got.Status)
	assert.Equal(t, 2, got.PaidParticipants)
	invs := eventInvoices(t, db, trialEv)
	require.Len(t, invs, 1)
	assert.Equal(t, "paid", invs[0].Status)
	assert.Equal(t, 0.0, invs[0].Amount)
	require.NotNil(t, invs[0].Provider)
	assert.Equal(t, billing.ProviderTrial, *invs[0].Provider)
	var linked int
	require.NoError(t, db.Raw(`SELECT count(*) FROM exam_event_students WHERE event_id = ? AND invoice_id = ?`,
		trialEv, invs[0].ID).Row().Scan(&linked))
	assert.Equal(t, 2, linked, "peserta snapshot terhubung ke invoice (FK)")

	// 2) Jatah habis → invoice biasa; lunas → aktif; tandai lunas lagi idempoten.
	paidEv := newEvent(t, svc, w, "2026-11-12", "2026-11-20")
	got, err = svc.Submit(ctx, adminOf(w), nil, paidEv)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusAwaitingPayment, got.Status)
	invs = eventInvoices(t, db, paidEv)
	require.Len(t, invs, 1)
	assert.Equal(t, "unpaid", invs[0].Status)
	assert.Equal(t, 2, invs[0].Quantity)
	assert.Equal(t, 2*price, invs[0].Amount)
	_, err = b.MarkPaidManually(ctx, adminOf(w), invs[0].ID, billing.MarkPaidRequest{})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
	res, err := b.MarkPaidManually(ctx, platformUser, invs[0].ID, billing.MarkPaidRequest{ProviderRef: "TRF-" + uuid.NewString()})
	require.NoError(t, err)
	assert.Equal(t, "paid", res.Status)
	ev, err := svc.Get(ctx, adminOf(w), nil, paidEv)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusActive, ev.Status)
	already, err := b.MarkPaid(ctx, invs[0].ID, billing.Payment{Provider: "gateway", ProviderRef: "dup", PaidAt: clk.Now()})
	require.NoError(t, err)
	assert.True(t, already, "idempoten: event tidak diaktifkan ulang")

	// 3) Peserta tambahan: siswa tanpa kelas → invoice addon; lunas → menjadi peserta.
	addon, err := svc.RequestParticipants(ctx, adminOf(w), nil, paidEv, examevent.AddParticipantsRequest{StudentIDs: []uuid.UUID{w.noClass}})
	require.NoError(t, err)
	assert.Equal(t, price, addon.Amount)
	_, err = svc.RequestParticipants(ctx, adminOf(w), nil, paidEv, examevent.AddParticipantsRequest{StudentIDs: []uuid.UUID{w.noClass}})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "sudah ada di invoice tambahan yang belum lunas")
	var registered int
	require.NoError(t, db.Raw(`SELECT count(*) FROM exam_event_students WHERE event_id = ? AND student_id = ?`, paidEv, w.noClass).Row().Scan(&registered))
	assert.Equal(t, 0, registered, "belum menjadi peserta sebelum lunas")
	_, err = b.MarkPaidManually(ctx, platformUser, addon.InvoiceID, billing.MarkPaidRequest{})
	require.NoError(t, err)
	var source string
	var invoiceID uuid.UUID
	require.NoError(t, db.Raw(`SELECT source, invoice_id FROM exam_event_students WHERE event_id = ? AND student_id = ?`,
		paidEv, w.noClass).Row().Scan(&source, &invoiceID))
	assert.Equal(t, "addition", source)
	assert.Equal(t, addon.InvoiceID, invoiceID)
	ev, _ = svc.Get(ctx, adminOf(w), nil, paidEv)
	assert.Equal(t, 3, ev.PaidParticipants)

	// 4) Void invoice event → event dibatalkan dengan alasan.
	voidEv := newEvent(t, svc, w, "2026-11-21", "2026-11-25")
	_, err = svc.Submit(ctx, adminOf(w), nil, voidEv)
	require.NoError(t, err)
	invs = eventInvoices(t, db, voidEv)
	require.Len(t, invs, 1)
	_, err = b.Void(ctx, platformUser, invs[0].ID, billing.VoidRequest{Reason: "Salah kelas"})
	require.NoError(t, err)
	ev, _ = svc.Get(ctx, adminOf(w), nil, voidEv)
	assert.Equal(t, examevent.StatusCancelled, ev.Status)
	require.NotNil(t, ev.CancelReason)
	assert.Contains(t, *ev.CancelReason, "Salah kelas")
	_, err = b.MarkPaidManually(ctx, platformUser, invs[0].ID, billing.MarkPaidRequest{})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "invoice void")

	// 5) Job: event belum dibayar sampai ends_on lewat → dibatalkan, invoice void.
	lateEv := newEvent(t, svc, w, "2026-11-26", "2026-11-28")
	_, err = svc.Submit(ctx, adminOf(w), nil, lateEv)
	require.NoError(t, err)
	clk.Set(time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)) // 28 Nov 23:00 WIB: masih hari terakhir
	_, err = svc.CancelUnpaidExpired(ctx)
	require.NoError(t, err)
	ev, _ = svc.Get(ctx, adminOf(w), nil, lateEv)
	assert.Equal(t, examevent.StatusAwaitingPayment, ev.Status)
	clk.Set(time.Date(2026, 11, 28, 17, 30, 0, 0, time.UTC)) // 29 Nov 00:30 WIB
	n, err := svc.CancelUnpaidExpired(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, n, 1)
	ev, _ = svc.Get(ctx, adminOf(w), nil, lateEv)
	assert.Equal(t, examevent.StatusCancelled, ev.Status)
	require.NotNil(t, ev.CancelReason)
	assert.Equal(t, examevent.ReasonUnpaidExpired, *ev.CancelReason)
	assert.Equal(t, "void", eventInvoices(t, db, lateEv)[0].Status)
	n, err = svc.CancelUnpaidExpired(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, n, "idempoten")
}

// TestBillingExamTrialOverLimit: peserta melebihi batas trial → invoice biasa, jatah trial tetap.
func TestBillingExamTrialOverLimit(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC))
	// Batas 1 peserta agar kelas uji (2 siswa) melebihinya; batas 50 diuji di test unit billing.
	b, svc := billingAndEvents(db, clk, 1)
	require.NoError(t, b.StartTrial(ctx, w.school))

	ev := newEvent(t, svc, w, "2026-11-02", "2026-11-10")
	got, err := svc.Submit(ctx, adminOf(w), nil, ev)
	require.NoError(t, err)
	assert.Equal(t, examevent.StatusAwaitingPayment, got.Status)
	invs := eventInvoices(t, db, ev)
	require.Len(t, invs, 1)
	assert.Equal(t, "unpaid", invs[0].Status)
	assert.Equal(t, 2*examPlanPrice(t, db), invs[0].Amount)
	var trials int
	require.NoError(t, db.Raw(`SELECT count(*) FROM entitlements WHERE school_id = ? AND product = 'exam' AND status = 'active'`,
		w.school).Row().Scan(&trials))
	assert.Equal(t, 1, trials, "jatah trial belum terpakai")

	// Nomor invoice unik dan berurutan dalam satu periode.
	var dup int
	require.NoError(t, db.Raw(`SELECT count(*) - count(DISTINCT number) FROM invoices`).Row().Scan(&dup))
	assert.Equal(t, 0, dup)
}

// TestBillingConstraints: penjaga database invoice dan entitlement.
func TestBillingConstraints(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	inv := uuid.New()
	exec(t, db, `INSERT INTO invoices (id, school_id, number, kind, ref_id, quantity, unit_price, amount, due_at, items)
		VALUES (?, ?, ?, 'subscription', ?, 1, 10, 10, now(), '[]')`, inv, w.school, "INV/T/"+inv.String()[:8], uuid.New())
	exec(t, db, `UPDATE invoices SET status = 'paid', paid_at = now() WHERE id = ?`, inv)
	err := db.Exec(`UPDATE invoices SET status = 'unpaid', paid_at = NULL WHERE id = ?`, inv).Error
	_, guard := database.BillingGuardMessage(err)
	assert.True(t, guard, "invoice lunas final: %v", err)
	err = db.Exec(`UPDATE invoices SET amount = 1 WHERE id = ?`, inv).Error
	_, guard = database.BillingGuardMessage(err)
	assert.True(t, guard, "angka invoice lunas tidak bisa diubah")
	// Entitlement berbayar wajib punya invoice; ujian hanya trial.
	assert.Error(t, db.Exec(`INSERT INTO entitlements (school_id, product, valid_from, valid_until, status, source)
		VALUES (?, 'learning', now(), now() + interval '1 day', 'active', 'payment')`, w.school).Error)
	assert.Error(t, db.Exec(`INSERT INTO entitlements (school_id, product, valid_from, status, source)
		VALUES (?, 'exam', now(), 'active', 'manual')`, w.school).Error)
}
