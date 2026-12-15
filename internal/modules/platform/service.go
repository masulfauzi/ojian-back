package platform

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

const (
	// consoleTZ: zona waktu tampilan konsol (tanggal kalender, bulan, semester).
	consoleTZ = "Asia/Jakarta"
	// MaxCalendarDays: rentang maksimum kalender ujian.
	MaxCalendarDays = 92
	// expiringWindow: horizon langganan yang akan berakhir dan event mendatang di dasbor.
	expiringWindow = 30 * 24 * time.Hour
	detailInvoices = 50
	detailEvents   = 10
	expiringLimit  = 100
	sourceTrial    = "trial"
)

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi logika konsol platform (hanya super admin platform). Data dibaca lintas sekolah
// langsung dari tabel; perubahan (aktif/nonaktif sekolah) dicatat di audit log.
type Service struct {
	repo  Repository
	tx    Transactor
	clock clock.Clock
	audit audit.Recorder
	loc   *time.Location
}

func NewService(repo Repository, tx Transactor, clk clock.Clock, rec audit.Recorder) *Service {
	loc, err := time.LoadLocation(consoleTZ)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	return &Service{repo: repo, tx: tx, clock: clk, audit: audit.OrNop(rec), loc: loc}
}

func requirePlatform(actor identity.Identity) error {
	if !actor.IsPlatform() || actor.IsImpersonated() {
		return apperror.Forbidden("Konsol platform hanya untuk pengguna platform")
	}
	return nil
}

// ---- sekolah ----

var trialFilters = map[string]bool{"": true, "active": true, "expired": true, "none": true}

func (s *Service) Schools(ctx context.Context, actor identity.Identity, q SchoolQuery) ([]SchoolSummary, pagination.Meta, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, pagination.Meta{}, err
	}
	var fields []apperror.FieldError
	if q.Product != "" && !product.IsPaid(q.Product) {
		fields = append(fields, apperror.FieldError{Field: "product", Message: "harus admin, learning, atau exam"})
	}
	if !trialFilters[q.Trial] {
		fields = append(fields, apperror.FieldError{Field: "trial", Message: "harus active, expired, atau none"})
	}
	if _, ok := schoolSorts[q.Sort]; !ok {
		fields = append(fields, apperror.FieldError{Field: "sort", Message: "harus name, newest, last_activity, unpaid, atau students"})
	}
	if len(fields) > 0 {
		return nil, pagination.Meta{}, apperror.Validation(fields)
	}
	p := pagination.New(q.Page, q.Limit)
	now := s.clock.Now().UTC()
	rows, total, err := s.repo.ListSchools(ctx, SchoolFilter{Search: strings.TrimSpace(q.Search), IsActive: q.IsActive,
		Product: q.Product, Trial: q.Trial, HasUnpaid: q.HasUnpaid, Sort: q.Sort, Now: now,
		Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out, err := s.summaries(ctx, rows, now)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) summaries(ctx context.Context, rows []SchoolRow, now time.Time) ([]SchoolSummary, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	ents, err := s.repo.Entitlements(ctx, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	bySchool := map[uuid.UUID][]EntitlementRow{}
	for _, e := range ents {
		bySchool[e.SchoolID] = append(bySchool[e.SchoolID], e)
	}
	out := make([]SchoolSummary, 0, len(rows))
	for i := range rows {
		out = append(out, s.summary(&rows[i], bySchool[rows[i].ID], now))
	}
	return out, nil
}

func (s *Service) summary(r *SchoolRow, ents []EntitlementRow, now time.Time) SchoolSummary {
	products, trial := Summarize(ents, now, s.loc)
	return SchoolSummary{ID: r.ID, Code: r.Code, NPSN: r.NPSN, Name: r.Name, EducationLevel: r.EducationLevel,
		City: r.City, Province: r.Province, IsActive: r.IsActive, CreatedAt: r.CreatedAt, Products: products,
		Trial: trial, Students: r.Students, Teachers: r.Teachers, LastActivityAt: r.LastActivityAt,
		UnpaidInvoices: r.UnpaidInvoices, UnpaidTotal: r.UnpaidTotal}
}

// Summarize menurunkan produk aktif dan status trial dari entitlement sebuah sekolah pada saat now.
// Satu baris per produk: berbayar/manual selalu mengalahkan trial, lalu yang berakhir paling akhir.
// Trial berstatus active hanya bila masih menentukan status suatu produk; trial yang tertutup
// langganan berbayar/manual dilaporkan expired (sama dengan filter dan dasbor, lihat effectiveTrial).
// Jatah trial ujian tidak dihitung sebagai produk aktif melainkan ExamTrialAvailable.
func Summarize(ents []EntitlementRow, now time.Time, loc *time.Location) ([]ProductStatus, TrialStatus) {
	trial := TrialStatus{Status: "none"}
	best := map[string]*EntitlementRow{}
	for i := range ents {
		e := &ents[i]
		if e.Product == product.Exam && e.Source == sourceTrial {
			trial.ExamTrialAvailable = e.Status == "active"
			continue
		}
		if e.Source == sourceTrial {
			trial.Status = "expired"
		}
		if e.Status != "active" || e.ValidFrom.After(now) || (e.ValidUntil != nil && !e.ValidUntil.After(now)) {
			continue
		}
		if cur, ok := best[e.Product]; !ok || outranks(e, cur) {
			best[e.Product] = e
		}
	}
	for _, e := range best {
		if e.Source != sourceTrial {
			continue
		}
		if trial.Status != "active" || (trial.EndsAt != nil && later(e.ValidUntil, trial.EndsAt)) {
			trial.EndsAt = inLoc(e.ValidUntil, loc)
		}
		trial.Status = "active"
	}
	products := make([]ProductStatus, 0, len(best))
	for _, p := range paidProducts {
		e, ok := best[p]
		if !ok {
			continue
		}
		ps := ProductStatus{Product: p, Source: e.Source, ValidFrom: e.ValidFrom.In(loc), ValidUntil: inLoc(e.ValidUntil, loc)}
		if e.ValidUntil != nil {
			d := int(math.Ceil(e.ValidUntil.Sub(now).Hours() / 24))
			ps.DaysLeft = &d
		}
		products = append(products, ps)
	}
	return products, trial
}

// outranks: a lebih diutamakan daripada b di antara entitlement yang sama-sama berlaku (aturan yang
// sama dengan billing.Evaluate).
func outranks(a, b *EntitlementRow) bool {
	if aTrial, bTrial := a.Source == sourceTrial, b.Source == sourceTrial; aTrial != bTrial {
		return bTrial
	}
	return later(a.ValidUntil, b.ValidUntil)
}

func later(a, b *time.Time) bool {
	switch {
	case a == nil:
		return b != nil
	case b == nil:
		return false
	default:
		return a.After(*b)
	}
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func (s *Service) School(ctx context.Context, actor identity.Identity, id uuid.UUID) (*SchoolDetail, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	rows, _, err := s.repo.ListSchools(ctx, SchoolFilter{ID: &id, Now: now})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if len(rows) == 0 {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	row := &rows[0]
	ents, err := s.repo.Entitlements(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	invoices, err := s.repo.Invoices(ctx, id, detailInvoices)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	counts, err := s.repo.EventStatusCounts(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	events, err := s.repo.Events(ctx, &id, nil, nil, nil, detailEvents)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	local := now.In(s.loc)
	yearStart := time.Date(local.Year(), 1, 1, 0, 0, 0, 0, s.loc)
	usage, err := s.repo.Usage(ctx, id, yearStart, yearStart.AddDate(1, 0, 0))
	if err != nil {
		return nil, apperror.Internal(err)
	}

	res := &SchoolDetail{SchoolSummary: s.summary(row, ents, now), Timezone: row.Timezone,
		Entitlements: make([]EntitlementItem, 0, len(ents)), Invoices: make([]InvoiceItem, 0, len(invoices)),
		ExamEvents: EventsSummary{ByStatus: counts, Recent: toEvents(events)},
		Usage: UsageResponse{Year: local.Year(), ActiveStudents: usage.ActiveStudents, Teachers: usage.Teachers,
			Users: usage.Users, EventsThisYear: usage.EventsThisYear, ParticipantsBilled: usage.ParticipantsBilled,
			PaidThisYear: usage.PaidThisYear}}
	for i := range ents {
		res.Entitlements = append(res.Entitlements, s.toEntitlement(&ents[i]))
	}
	for _, inv := range invoices {
		res.Invoices = append(res.Invoices, InvoiceItem{ID: inv.ID, Number: inv.Number, Kind: inv.Kind, Product: inv.Product,
			Amount: inv.Amount, Status: inv.Status, IssuedAt: inv.IssuedAt, DueAt: inv.DueAt, PaidAt: inv.PaidAt})
	}
	return res, nil
}

// UpdateSchool mengaktifkan atau menonaktifkan sekolah (pengguna sekolah nonaktif tidak dapat login
// maupun refresh token). Idempoten: tanpa perubahan tidak dicatat.
func (s *Service) UpdateSchool(ctx context.Context, actor identity.Identity, id uuid.UUID, req UpdateSchoolRequest) (*SchoolDetail, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	active := *req.IsActive
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		sc, err := s.repo.LockSchool(ctx, id)
		if err != nil {
			return err
		}
		if sc.IsActive == active {
			return nil
		}
		if err := s.repo.SetSchoolActive(ctx, id, active); err != nil {
			return err
		}
		action := "school.deactivate"
		if active {
			action = "school.activate"
		}
		return s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(id), Action: action, EntityType: "school",
			EntityID: audit.ID(id), Changes: map[string]any{"name": sc.Name, "is_active_before": sc.IsActive,
				"is_active_after": active, "reason": strings.TrimSpace(req.Reason)}})
	})
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	if err != nil {
		if _, ok := apperror.As(err); ok {
			return nil, err
		}
		return nil, apperror.Internal(err)
	}
	return s.School(ctx, actor, id)
}

// ---- dasbor ----

// periodStarts mengembalikan awal bulan dan awal semester kalender (Januari/Juli) dalam loc.
func periodStarts(now time.Time, loc *time.Location) (month, semester time.Time) {
	l := now.In(loc)
	month = time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
	semMonth := time.January
	if l.Month() >= time.July {
		semMonth = time.July
	}
	semester = time.Date(l.Year(), semMonth, 1, 0, 0, 0, 0, loc)
	return month, semester
}

func (s *Service) Dashboard(ctx context.Context, actor identity.Identity) (*Dashboard, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	monthStart, semStart := periodStarts(now, s.loc)
	horizon := now.Add(expiringWindow)
	// Tanggal event dibandingkan dalam WIB.
	d, err := s.repo.Dashboard(ctx, now.In(s.loc), monthStart, semStart, horizon.In(s.loc))
	if err != nil {
		return nil, apperror.Internal(err)
	}
	monthRev, err := s.repo.Revenue(ctx, monthStart, now)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	semRev, err := s.repo.Revenue(ctx, semStart, now)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	expiring, err := s.repo.Expiring(ctx, now, horizon, expiringLimit)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &Dashboard{
		GeneratedAt: now,
		Schools: SchoolCounts{Total: d.SchoolsTotal, Active: d.SchoolsActive, Inactive: d.SchoolsTotal - d.SchoolsActive,
			Trial: d.TrialSchools},
		Paying: PayingCounts{Admin: d.PayingAdmin, Learning: d.PayingLearning, Exam: d.PayingExam},
		Revenue: Revenue{MonthStart: monthStart, SemesterStart: semStart, Month: d.RevenueMonth, Semester: d.RevenueSemester,
			MonthByProduct: byProduct(monthRev), SemesterByProduct: byProduct(semRev)},
		Unpaid:   Unpaid{Count: d.UnpaidCount, Total: d.UnpaidTotal, OverdueCount: d.OverdueCount, OverdueTotal: d.OverdueTotal},
		Exams:    ExamActivity{ActiveNow: d.ActiveEventsNow, Upcoming: d.UpcomingEvents, ParticipantsNext: d.ParticipantsNext},
		Expiring: make([]EntitlementItem, 0, len(expiring)),
	}
	for i := range expiring {
		res.Expiring = append(res.Expiring, s.toEntitlement(&expiring[i]))
	}
	return res, nil
}

func byProduct(rows []RevenueRow) map[string]float64 {
	out := map[string]float64{}
	for _, p := range paidProducts {
		out[p] = 0
	}
	for _, r := range rows {
		out[r.Product] += r.Amount
	}
	return out
}

// ---- kalender ujian ----

// ExamCalendar: event aktif/menunggu pembayaran semua sekolah yang beririsan dengan [from, to]
// (bawaan: hari ini + 30 hari, maks. 92 hari) dan perkiraan peserta serentak per hari/jam dari
// jadwal × peserta terdaftar.
func (s *Service) ExamCalendar(ctx context.Context, actor identity.Identity, fromQ, toQ string) (*ExamCalendar, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	today := s.clock.Now().In(s.loc)
	from := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, s.loc)
	to := from.AddDate(0, 0, 30)
	var fields []apperror.FieldError
	if fromQ != "" {
		d, err := date.Parse(fromQ)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "from", Message: "format tanggal YYYY-MM-DD"})
		} else {
			from = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.loc)
			if toQ == "" {
				to = from.AddDate(0, 0, 30)
			}
		}
	}
	if toQ != "" {
		d, err := date.Parse(toQ)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "to", Message: "format tanggal YYYY-MM-DD"})
		} else {
			to = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.loc)
		}
	}
	if len(fields) == 0 {
		switch {
		case to.Before(from):
			fields = append(fields, apperror.FieldError{Field: "to", Message: "tidak boleh sebelum from"})
		case to.Sub(from) >= MaxCalendarDays*24*time.Hour:
			fields = append(fields, apperror.FieldError{Field: "to", Message: "rentang maksimal 92 hari"})
		}
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	events, err := s.repo.Events(ctx, nil, []string{"active", "awaiting_payment"}, &from, &to, 0)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loads, err := s.repo.ScheduleLoads(ctx, from, to.AddDate(0, 0, 1))
	if err != nil {
		return nil, apperror.Internal(err)
	}
	days := Forecast(loads, from, to, s.loc)
	res := &ExamCalendar{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Timezone: consoleTZ,
		Events: toEvents(events), Days: days}
	for _, d := range days {
		if d.PeakHour != nil && d.PeakConcurrent > 0 && (res.Peak == nil || d.PeakConcurrent > res.Peak.Participants) {
			res.Peak = &Peak{Date: d.Date, Hour: *d.PeakHour, Participants: d.PeakConcurrent}
		}
	}
	return res, nil
}

func toEvents(rows []EventRow) []EventItem {
	out := make([]EventItem, 0, len(rows))
	for _, e := range rows {
		out = append(out, EventItem{ID: e.ID, SchoolID: e.SchoolID, SchoolName: e.SchoolName, Name: e.Name,
			Category: e.Category, Status: e.Status, StartsOn: e.StartsOn.Format("2006-01-02"),
			EndsOn: e.EndsOn.Format("2006-01-02"), Participants: e.Participants, PaidParticipants: e.PaidParticipants})
	}
	return out
}

func (s *Service) toEntitlement(e *EntitlementRow) EntitlementItem {
	return EntitlementItem{ID: e.ID, SchoolID: e.SchoolID, SchoolName: e.SchoolName, Product: e.Product, Source: e.Source,
		Status: e.Status, ValidFrom: e.ValidFrom.In(s.loc), ValidUntil: inLoc(e.ValidUntil, s.loc), PlanName: e.PlanName,
		InvoiceNumber: e.InvoiceNumber, Notes: e.Notes}
}

// paidProducts adalah produk berbayar dalam urutan tampilan.
var paidProducts = []string{product.Admin, product.Learning, product.Exam}
