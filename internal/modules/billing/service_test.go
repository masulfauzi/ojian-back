package billing

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// fakeRepo menyimpan data di memori. Method yang tidak dipakai test memanggil interface kosong
// (panic) sehingga pemakaian tak terduga langsung ketahuan.
type fakeRepo struct {
	Repository
	plans        map[string]*Plan // per produk (aktif)
	ents         map[uuid.UUID]*Entitlement
	invoices     map[uuid.UUID]*Invoice
	seq          map[string]int
	entCalls     int
	activeSem    *SemesterRef
	studentCount int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{plans: map[string]*Plan{}, ents: map[uuid.UUID]*Entitlement{},
		invoices: map[uuid.UUID]*Invoice{}, seq: map[string]int{}}
}

func (r *fakeRepo) ActivePlan(_ context.Context, prod string) (*Plan, error) {
	if p, ok := r.plans[prod]; ok {
		return p, nil
	}
	return nil, ErrNotFound
}

func (r *fakeRepo) EntitlementsFor(_ context.Context, schoolID uuid.UUID, prod string) ([]Entitlement, error) {
	r.entCalls++
	out := []Entitlement{}
	for _, e := range r.ents {
		if e.SchoolID == schoolID && e.Product == prod && (e.Status == StatusActive || e.Status == StatusExpired) {
			out = append(out, *e)
		}
	}
	return out, nil
}

func (r *fakeRepo) ActiveSemester(context.Context, uuid.UUID) (*SemesterRef, error) {
	return r.activeSem, nil
}

func (r *fakeRepo) CreateEntitlement(_ context.Context, e *Entitlement) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	cp := *e
	r.ents[e.ID] = &cp
	return nil
}

func (r *fakeRepo) LockEntitlement(_ context.Context, id uuid.UUID) (*Entitlement, error) {
	e, ok := r.ents[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (r *fakeRepo) UpdateEntitlement(_ context.Context, id uuid.UUID, f map[string]any) error {
	e := r.ents[id]
	if s, ok := f["status"]; ok {
		e.Status = s.(string)
	}
	if v, ok := f["invoice_id"]; ok {
		id := v.(uuid.UUID)
		e.InvoiceID = &id
	}
	return nil
}

func (r *fakeRepo) LockExamTrial(_ context.Context, schoolID uuid.UUID) (*Entitlement, error) {
	for _, e := range r.ents {
		if e.SchoolID == schoolID && e.Product == product.Exam && e.Source == SourceTrial && e.Status == StatusActive {
			cp := *e
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *fakeRepo) NextSeq(_ context.Context, period string) (int, error) {
	r.seq[period]++
	return r.seq[period], nil
}

func (r *fakeRepo) CreateInvoice(_ context.Context, inv *Invoice) error {
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	cp := *inv
	r.invoices[inv.ID] = &cp
	return nil
}

func (r *fakeRepo) LockInvoice(_ context.Context, id uuid.UUID) (*Invoice, error) {
	inv, ok := r.invoices[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *inv
	return &cp, nil
}

func (r *fakeRepo) UpdateInvoice(_ context.Context, id uuid.UUID, f map[string]any) error {
	inv := r.invoices[id]
	for k, v := range f {
		switch k {
		case "status":
			inv.Status = v.(string)
		case "paid_at":
			t := v.(time.Time)
			inv.PaidAt = &t
		case "provider":
			p := v.(string)
			inv.Provider = &p
		case "provider_ref":
			p := v.(string)
			inv.ProviderRef = &p
		case "voided_at":
			t := v.(time.Time)
			inv.VoidedAt = &t
		}
	}
	return nil
}

func (r *fakeRepo) FindInvoice(_ context.Context, id uuid.UUID) (*InvoiceRow, error) {
	inv, ok := r.invoices[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &InvoiceRow{Invoice: *inv, SchoolName: "Sekolah Uji", Timezone: "Asia/Jakarta"}, nil
}

func (r *fakeRepo) AddonOverlap(_ context.Context, eventID uuid.UUID, ids []uuid.UUID) (bool, error) {
	want := map[uuid.UUID]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, inv := range r.invoices {
		if inv.RefID != eventID || inv.Kind != KindExamAddon || inv.Status != InvoiceUnpaid {
			continue
		}
		var items []Item
		_ = json.Unmarshal(inv.Items, &items)
		for _, it := range items {
			if it.StudentID != nil && want[*it.StudentID] {
				return true, nil
			}
		}
	}
	return false, nil
}

type fakeEvents struct {
	activated []uuid.UUID
	added     map[uuid.UUID][]uuid.UUID
	cancelled []uuid.UUID
}

func (f *fakeEvents) Activate(_ context.Context, id uuid.UUID) error {
	f.activated = append(f.activated, id)
	return nil
}

func (f *fakeEvents) AddParticipants(_ context.Context, id uuid.UUID, ids []uuid.UUID, _ *uuid.UUID) (int, error) {
	f.added[id] = append(f.added[id], ids...)
	return len(ids), nil
}

func (f *fakeEvents) CancelUnpaid(_ context.Context, id uuid.UUID, _ string) error {
	f.cancelled = append(f.cancelled, id)
	return nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fixture struct {
	svc      *Service
	repo     *fakeRepo
	events   *fakeEvents
	clock    *clock.Fake
	school   uuid.UUID
	admin    identity.Identity
	platform identity.Identity
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), events: &fakeEvents{added: map[uuid.UUID][]uuid.UUID{}}, school: uuid.New(),
		clock: clock.NewFake(time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC))}
	f.admin = identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleSchoolAdmin}
	f.platform = identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	f.svc = NewService(f.repo, f.events, noTx{}, f.clock, Options{GracePeriod: 14 * 24 * time.Hour,
		TrialPeriod: 30 * 24 * time.Hour, TrialExamMaxParticipants: 50, DuePeriod: 14 * 24 * time.Hour,
		CacheTTL: time.Hour, FallbackExamPrice: 1234})
	return f
}

func TestIsActiveCoreExamAndCache(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	for _, p := range []string{product.Core, product.Exam} {
		ok, err := f.svc.IsActive(ctx, f.school, p)
		require.NoError(t, err)
		assert.True(t, ok, p)
	}
	ok, _ := f.svc.IsActive(ctx, f.school, "billing")
	assert.False(t, ok, "produk tidak dikenal")

	ok, err := f.svc.IsActive(ctx, f.school, product.Learning)
	require.NoError(t, err)
	assert.False(t, ok, "belum berlangganan")
	calls := f.repo.entCalls
	_, _ = f.svc.IsActive(ctx, f.school, product.Learning)
	assert.Equal(t, calls, f.repo.entCalls, "hasil di-cache")

	// Trial mengosongkan cache.
	require.NoError(t, f.svc.StartTrial(ctx, f.school))
	ok, _ = f.svc.IsActive(ctx, f.school, product.Learning)
	assert.True(t, ok, "trial aktif")
	ok, _ = f.svc.IsActive(ctx, f.school, product.Admin)
	assert.True(t, ok)

	// Trial habis setelah 30 hari.
	f.clock.Advance(31 * 24 * time.Hour)
	f.svc.invalidate()
	ok, _ = f.svc.IsActive(ctx, f.school, product.Learning)
	assert.False(t, ok)
}

func TestMarkPaidIdempotent(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	semEnd := f.clock.Now().Add(60 * 24 * time.Hour)
	ent := &Entitlement{ID: uuid.New(), SchoolID: f.school, Product: product.Learning, Status: StatusPending,
		Source: SourcePayment, ValidFrom: f.clock.Now().Add(-time.Hour), ValidUntil: &semEnd}
	require.NoError(t, f.repo.CreateEntitlement(ctx, ent))
	inv, err := f.svc.newInvoice(ctx, f.school, KindSubscription, ent.ID, 100, 4000,
		[]Item{{Description: "x", Quantity: 100, UnitPrice: 4000, Amount: 400000}})
	require.NoError(t, err)
	assert.Equal(t, "INV/2026/12/0001", inv.Number)
	assert.Equal(t, 400000.0, inv.Amount)
	assert.Equal(t, f.clock.Now().Add(14*24*time.Hour).UTC(), inv.DueAt)

	ok, _ := f.svc.IsActive(ctx, f.school, product.Learning)
	assert.False(t, ok, "pending belum aktif")

	_, err = f.svc.MarkPaidManually(ctx, f.admin, inv.ID, MarkPaidRequest{})
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "hanya platform")

	res, err := f.svc.MarkPaidManually(ctx, f.platform, inv.ID, MarkPaidRequest{ProviderRef: "TRF-1"})
	require.NoError(t, err)
	assert.Equal(t, InvoicePaid, res.Status)
	assert.Equal(t, StatusActive, f.repo.ents[ent.ID].Status)
	ok, _ = f.svc.IsActive(ctx, f.school, product.Learning)
	assert.True(t, ok, "cache dikosongkan setelah lunas")

	// Panggilan kedua (mis. webhook terkirim ulang) tidak menjalankan efek lagi.
	f.repo.ents[ent.ID].Status = StatusCancelled // efek kedua akan gagal bila dijalankan
	already, err := f.svc.MarkPaid(ctx, inv.ID, Payment{Provider: "gateway", ProviderRef: "X", PaidAt: f.clock.Now()})
	require.NoError(t, err)
	assert.True(t, already)
	assert.Equal(t, "TRF-1", *f.repo.invoices[inv.ID].ProviderRef, "data pembayaran pertama dipertahankan")

	// Void hanya untuk invoice belum lunas; invoice void tidak dapat dilunasi.
	_, err = f.svc.Void(ctx, f.platform, inv.ID, VoidRequest{Reason: "salah"})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
	inv2, err := f.svc.newInvoice(ctx, f.school, KindExamEvent, uuid.New(), 1, 0, []Item{{Description: "y"}})
	require.NoError(t, err)
	assert.Equal(t, "INV/2026/12/0002", inv2.Number, "nomor berurutan")
	_, err = f.svc.Void(ctx, f.platform, inv2.ID, VoidRequest{Reason: "batal"})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{inv2.RefID}, f.events.cancelled, "event menunggu bayar ikut batal")
	_, err = f.svc.MarkPaid(ctx, inv2.ID, Payment{Provider: ProviderManual, PaidAt: f.clock.Now()})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
}

func TestMarkPaidExamKinds(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	event := uuid.New()
	inv, err := f.svc.IssueEventInvoice(ctx, EventInvoiceInput{SchoolID: f.school, EventID: event, EventName: "PAS",
		Participants: 10, PricePerParticipant: 2000})
	require.NoError(t, err)
	assert.False(t, inv.Paid)
	assert.Equal(t, 20000.0, inv.Amount)
	_, err = f.svc.MarkPaid(ctx, inv.ID, Payment{Provider: ProviderManual, PaidAt: f.clock.Now()})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{event}, f.events.activated)

	s1, s2 := uuid.New(), uuid.New()
	addon, err := f.svc.IssueAddonInvoice(ctx, AddonInvoiceInput{SchoolID: f.school, EventID: event, EventName: "PAS",
		PricePerParticipant: 2000, Students: []AddonStudent{{ID: s1, Name: "A", NIS: "1"}, {ID: s2, Name: "B", NIS: "2"}}})
	require.NoError(t, err)
	assert.Equal(t, 4000.0, addon.Amount)
	_, err = f.svc.IssueAddonInvoice(ctx, AddonInvoiceInput{SchoolID: f.school, EventID: event, EventName: "PAS",
		PricePerParticipant: 2000, Students: []AddonStudent{{ID: s2, Name: "B", NIS: "2"}}})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "siswa sudah di invoice tambahan yang belum lunas")
	var items []Item
	require.NoError(t, json.Unmarshal(f.repo.invoices[addon.ID].Items, &items))
	require.Len(t, items, 2)
	_, err = f.svc.MarkPaid(ctx, addon.ID, Payment{Provider: ProviderManual, PaidAt: f.clock.Now()})
	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{s1, s2}, f.events.added[event])
}

func TestExamTrialAllowance(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	require.NoError(t, f.svc.StartTrial(ctx, f.school))

	// > 50 peserta: invoice biasa, jatah trial tetap.
	big, err := f.svc.IssueEventInvoice(ctx, EventInvoiceInput{SchoolID: f.school, EventID: uuid.New(), EventName: "A",
		Participants: 51, PricePerParticipant: 2000})
	require.NoError(t, err)
	assert.False(t, big.Paid)
	assert.Equal(t, 102000.0, big.Amount)

	small, err := f.svc.IssueEventInvoice(ctx, EventInvoiceInput{SchoolID: f.school, EventID: uuid.New(), EventName: "B",
		Participants: 50, PricePerParticipant: 2000})
	require.NoError(t, err)
	assert.True(t, small.Paid)
	assert.Equal(t, 0.0, small.UnitPrice)
	got := f.repo.invoices[small.ID]
	assert.Equal(t, InvoicePaid, got.Status)
	assert.Equal(t, 0.0, got.Amount)
	assert.Equal(t, ProviderTrial, *got.Provider)

	// Jatah hanya sekali.
	again, err := f.svc.IssueEventInvoice(ctx, EventInvoiceInput{SchoolID: f.school, EventID: uuid.New(), EventName: "C",
		Participants: 5, PricePerParticipant: 2000})
	require.NoError(t, err)
	assert.False(t, again.Paid)
}

func TestExamPrice(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	price, err := f.svc.ExamPrice(ctx, f.school)
	require.NoError(t, err)
	assert.Equal(t, 1234.0, price, "cadangan konfigurasi bila belum ada paket")
	f.repo.plans[product.Exam] = &Plan{ID: uuid.New(), Product: product.Exam, Price: 2500, IsActive: true,
		Limits: database.JSON(`{"quantity":"participants"}`)}
	price, err = f.svc.ExamPrice(ctx, f.school)
	require.NoError(t, err)
	assert.Equal(t, 2500.0, price, "paket ujian aktif")
}

func TestPlanValidation(t *testing.T) {
	p := &Plan{}
	err := applyPlan(p, PlanRequest{Product: product.Exam, Code: "exam-x", Name: "Ujian", Price: 2000,
		Limits: Limits{Quantity: QuantityFlat}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "ujian harus participants")
	err = applyPlan(p, PlanRequest{Product: product.Learning, Code: "Bad Code", Name: "x", Price: -1})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	require.NoError(t, applyPlan(p, PlanRequest{Product: product.Admin, Code: "Admin-2027", Name: "Adm", Price: 1}))
	assert.Equal(t, "admin-2027", p.Code)
	assert.JSONEq(t, `{"quantity":"flat"}`, string(p.Limits))
}

func TestPDFRenders(t *testing.T) {
	addr := "Jl. Merdeka No. 1 — Kota"
	ref := "TRF-1"
	paid := ts("2026-12-03T03:00:00Z")
	items, _ := json.Marshal([]Item{{Description: "Pembelajaran semester Ganjil 2026/2027 (siswa aktif) dengan uraian yang cukup panjang agar terlipat",
		Quantity: 412, UnitPrice: 4000, Amount: 1648000}})
	row := &InvoiceRow{Invoice: Invoice{Number: "INV/2026/12/0001", Kind: KindSubscription, Quantity: 412,
		UnitPrice: 4000, Amount: 1648000, Status: InvoicePaid, IssuedAt: ts("2026-12-01T01:00:00Z"),
		DueAt: ts("2026-12-15T01:00:00Z"), PaidAt: &paid, ProviderRef: &ref, Items: database.JSON(items)},
		SchoolName: "SMA Negeri 1 Contoh", SchoolAddress: &addr, Timezone: "Asia/Jakarta"}
	data, err := RenderInvoicePDF(row, nil)
	require.NoError(t, err)
	assert.True(t, len(data) > 1000)
	assert.Equal(t, "%PDF", string(data[:4]))
}

// listRepo mencatat filter yang dikirim service ke repository.
type listRepo struct {
	Repository
	got InvoiceFilter
}

func (r *listRepo) ListInvoices(_ context.Context, f InvoiceFilter) ([]InvoiceRow, int64, error) {
	r.got = f
	return []InvoiceRow{}, 0, nil
}

// TestInvoicesEventFilter: filter event diteruskan dan pengguna sekolah tetap dibatasi ke sekolahnya.
func TestInvoicesEventFilter(t *testing.T) {
	repo := &listRepo{}
	svc := NewService(repo, nil, nil, clock.NewFake(time.Now()), Options{})
	school, other, event := uuid.New(), uuid.New(), uuid.New()
	admin := identity.Identity{UserID: uuid.New(), SchoolID: &school, RoleCode: identity.RoleSchoolAdmin}

	_, _, err := svc.Invoices(context.Background(), admin, InvoiceQuery{ExamEventID: &event})
	require.NoError(t, err)
	require.NotNil(t, repo.got.SchoolID)
	assert.Equal(t, school, *repo.got.SchoolID)
	assert.Equal(t, &event, repo.got.ExamEventID)

	// school_id sekolah lain tidak pernah melebarkan cakupan.
	if _, _, err = svc.Invoices(context.Background(), admin, InvoiceQuery{SchoolID: &other, ExamEventID: &event}); err == nil {
		assert.Equal(t, school, *repo.got.SchoolID)
	}

	platform := identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	_, _, err = svc.Invoices(context.Background(), platform, InvoiceQuery{ExamEventID: &event})
	require.NoError(t, err)
	assert.Nil(t, repo.got.SchoolID)
	assert.Equal(t, &event, repo.got.ExamEventID)
}
