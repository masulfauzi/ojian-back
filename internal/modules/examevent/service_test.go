package examevent

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

type fakeRepo struct {
	events   map[uuid.UUID]*Event
	classes  map[uuid.UUID][]uuid.UUID
	students map[uuid.UUID]map[uuid.UUID]*uuid.UUID // event → siswa → invoice
	// classMembers: siswa aktif kelas sasaran (untuk snapshot).
	classMembers []uuid.UUID
	// schoolStudents: siswa aktif sekolah (untuk AddParticipants).
	schoolStudents map[uuid.UUID]bool
	started        int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{events: map[uuid.UUID]*Event{}, classes: map[uuid.UUID][]uuid.UUID{},
		students: map[uuid.UUID]map[uuid.UUID]*uuid.UUID{}, schoolStudents: map[uuid.UUID]bool{}}
}

func (r *fakeRepo) Create(_ context.Context, e *Event) error {
	e.ID = uuid.New()
	cp := *e
	r.events[e.ID] = &cp
	return nil
}

func (r *fakeRepo) row(e *Event) *EventRow {
	return &EventRow{Event: *e, Timezone: "Asia/Jakarta"}
}

func (r *fakeRepo) Find(_ context.Context, schoolID, id uuid.UUID) (*EventRow, error) {
	e, ok := r.events[id]
	if !ok || e.SchoolID != schoolID {
		return nil, ErrNotFound
	}
	return r.row(e), nil
}

func (r *fakeRepo) FindAny(_ context.Context, id uuid.UUID) (*EventRow, error) {
	e, ok := r.events[id]
	if !ok {
		return nil, ErrNotFound
	}
	return r.row(e), nil
}

func (r *fakeRepo) Lock(_ context.Context, id uuid.UUID) (*Event, error) {
	e, ok := r.events[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (r *fakeRepo) List(context.Context, ListFilter) ([]EventRow, int64, error) { return nil, 0, nil }

func (r *fakeRepo) Update(_ context.Context, e *Event) error {
	cp := *e
	r.events[e.ID] = &cp
	return nil
}

func (r *fakeRepo) UpdateFields(_ context.Context, id uuid.UUID, f map[string]any) error {
	e := r.events[id]
	for k, v := range f {
		switch k {
		case "status":
			e.Status = v.(string)
		case "price_per_participant":
			p := v.(float64)
			e.PricePerParticipant = &p
		case "paid_participants":
			e.PaidParticipants = v.(int)
		case "submitted_at":
			t := v.(time.Time)
			e.SubmittedAt = &t
		case "activated_at":
			t := v.(time.Time)
			e.ActivatedAt = &t
		case "cancelled_at":
			t := v.(time.Time)
			e.CancelledAt = &t
		case "cancel_reason":
			r := v.(string)
			e.CancelReason = &r
		}
	}
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(r.events, id)
	return nil
}

func (r *fakeRepo) Classes(_ context.Context, id uuid.UUID) ([]ClassRef, error) {
	out := []ClassRef{}
	for _, c := range r.classes[id] {
		out = append(out, ClassRef{ID: c, Name: "X-1", GradeLevel: 10})
	}
	return out, nil
}

func (r *fakeRepo) ReplaceClasses(_ context.Context, id uuid.UUID, items []EventClass) error {
	r.classes[id] = nil
	for _, c := range items {
		r.classes[id] = append(r.classes[id], c.ClassID)
	}
	return nil
}

func (r *fakeRepo) Counts(_ context.Context, e *Event) (*Counts, error) {
	return &Counts{TargetClasses: len(r.classes[e.ID]), ActiveStudents: len(r.classMembers),
		Registered: len(r.students[e.ID])}, nil
}

func (r *fakeRepo) StartedSchedules(context.Context, uuid.UUID, time.Time) (int, error) {
	return r.started, nil
}

func (r *fakeRepo) SnapshotStudents(_ context.Context, e *Event) (int, error) {
	if len(r.classes[e.ID]) == 0 {
		return 0, nil
	}
	if r.students[e.ID] == nil {
		r.students[e.ID] = map[uuid.UUID]*uuid.UUID{}
	}
	for _, st := range r.classMembers {
		r.students[e.ID][st] = nil
	}
	return len(r.classMembers), nil
}

func (r *fakeRepo) SetInvoice(_ context.Context, eventID, invoiceID uuid.UUID) error {
	for st := range r.students[eventID] {
		inv := invoiceID
		r.students[eventID][st] = &inv
	}
	return nil
}

func (r *fakeRepo) ActiveStudents(_ context.Context, _, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error) {
	out := map[uuid.UUID]*uuid.UUID{}
	for _, id := range ids {
		if r.schoolStudents[id] {
			out[id] = nil
		}
	}
	return out, nil
}

func (r *fakeRepo) AddStudents(_ context.Context, e *Event, students map[uuid.UUID]*uuid.UUID, invoiceID *uuid.UUID) (int, error) {
	if r.students[e.ID] == nil {
		r.students[e.ID] = map[uuid.UUID]*uuid.UUID{}
	}
	n := 0
	for id := range students {
		if _, ok := r.students[e.ID][id]; ok {
			continue
		}
		r.students[e.ID][id] = invoiceID
		n++
	}
	return n, nil
}

func (r *fakeRepo) StudentCount(_ context.Context, id uuid.UUID) (int, error) {
	return len(r.students[id]), nil
}

func (r *fakeRepo) Students(context.Context, uuid.UUID) ([]StudentRow, error) { return nil, nil }

func (r *fakeRepo) CloseExpired(context.Context, time.Time) ([]ClosedEvent, error) { return nil, nil }

func (r *fakeRepo) Registered(_ context.Context, eventID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, id := range ids {
		if _, ok := r.students[eventID][id]; ok {
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *fakeRepo) StudentLabels(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentLabel, error) {
	out := map[uuid.UUID]StudentLabel{}
	for _, id := range ids {
		out[id] = StudentLabel{ID: id, Name: "Siswa", NIS: "N1"}
	}
	return out, nil
}

// UnpaidExpired: tanggal WIB (fixture memakai Asia/Jakarta).
func (r *fakeRepo) UnpaidExpired(_ context.Context, now time.Time) ([]uuid.UUID, error) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	today := date.Of(now.In(loc))
	out := []uuid.UUID{}
	for id, e := range r.events {
		if e.Status == StatusAwaitingPayment && e.EndsOn.Before(today) {
			out = append(out, id)
		}
	}
	return out, nil
}

type fakeCalendar map[uuid.UUID]*SemesterInfo

func (f fakeCalendar) Semester(_ context.Context, _, id uuid.UUID) (*SemesterInfo, error) {
	s, ok := f[id]
	if !ok {
		return nil, apperror.NotFound("Semester tidak ditemukan")
	}
	return s, nil
}

type fakeInvoices struct {
	issued []InvoiceRequest
	addons []AddonInvoiceRequest
	voided []uuid.UUID
	id     uuid.UUID
	// trial: invoice berikutnya langsung lunas dengan harga 0.
	trial bool
}

func (f *fakeInvoices) IssueEventInvoice(_ context.Context, req InvoiceRequest) (*IssuedInvoice, error) {
	f.issued = append(f.issued, req)
	if f.trial {
		f.trial = false
		return &IssuedInvoice{ID: f.id, Paid: true}, nil
	}
	return &IssuedInvoice{ID: f.id, UnitPrice: req.PricePerParticipant, Amount: req.Amount}, nil
}

func (f *fakeInvoices) IssueAddonInvoice(_ context.Context, req AddonInvoiceRequest) (*IssuedInvoice, error) {
	f.addons = append(f.addons, req)
	return &IssuedInvoice{ID: uuid.New(), Number: "INV/2026/11/0002", UnitPrice: req.PricePerParticipant,
		Amount: float64(len(req.Students)) * req.PricePerParticipant}, nil
}

func (f *fakeInvoices) VoidEventInvoices(_ context.Context, id uuid.UUID, _ string) error {
	f.voided = append(f.voided, id)
	return nil
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fixture struct {
	svc      *Service
	repo     *fakeRepo
	invoices *fakeInvoices
	clock    *clock.Fake
	school   uuid.UUID
	admin    identity.Identity
	platform identity.Identity
	semester uuid.UUID
	year     uuid.UUID
	class    uuid.UUID
}

func newFixture() *fixture {
	f := &fixture{repo: newFakeRepo(), invoices: &fakeInvoices{id: uuid.New()}, school: uuid.New(),
		semester: uuid.New(), year: uuid.New(), class: uuid.New()}
	f.admin = identity.Identity{UserID: uuid.New(), SchoolID: &f.school, RoleCode: identity.RoleSchoolAdmin}
	f.platform = identity.Identity{UserID: uuid.New(), RoleCode: identity.RoleSuperAdmin}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	// 1 Nov 2026 08:00 WIB
	f.clock = clock.NewFake(time.Date(2026, 11, 1, 8, 0, 0, 0, loc))
	cal := fakeCalendar{f.semester: {ID: f.semester, AcademicYearID: f.year,
		StartDate: date.MustParse("2026-07-13"), EndDate: date.MustParse("2026-12-19")}}
	f.svc = NewService(f.repo, cal, StaticPrice(2500), f.invoices, noTx{}, f.clock)
	return f
}

func (f *fixture) request() EventRequest {
	return EventRequest{Name: "PAS Ganjil 2026/2027", Category: "final", SemesterID: f.semester,
		StartsOn: "2026-11-23", EndsOn: "2026-12-12", ClassIDs: []uuid.UUID{f.class, f.class}}
}

func TestValidateSpan(t *testing.T) {
	require.NoError(t, ValidateSpan(date.MustParse("2026-11-01"), date.MustParse("2026-11-01")), "satu hari")
	require.NoError(t, ValidateSpan(date.MustParse("2026-11-01"), date.MustParse("2026-12-01")), "31 hari kalender")
	assert.True(t, apperror.HasCode(ValidateSpan(date.MustParse("2026-11-01"), date.MustParse("2026-12-02")),
		apperror.CodeValidation), "32 hari")
	assert.True(t, apperror.HasCode(ValidateSpan(date.MustParse("2026-11-02"), date.MustParse("2026-11-01")),
		apperror.CodeValidation), "selesai sebelum mulai")
	// Melewati pergantian bulan Februari (28 hari) tetap dihitung per hari kalender.
	require.NoError(t, ValidateSpan(date.MustParse("2027-02-01"), date.MustParse("2027-03-03")))
	assert.Error(t, ValidateSpan(date.MustParse("2027-02-01"), date.MustParse("2027-03-04")))
}

func TestEventCreateAndDraftRules(t *testing.T) {
	f := newFixture()
	ctx := context.Background()

	_, err := f.svc.Create(ctx, f.platform, f.request())
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden), "pengguna platform tidak membuat event")

	req := f.request()
	req.EndsOn = "2026-12-24"
	_, err = f.svc.Create(ctx, f.admin, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "melewati akhir semester")

	req = f.request()
	req.StartsOn, req.EndsOn = "2026-11-01", "2026-12-02"
	_, err = f.svc.Create(ctx, f.admin, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "lebih dari 31 hari")

	req = f.request()
	req.SemesterID = uuid.New()
	_, err = f.svc.Create(ctx, f.admin, req)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "semester tidak ditemukan")

	res, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	assert.Equal(t, StatusDraft, res.Status)
	assert.Equal(t, f.year, res.AcademicYearID, "tahun pelajaran dari semester")
	assert.Equal(t, 20, res.Days)
	require.Len(t, res.Classes, 1, "kelas duplikat diabaikan")
	require.NotNil(t, res.Summary)
	assert.Equal(t, 2500.0, res.Summary.PricePerParticipant, "draft memakai harga berlaku")

	// Draft: semua boleh diubah.
	req = f.request()
	req.Category = "midterm"
	req.ClassIDs = []uuid.UUID{uuid.New(), uuid.New()}
	upd, err := f.svc.Update(ctx, f.admin, nil, res.ID, req)
	require.NoError(t, err)
	assert.Equal(t, "midterm", upd.Category)
	assert.Len(t, upd.Classes, 2)

	// Sekolah lain tidak melihat event.
	other := uuid.New()
	_, err = f.svc.Get(ctx, identity.Identity{UserID: uuid.New(), SchoolID: &other}, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeNotFound))

	require.NoError(t, f.svc.Delete(ctx, f.admin, nil, res.ID))
}

func TestEventSubmitSnapshotAndActivate(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	req := f.request()
	req.ClassIDs = nil
	res, err := f.svc.Create(ctx, f.admin, req)
	require.NoError(t, err)

	_, err = f.svc.Submit(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "tanpa kelas sasaran")

	req.ClassIDs = []uuid.UUID{f.class}
	_, err = f.svc.Update(ctx, f.admin, nil, res.ID, req)
	require.NoError(t, err)
	_, err = f.svc.Submit(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeBadRequest), "kelas sasaran tanpa siswa aktif")

	// Tanggal mulai sudah lewat (zona waktu sekolah).
	f.clock.Set(time.Date(2026, 11, 22, 17, 30, 0, 0, time.UTC)) // 23 Nov 00:30 WIB
	f.repo.classMembers = []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	f.repo.events[res.ID].StartsOn = date.MustParse("2026-11-22")
	_, err = f.svc.Submit(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "tanggal mulai lewat")
	f.repo.events[res.ID].StartsOn = date.MustParse("2026-11-23")

	sub, err := f.svc.Submit(ctx, f.admin, nil, res.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingPayment, sub.Status)
	require.NotNil(t, sub.PricePerParticipant)
	assert.Equal(t, 2500.0, *sub.PricePerParticipant)
	assert.NotNil(t, sub.SubmittedAt)
	require.Len(t, f.invoices.issued, 1)
	assert.Equal(t, InvoiceRequest{SchoolID: f.school, EventID: res.ID, EventName: res.Name, Participants: 3,
		PricePerParticipant: 2500, Amount: 7500}, f.invoices.issued[0])
	for _, inv := range f.repo.students[res.ID] {
		require.NotNil(t, inv)
		assert.Equal(t, f.invoices.id, *inv, "peserta snapshot terhubung ke invoice")
	}
	assert.Equal(t, 3, sub.Summary.RegisteredParticipants)
	assert.Equal(t, 7500.0, sub.Summary.EstimatedAmount)
	assert.Equal(t, 0, sub.PaidParticipants, "belum dibayar")

	_, err = f.svc.Submit(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "hanya draft")

	// Setelah diajukan: jenis/semester/kelas terkunci, tanggal tidak dapat digeser, nama boleh.
	locked := f.request()
	locked.ClassIDs = []uuid.UUID{f.class}
	locked.Category = "midterm"
	_, err = f.svc.Update(ctx, f.admin, nil, res.ID, locked)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation))
	locked = f.request()
	locked.ClassIDs = []uuid.UUID{f.class}
	locked.EndsOn = "2026-12-13"
	_, err = f.svc.Update(ctx, f.admin, nil, res.ID, locked)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "tanggal saat awaiting_payment")
	locked.EndsOn = "2026-12-12"
	locked.Name = "PAS Ganjil (revisi)"
	renamed, err := f.svc.Update(ctx, f.admin, nil, res.ID, locked)
	require.NoError(t, err)
	assert.Equal(t, "PAS Ganjil (revisi)", renamed.Name)

	// Aktivasi manual hanya untuk pengguna platform.
	_, err = f.svc.ActivateManually(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeForbidden))
	act, err := f.svc.ActivateManually(ctx, f.platform, &f.school, res.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusActive, act.Status)
	assert.Equal(t, 3, act.PaidParticipants)
	assert.True(t, apperror.HasCode(f.svc.Activate(ctx, res.ID), apperror.CodeConflict), "sudah aktif")

	// Tidak dapat dibatalkan/dihapus setelah aktif.
	_, err = f.svc.Cancel(ctx, f.admin, nil, res.ID)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))
	assert.True(t, apperror.HasCode(f.svc.Delete(ctx, f.admin, nil, res.ID), apperror.CodeConflict))

	// Aktif: tanggal boleh digeser selama belum ada jadwal yang dimulai, tetap ≤ 31 hari.
	shift := f.request()
	shift.ClassIDs = []uuid.UUID{f.class}
	shift.Name = renamed.Name
	shift.StartsOn, shift.EndsOn = "2026-11-24", "2026-12-15"
	f.repo.started = 1
	_, err = f.svc.Update(ctx, f.admin, nil, res.ID, shift)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "sudah ada jadwal dimulai")
	f.repo.started = 0
	shift.EndsOn = "2026-12-25"
	_, err = f.svc.Update(ctx, f.admin, nil, res.ID, shift)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "lebih dari 31 hari / di luar semester")
	shift.EndsOn = "2026-12-15"
	moved, err := f.svc.Update(ctx, f.admin, nil, res.ID, shift)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-24", moved.StartsOn.String())

	// Peserta tambahan (fase penagihan).
	extra, inactive := uuid.New(), uuid.New()
	f.repo.schoolStudents[extra] = true
	_, err = f.svc.AddParticipants(ctx, res.ID, []uuid.UUID{extra, inactive}, nil)
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "siswa tidak aktif")
	inv := uuid.New()
	n, err := f.svc.AddParticipants(ctx, res.ID, []uuid.UUID{extra, extra}, &inv)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, 4, f.repo.events[res.ID].PaidParticipants)
}

func TestEventCancel(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	f.repo.classMembers = []uuid.UUID{uuid.New()}

	draft, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	c, err := f.svc.Cancel(ctx, f.admin, nil, draft.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusCancelled, c.Status)
	assert.Empty(t, f.invoices.voided, "draft belum punya invoice")
	_, err = f.svc.Update(ctx, f.admin, nil, draft.ID, f.request())
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict))

	sub, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	_, err = f.svc.Submit(ctx, f.admin, nil, sub.ID)
	require.NoError(t, err)
	_, err = f.svc.Cancel(ctx, f.admin, nil, sub.ID)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{sub.ID}, f.invoices.voided)
	_, err = f.svc.AddParticipants(ctx, sub.ID, []uuid.UUID{uuid.New()}, nil)
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "hanya event aktif")
}

func TestEventSubmitTrialActivatesImmediately(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	f.repo.classMembers = []uuid.UUID{uuid.New(), uuid.New()}
	f.invoices.trial = true

	ev, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	sub, err := f.svc.Submit(ctx, f.admin, nil, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusActive, sub.Status, "invoice trial lunas → langsung aktif")
	require.NotNil(t, sub.PricePerParticipant)
	assert.Equal(t, 0.0, *sub.PricePerParticipant, "harga terkunci = harga invoice trial")
	assert.Equal(t, 2, sub.PaidParticipants)
	assert.NotNil(t, sub.ActivatedAt)
}

func TestEventRequestParticipants(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	member := uuid.New()
	f.repo.classMembers = []uuid.UUID{member}

	ev, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	_, err = f.svc.Submit(ctx, f.admin, nil, ev.ID)
	require.NoError(t, err)
	extra := uuid.New()
	f.repo.schoolStudents[extra], f.repo.schoolStudents[member] = true, true

	_, err = f.svc.RequestParticipants(ctx, f.admin, nil, ev.ID, AddParticipantsRequest{StudentIDs: []uuid.UUID{extra}})
	assert.True(t, apperror.HasCode(err, apperror.CodeConflict), "event belum aktif")
	require.NoError(t, f.svc.Activate(ctx, ev.ID))

	_, err = f.svc.RequestParticipants(ctx, f.admin, nil, ev.ID, AddParticipantsRequest{StudentIDs: []uuid.UUID{member}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "sudah peserta")
	_, err = f.svc.RequestParticipants(ctx, f.admin, nil, ev.ID, AddParticipantsRequest{StudentIDs: []uuid.UUID{uuid.New()}})
	assert.True(t, apperror.HasCode(err, apperror.CodeValidation), "bukan siswa aktif")

	res, err := f.svc.RequestParticipants(ctx, f.admin, nil, ev.ID, AddParticipantsRequest{StudentIDs: []uuid.UUID{extra, extra}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Participants)
	assert.Equal(t, 2500.0, res.PricePerParticipant, "harga terkunci event")
	assert.Equal(t, 2500.0, res.Amount)
	require.Len(t, f.invoices.addons, 1)
	assert.Equal(t, extra, f.invoices.addons[0].Students[0].ID)
	assert.Equal(t, 1, f.repo.events[ev.ID].PaidParticipants, "belum ditambahkan sebelum lunas")
}

func TestEventCancelUnpaidExpired(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	f.repo.classMembers = []uuid.UUID{uuid.New()}

	unpaid, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	_, err = f.svc.Submit(ctx, f.admin, nil, unpaid.ID)
	require.NoError(t, err)
	paid, err := f.svc.Create(ctx, f.admin, f.request())
	require.NoError(t, err)
	_, err = f.svc.Submit(ctx, f.admin, nil, paid.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.Activate(ctx, paid.ID))

	// 12 Des 23:00 WIB: hari terakhir event, belum lewat.
	f.clock.Set(time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC))
	n, err := f.svc.CancelUnpaidExpired(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	f.clock.Set(time.Date(2026, 12, 12, 17, 30, 0, 0, time.UTC)) // 13 Des 00:30 WIB
	n, err = f.svc.CancelUnpaidExpired(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	e := f.repo.events[unpaid.ID]
	assert.Equal(t, StatusCancelled, e.Status)
	require.NotNil(t, e.CancelReason)
	assert.Equal(t, ReasonUnpaidExpired, *e.CancelReason)
	assert.Equal(t, []uuid.UUID{unpaid.ID}, f.invoices.voided)
	assert.Equal(t, StatusActive, f.repo.events[paid.ID].Status, "event lunas tidak tersentuh")

	// CancelUnpaid tidak mengubah event yang sudah aktif.
	require.NoError(t, f.svc.CancelUnpaid(ctx, paid.ID, "x"))
	assert.Equal(t, StatusActive, f.repo.events[paid.ID].Status)
}
