package billing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/cache"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// ExamEvents adalah kebutuhan modul billing terhadap event ujian (modul examevent, lewat adapter).
// Semua method ikut transaksi pemanggil.
type ExamEvents interface {
	// Activate: awaiting_payment → active setelah invoice event lunas.
	Activate(ctx context.Context, eventID uuid.UUID) error
	// AddParticipants menambah peserta setelah invoice tambahan lunas.
	AddParticipants(ctx context.Context, eventID uuid.UUID, studentIDs []uuid.UUID, invoiceID *uuid.UUID) (int, error)
	// CancelUnpaid membatalkan event yang masih menunggu pembayaran (no-op untuk status lain).
	CancelUnpaid(ctx context.Context, eventID uuid.UUID, reason string) error
}

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Options adalah aturan penagihan yang bisa dikonfigurasi.
type Options struct {
	// GracePeriod: masa tenggang produk semester sejak awal semester.
	GracePeriod time.Duration
	// TrialPeriod: lama trial administrasi + pembelajaran saat pendaftaran mandiri.
	TrialPeriod time.Duration
	// TrialExamMaxParticipants: batas peserta event ujian gratis (jatah trial).
	TrialExamMaxParticipants int
	// DuePeriod: jatuh tempo invoice sejak terbit.
	DuePeriod time.Duration
	// CacheTTL: umur cache status produk (IsActive).
	CacheTTL time.Duration
	// FallbackExamPrice: harga per peserta bila belum ada paket ujian aktif.
	FallbackExamPrice float64
}

type cacheKey struct {
	school  uuid.UUID
	product string
}

// Service berisi logika paket, entitlement, dan invoice.
type Service struct {
	repo   Repository
	events ExamEvents
	tx     Transactor
	clock  clock.Clock
	opts   Options
	cache  *cache.Cache[cacheKey, bool]
	audit  audit.Recorder
}

func NewService(repo Repository, events ExamEvents, tx Transactor, clk clock.Clock, opts Options) *Service {
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = time.Minute
	}
	return &Service{repo: repo, events: events, tx: tx, clock: clk, opts: opts, cache: cache.New[cacheKey, bool](ttl),
		audit: audit.Nop{}}
}

// ---- status produk ----

// IsActive bernilai true bila sekolah boleh menulis data produk (core dan ujian selalu true; ujian
// dikunci per event). Hasil di-cache singkat; perubahan entitlement lewat service ini mengosongkan cache.
func (s *Service) IsActive(ctx context.Context, schoolID uuid.UUID, prod string) (bool, error) {
	if prod == product.Core || prod == product.Exam {
		return true, nil
	}
	if !product.Valid(prod) {
		return false, nil
	}
	key := cacheKey{school: schoolID, product: prod}
	if v, ok := s.cache.Get(key); ok {
		return v, nil
	}
	st, err := s.state(ctx, schoolID, prod)
	if err != nil {
		return false, err
	}
	s.cache.Set(key, st.Active)
	return st.Active, nil
}

func (s *Service) state(ctx context.Context, schoolID uuid.UUID, prod string) (ProductState, error) {
	ents, err := s.repo.EntitlementsFor(ctx, schoolID, prod)
	if err != nil {
		return ProductState{}, err
	}
	var start *time.Time
	if hadNonTrial(ents) {
		sem, err := s.repo.ActiveSemester(ctx, schoolID)
		if err != nil {
			return ProductState{}, err
		}
		if sem != nil {
			from, _ := SemesterWindow(sem.StartDate, sem.EndDate, sem.Timezone)
			start = &from
		}
	}
	return Evaluate(s.clock.Now(), ents, start, s.opts.GracePeriod), nil
}

func hadNonTrial(ents []Entitlement) bool {
	for _, e := range ents {
		if e.Source != SourceTrial {
			return true
		}
	}
	return false
}

// invalidate mengosongkan cache status produk (setelah entitlement berubah).
func (s *Service) invalidate() { s.cache.Clear() }

// Products menampilkan status setiap produk untuk sekolah.
func (s *Service) Products(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) ([]ProductStatusResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.repo.ActiveSemester(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := []ProductStatusResponse{{Product: product.Core, Active: true, State: StateFree}}
	for _, prod := range []string{product.Admin, product.Learning} {
		st, err := s.state(ctx, schoolID, prod)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		res := ProductStatusResponse{Product: prod, Active: st.Active, State: st.State, GraceUntil: st.GraceUntil}
		if st.Current != nil {
			res.ValidUntil = st.Current.ValidUntil
			cur, err := s.entitlementResponse(ctx, st.Current.ID)
			if err != nil {
				return nil, err
			}
			res.Current = cur
		}
		if sem != nil {
			pending, err := s.repo.PendingSubscription(ctx, schoolID, prod, sem.ID)
			if err != nil {
				return nil, apperror.Internal(err)
			}
			if pending != nil {
				p, err := s.entitlementResponse(ctx, pending.ID)
				if err != nil {
					return nil, err
				}
				res.Pending = p
			}
		}
		if res.Plan, err = s.activePlanResponse(ctx, prod); err != nil {
			return nil, err
		}
		out = append(out, res)
	}
	trial, err := s.repo.HasExamTrial(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	exam := ProductStatusResponse{Product: product.Exam, Active: true, State: StatePerEvent, ExamTrialAvailable: trial}
	if trial {
		exam.ExamTrialMaxParticipants = s.opts.TrialExamMaxParticipants
	}
	if exam.Plan, err = s.activePlanResponse(ctx, product.Exam); err != nil {
		return nil, err
	}
	return append(out, exam), nil
}

func (s *Service) activePlanResponse(ctx context.Context, prod string) (*PlanResponse, error) {
	p, err := s.repo.ActivePlan(ctx, prod)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toPlanResponse(p)
	return &res, nil
}

// Entitlements menampilkan entitlement sekolah (milik sendiri; platform wajib school_id).
func (s *Service) Entitlements(ctx context.Context, actor identity.Identity, q EntitlementQuery) ([]EntitlementResponse, pagination.Meta, error) {
	if !actor.IsPlatform() || q.SchoolID != nil {
		schoolID, err := actor.SchoolScope(q.SchoolID)
		if err != nil {
			return nil, pagination.Meta{}, err
		}
		q.SchoolID = &schoolID
	}
	p := pagination.New(q.Page, q.Limit)
	rows, total, err := s.repo.ListEntitlements(ctx, EntitlementFilter{SchoolID: q.SchoolID, Product: q.Product,
		Status: q.Status, Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]EntitlementResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toEntitlementResponse(&rows[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) entitlementResponse(ctx context.Context, id uuid.UUID) (*EntitlementResponse, error) {
	row, err := s.repo.FindEntitlement(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	res := toEntitlementResponse(row)
	return &res, nil
}

// ---- langganan semester ----

// RequestSubscription: sekolah mengajukan langganan semester (entitlement pending + invoice unpaid).
// Kuantitas mengikuti limits paket aktif: active_students = siswa aktif sekolah saat ini (minimal
// min_quantity), flat = 1.
func (s *Service) RequestSubscription(ctx context.Context, actor identity.Identity, req SubscriptionRequest) (*SubscriptionResponse, error) {
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Langganan diajukan oleh pengguna sekolah; pengguna platform memakai pemberian manual")
	}
	if req.Product != product.Admin && req.Product != product.Learning {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "product", Message: "harus admin atau learning"}})
	}
	schoolID := *actor.SchoolID
	sem, err := s.semesterFor(ctx, schoolID, req.SemesterID)
	if err != nil {
		return nil, err
	}
	from, until := SemesterWindow(sem.StartDate, sem.EndDate, sem.Timezone)
	now := s.clock.Now()
	if !now.Before(until) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "semester sudah berakhir"}})
	}
	plan, err := s.repo.ActivePlan(ctx, req.Product)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.Conflict("Belum ada paket aktif untuk produk ini; hubungi pengelola platform")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	limits, err := ParseLimits(plan.Limits)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	students := 0
	if limits.Quantity == QuantityActiveStudents {
		if students, err = s.repo.ActiveStudentCount(ctx, schoolID); err != nil {
			return nil, apperror.Internal(err)
		}
	}
	qty := limits.QuantityFor(students)
	label := semesterLabel(sem.Term, sem.AcademicYearName)
	desc := plan.Name + " — semester " + label
	if limits.Quantity == QuantityActiveStudents {
		desc += " (siswa aktif)"
	}

	var entID, invID uuid.UUID
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		ent := &Entitlement{SchoolID: schoolID, Product: req.Product, PlanID: &plan.ID, SemesterID: &sem.ID,
			ValidFrom: from, ValidUntil: &until, Status: StatusPending, Source: SourcePayment, CreatedBy: &actor.UserID}
		ent.ID = uuid.New()
		inv, err := s.newInvoice(ctx, schoolID, KindSubscription, ent.ID, qty, plan.Price,
			[]Item{{Description: desc, Quantity: qty, UnitPrice: plan.Price, Amount: Amount(qty, plan.Price)}})
		if err != nil {
			return err
		}
		ent.InvoiceID = &inv.ID
		if err := s.repo.CreateEntitlement(ctx, ent); err != nil {
			if errors.Is(err, ErrDuplicate) {
				return apperror.Conflict("Sudah ada langganan menunggu pembayaran atau aktif untuk produk dan semester ini")
			}
			return err
		}
		entID, invID = ent.ID, inv.ID
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	ent, err := s.entitlementResponse(ctx, entID)
	if err != nil {
		return nil, err
	}
	inv, err := s.invoiceResponse(ctx, invID)
	if err != nil {
		return nil, err
	}
	return &SubscriptionResponse{Entitlement: *ent, Invoice: *inv}, nil
}

func (s *Service) semesterFor(ctx context.Context, schoolID uuid.UUID, id *uuid.UUID) (*SemesterRef, error) {
	if id == nil {
		sem, err := s.repo.ActiveSemester(ctx, schoolID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if sem == nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "semester_id",
				Message: "sekolah belum punya semester aktif; pilih semester"}})
		}
		return sem, nil
	}
	sem, err := s.repo.Semester(ctx, schoolID, *id)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "semester tidak ditemukan"}})
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return sem, nil
}

// ---- trial ----

// StartTrial memberi trial sekolah baru: administrasi + pembelajaran selama TrialPeriod dan satu
// jatah event ujian gratis (maks. TrialExamMaxParticipants peserta). Dipanggil di dalam transaksi
// pendaftaran sekolah.
func (s *Service) StartTrial(ctx context.Context, schoolID uuid.UUID) error {
	now := s.clock.Now().UTC()
	until := now.Add(s.opts.TrialPeriod)
	note := "Trial pendaftaran sekolah"
	for _, prod := range []string{product.Admin, product.Learning} {
		var planID *uuid.UUID
		if p, err := s.repo.ActivePlan(ctx, prod); err == nil {
			planID = &p.ID
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		e := &Entitlement{SchoolID: schoolID, Product: prod, PlanID: planID, ValidFrom: now, ValidUntil: &until,
			Status: StatusActive, Source: SourceTrial, Notes: &note}
		if err := s.repo.CreateEntitlement(ctx, e); err != nil {
			return err
		}
	}
	examNote := "Jatah trial: 1 event ujian gratis"
	e := &Entitlement{SchoolID: schoolID, Product: product.Exam, ValidFrom: now, Status: StatusActive,
		Source: SourceTrial, Notes: &examNote}
	if err := s.repo.CreateEntitlement(ctx, e); err != nil {
		return err
	}
	s.invalidate()
	return nil
}

// ---- invoice: baca ----

// Invoices menampilkan invoice. Pengguna sekolah: invoice sekolahnya. Platform: semua sekolah
// (filter school_id opsional).
func (s *Service) Invoices(ctx context.Context, actor identity.Identity, q InvoiceQuery) ([]InvoiceResponse, pagination.Meta, error) {
	if !actor.IsPlatform() {
		schoolID, err := actor.SchoolScope(q.SchoolID)
		if err != nil {
			return nil, pagination.Meta{}, err
		}
		q.SchoolID = &schoolID
	}
	f := InvoiceFilter{SchoolID: q.SchoolID, Status: q.Status, Kind: q.Kind, ExamEventID: q.ExamEventID,
		Search: strings.TrimSpace(q.Search)}
	if q.From != "" {
		d, err := date.Parse(q.From)
		if err != nil {
			return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "from", Message: "format tanggal YYYY-MM-DD"}})
		}
		from, _ := SemesterWindow(d, d, "Asia/Jakarta")
		f.From = &from
	}
	if q.To != "" {
		d, err := date.Parse(q.To)
		if err != nil {
			return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "to", Message: "format tanggal YYYY-MM-DD"}})
		}
		_, to := SemesterWindow(d, d, "Asia/Jakarta")
		f.To = &to
	}
	p := pagination.New(q.Page, q.Limit)
	f.Offset, f.Limit = p.Offset(), p.Limit
	rows, total, err := s.repo.ListInvoices(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]InvoiceResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toInvoiceResponse(&rows[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

// Invoice menampilkan detail invoice; pengguna sekolah hanya invoice sekolahnya.
func (s *Service) Invoice(ctx context.Context, actor identity.Identity, id uuid.UUID) (*InvoiceResponse, error) {
	row, err := s.findInvoice(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	res := toInvoiceResponse(row)
	return &res, nil
}

func (s *Service) findInvoice(ctx context.Context, actor identity.Identity, id uuid.UUID) (*InvoiceRow, error) {
	row, err := s.repo.FindInvoice(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	if !actor.CanAccessSchool(&row.SchoolID) {
		return nil, apperror.NotFound("Invoice tidak ditemukan")
	}
	return row, nil
}

func (s *Service) invoiceResponse(ctx context.Context, id uuid.UUID) (*InvoiceResponse, error) {
	row, err := s.repo.FindInvoice(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	res := toInvoiceResponse(row)
	return &res, nil
}

// ---- invoice: terbit ----

// newInvoice menerbitkan invoice unpaid bernomor urut. Harus dipanggil di dalam transaksi.
func (s *Service) newInvoice(ctx context.Context, schoolID uuid.UUID, kind string, refID uuid.UUID, qty int,
	unitPrice float64, items []Item) (*Invoice, error) {
	now := s.clock.Now().UTC()
	seq, err := s.repo.NextSeq(ctx, InvoicePeriod(now))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	inv := &Invoice{SchoolID: schoolID, Number: FormatNumber(InvoicePeriod(now), seq), Kind: kind, RefID: refID,
		Quantity: qty, UnitPrice: unitPrice, Amount: sumItems(items), Status: InvoiceUnpaid, IssuedAt: now,
		DueAt: now.Add(s.opts.DuePeriod), Items: database.JSON(raw)}
	if err := s.repo.CreateInvoice(ctx, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

func sumItems(items []Item) float64 {
	total := 0.0
	for _, it := range items {
		total += it.Amount
	}
	return Amount(1, total)
}

// ---- mapping ----

func toPlanResponse(p *Plan) PlanResponse {
	limits, _ := ParseLimits(p.Limits)
	return PlanResponse{ID: p.ID, Product: p.Product, Code: p.Code, Name: p.Name, Description: p.Description,
		BillingMode: p.BillingMode, Price: p.Price, Limits: limits, IsActive: p.IsActive,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func toEntitlementResponse(r *EntitlementRow) EntitlementResponse {
	loc := location(r.Timezone)
	res := EntitlementResponse{ID: r.ID, SchoolID: r.SchoolID, SchoolName: r.SchoolName, Product: r.Product,
		PlanID: r.PlanID, PlanName: r.PlanName, SemesterID: r.SemesterID, ValidFrom: r.ValidFrom.In(loc),
		ValidUntil: inLoc(r.ValidUntil, loc), Status: r.Status, Source: r.Source, InvoiceID: r.InvoiceID,
		Notes: r.Notes, CreatedAt: r.CreatedAt.In(loc)}
	if r.SemesterTerm != nil && r.AcademicYearName != nil {
		l := semesterLabel(*r.SemesterTerm, *r.AcademicYearName)
		res.SemesterLabel = &l
	}
	return res
}

func toInvoiceResponse(r *InvoiceRow) InvoiceResponse {
	loc := location(r.Timezone)
	items := []Item{}
	_ = json.Unmarshal(r.Items, &items)
	return InvoiceResponse{ID: r.ID, SchoolID: r.SchoolID, SchoolName: r.SchoolName, Number: r.Number, Kind: r.Kind,
		RefID: r.RefID, Quantity: r.Quantity, UnitPrice: r.UnitPrice, Amount: r.Amount, Status: r.Status,
		IssuedAt: r.IssuedAt.In(loc), DueAt: r.DueAt.In(loc), PaidAt: inLoc(r.PaidAt, loc), PaidBy: r.PaidBy,
		Provider: r.Provider, ProviderRef: r.ProviderRef, VoidedAt: inLoc(r.VoidedAt, loc), VoidReason: r.VoidReason,
		Notes: r.Notes, Items: items}
}

func semesterLabel(term int16, year string) string {
	if term == 2 {
		return "Genap " + year
	}
	return "Ganjil " + year
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func mapError(err error) error {
	var ae *apperror.Error
	var ge *GuardError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ae):
		return ae
	case errors.As(err, &ge):
		return apperror.Conflict(ge.Message)
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Data penagihan tidak ditemukan")
	case errors.Is(err, ErrDuplicate):
		return apperror.Conflict("Data penagihan sudah ada")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Data penagihan masih dipakai")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data penagihan tidak konsisten dengan data sekolah")
	default:
		return apperror.Internal(err)
	}
}
