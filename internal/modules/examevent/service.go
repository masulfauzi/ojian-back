package examevent

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// SemesterInfo adalah semester sekolah (modul academic).
type SemesterInfo struct {
	ID             uuid.UUID
	AcademicYearID uuid.UUID
	StartDate      date.Date
	EndDate        date.Date
}

// Calendar memberi data semester (modul academic).
type Calendar interface {
	// Semester mengembalikan semester sekolah, atau apperror NotFound.
	Semester(ctx context.Context, schoolID, semesterID uuid.UUID) (*SemesterInfo, error)
}

// PriceProvider memberi harga per peserta untuk sebuah sekolah (paket ujian aktif di modul billing;
// StaticPrice untuk test).
type PriceProvider interface {
	PricePerParticipant(ctx context.Context, schoolID uuid.UUID) (float64, error)
}

// InvoiceIssuer menerbitkan dan membatalkan tagihan event (modul billing, lewat adapter). Dipanggil
// di dalam transaksi pengajuan/pembatalan/penambahan peserta.
type InvoiceIssuer interface {
	// IssueEventInvoice menerbitkan tagihan awal event; nil = tidak ada invoice (mis. no-op).
	// Paid = true bila invoice langsung lunas (jatah trial) sehingga event langsung aktif.
	IssueEventInvoice(ctx context.Context, req InvoiceRequest) (*IssuedInvoice, error)
	// IssueAddonInvoice menerbitkan tagihan peserta tambahan untuk event aktif.
	IssueAddonInvoice(ctx context.Context, req AddonInvoiceRequest) (*IssuedInvoice, error)
	// VoidEventInvoices membatalkan tagihan event yang belum lunas (event dibatalkan).
	VoidEventInvoices(ctx context.Context, eventID uuid.UUID, reason string) error
}

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// StaticPrice adalah PriceProvider dengan harga tetap (konfigurasi EXAM_PRICE_PER_PARTICIPANT).
type StaticPrice float64

func (p StaticPrice) PricePerParticipant(context.Context, uuid.UUID) (float64, error) {
	return float64(p), nil
}

// NoopInvoices tidak menerbitkan invoice apa pun (untuk test). Event tetap awaiting_payment sampai
// diaktifkan lewat Activate; peserta tambahan tidak dapat diminta.
type NoopInvoices struct{}

func (NoopInvoices) IssueEventInvoice(context.Context, InvoiceRequest) (*IssuedInvoice, error) {
	return nil, nil
}
func (NoopInvoices) IssueAddonInvoice(context.Context, AddonInvoiceRequest) (*IssuedInvoice, error) {
	return nil, apperror.Conflict("Penagihan belum tersedia")
}
func (NoopInvoices) VoidEventInvoices(context.Context, uuid.UUID, string) error { return nil }

// Service berisi logika event ujian: draft, pengajuan (snapshot peserta + tagihan), aktivasi,
// pembatalan, penambahan peserta, dan penutupan otomatis.
type Service struct {
	repo     Repository
	calendar Calendar
	prices   PriceProvider
	invoices InvoiceIssuer
	tx       Transactor
	clock    clock.Clock
	audit    audit.Recorder
}

func NewService(repo Repository, calendar Calendar, prices PriceProvider, invoices InvoiceIssuer, tx Transactor, clk clock.Clock) *Service {
	return &Service{repo: repo, calendar: calendar, prices: prices, invoices: invoices, tx: tx, clock: clk,
		audit: audit.Nop{}}
}

// UseAudit memasang pencatat audit (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

// Aksi audit siklus event.
const (
	auditSubmit   = "exam_event.submit"
	auditActivate = "exam_event.activate"
	auditCancel   = "exam_event.cancel"
	auditClose    = "exam_event.close"
)

func (s *Service) record(ctx context.Context, schoolID uuid.UUID, action string, id uuid.UUID, changes any) error {
	return s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(schoolID), Action: action, EntityType: "exam_event",
		EntityID: audit.ID(id), Changes: changes})
}

// ---- CRUD ----

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]EventResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	rows, total, err := s.repo.List(ctx, ListFilter{SchoolID: schoolID, SemesterID: q.SemesterID, Status: q.Status,
		Category: q.Category, Search: strings.TrimSpace(q.Search), Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]EventResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toResponse(&rows[i]))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*EventResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, row)
}

// Create membuat event draft beserta kelas sasarannya. Hanya pengguna sekolah.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req EventRequest) (*EventResponse, error) {
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Event ujian hanya dapat dibuat oleh pengguna sekolah")
	}
	schoolID := *actor.SchoolID
	e := &Event{SchoolID: schoolID, Status: StatusDraft, CreatedBy: actor.UserID}
	if err := s.apply(ctx, e, req); err != nil {
		return nil, err
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, e); err != nil {
			return err
		}
		return s.replaceClasses(ctx, e, req.ClassIDs)
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &schoolID, e.ID)
}

// Update mengubah event. Draft: semua data. Aktif: nama dan tanggal (selama belum ada jadwal yang
// dimulai). Menunggu pembayaran: nama saja. Ditutup/dibatalkan: tidak bisa diubah.
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req EventRequest) (*EventResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	old := row.Event
	switch old.Status {
	case StatusClosed, StatusCancelled:
		return nil, apperror.Conflict("Event yang sudah ditutup atau dibatalkan tidak dapat diubah")
	}

	next := old
	if old.Status == StatusDraft {
		if err := s.apply(ctx, &next, req); err != nil {
			return nil, err
		}
		err = s.tx.Do(ctx, func(ctx context.Context) error {
			// Kelas lama dilepas dulu: FK kelas sasaran memuat tahun pelajaran event.
			if err := s.repo.ReplaceClasses(ctx, id, nil); err != nil {
				return err
			}
			if err := s.repo.Update(ctx, &next); err != nil {
				return err
			}
			return s.replaceClasses(ctx, &next, req.ClassIDs)
		})
		if err != nil {
			return nil, mapRepoError(err)
		}
		return s.Get(ctx, actor, &row.SchoolID, id)
	}

	// Setelah diajukan: jenis, semester, dan kelas sasaran terkunci.
	classes, err := s.repo.Classes(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	const locked = "tidak dapat diubah setelah event diajukan"
	var fields []apperror.FieldError
	if req.Category != old.Category {
		fields = append(fields, apperror.FieldError{Field: "category", Message: locked})
	}
	if req.SemesterID != old.SemesterID {
		fields = append(fields, apperror.FieldError{Field: "semester_id", Message: locked})
	}
	if !sameClasses(classes, req.ClassIDs) {
		fields = append(fields, apperror.FieldError{Field: "class_ids", Message: locked + "; tambah peserta lewat tagihan tambahan"})
	}
	starts, ends, err := parseDates(req.StartsOn, req.EndsOn)
	if err != nil {
		return nil, err
	}
	datesChanged := !starts.Equal(old.StartsOn) || !ends.Equal(old.EndsOn)
	if datesChanged && old.Status != StatusActive {
		fields = append(fields, apperror.FieldError{Field: "starts_on", Message: "tanggal hanya dapat diubah saat draft atau aktif"})
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	next.Name = strings.TrimSpace(req.Name)
	if datesChanged {
		if err := s.checkDates(ctx, &old, starts, ends); err != nil {
			return nil, err
		}
		today := s.today(row.Timezone)
		if !starts.Equal(old.StartsOn) && starts.Before(today) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "starts_on", Message: "tidak boleh sebelum hari ini"}})
		}
		started, err := s.repo.StartedSchedules(ctx, id, s.clock.Now())
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if started > 0 {
			return nil, apperror.Conflict("Tanggal event tidak dapat digeser karena sudah ada jadwal yang dimulai")
		}
		next.StartsOn, next.EndsOn = starts, ends
	}
	if err := s.repo.Update(ctx, &next); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Delete menghapus permanen event draft.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return err
	}
	if row.Status != StatusDraft {
		return apperror.Conflict("Hanya event draft yang dapat dihapus; batalkan event yang sudah diajukan")
	}
	return mapRepoError(s.repo.Delete(ctx, row.SchoolID, id))
}

// ---- siklus ----

// Submit mengajukan event: memvalidasi ulang, mencatat siswa aktif kelas sasaran sebagai peserta
// (snapshot), mengunci harga per peserta, menerbitkan tagihan, lalu status menjadi awaiting_payment.
func (s *Service) Submit(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*EventResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, id)
		if err != nil {
			return err
		}
		if e.Status != StatusDraft {
			return apperror.Conflict("Hanya event draft yang dapat diajukan")
		}
		if e.StartsOn.Before(s.today(row.Timezone)) {
			return apperror.Validation([]apperror.FieldError{{Field: "starts_on",
				Message: "tanggal mulai sudah lewat; ubah tanggal event terlebih dahulu"}})
		}
		if err := s.checkDates(ctx, e, e.StartsOn, e.EndsOn); err != nil {
			return err
		}
		classes, err := s.repo.Classes(ctx, id)
		if err != nil {
			return err
		}
		if len(classes) == 0 {
			return apperror.Validation([]apperror.FieldError{{Field: "class_ids", Message: "pilih minimal satu kelas sasaran"}})
		}
		n, err := s.repo.SnapshotStudents(ctx, e)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperror.BadRequest("Kelas sasaran belum memiliki siswa aktif pada semester event")
		}
		price, err := s.prices.PricePerParticipant(ctx, e.SchoolID)
		if err != nil {
			return err
		}
		inv, err := s.invoices.IssueEventInvoice(ctx, InvoiceRequest{SchoolID: e.SchoolID, EventID: e.ID,
			EventName: e.Name, Participants: n, PricePerParticipant: price, Amount: amount(n, price)})
		if err != nil {
			return err
		}
		if inv != nil {
			if err := s.repo.SetInvoice(ctx, e.ID, inv.ID); err != nil {
				return err
			}
			// Harga yang dikunci adalah harga di invoice (0 untuk jatah trial).
			price = inv.UnitPrice
		}
		if err := s.repo.UpdateFields(ctx, e.ID, map[string]any{"status": StatusAwaitingPayment,
			"submitted_at": s.clock.Now().UTC(), "price_per_participant": price}); err != nil {
			return err
		}
		changes := map[string]any{"name": e.Name, "participants": n, "price_per_participant": price}
		if inv != nil {
			changes["invoice_id"], changes["invoice_number"], changes["trial"] = inv.ID, inv.Number, inv.Paid
		}
		if err := s.record(ctx, e.SchoolID, auditSubmit, e.ID, changes); err != nil {
			return err
		}
		if inv != nil && inv.Paid {
			return s.Activate(ctx, e.ID)
		}
		return nil
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Cancel membatalkan event draft atau yang masih menunggu pembayaran (tagihannya ikut dibatalkan).
func (s *Service) Cancel(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*EventResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, id)
		if err != nil {
			return err
		}
		if e.Status != StatusDraft && e.Status != StatusAwaitingPayment {
			return apperror.Conflict("Hanya event draft atau yang menunggu pembayaran yang dapat dibatalkan")
		}
		return s.cancel(ctx, e, ReasonCancelledBySchool)
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// cancel membatalkan event terkunci (draft/awaiting_payment) beserta invoice yang belum lunas.
func (s *Service) cancel(ctx context.Context, e *Event, reason string) error {
	if e.Status == StatusAwaitingPayment {
		if err := s.invoices.VoidEventInvoices(ctx, e.ID, "Event dibatalkan: "+reason); err != nil {
			return err
		}
	}
	if err := s.repo.UpdateFields(ctx, e.ID, map[string]any{"status": StatusCancelled,
		"cancelled_at": s.clock.Now().UTC(), "cancel_reason": reason}); err != nil {
		return err
	}
	return s.record(ctx, e.SchoolID, auditCancel, e.ID, map[string]any{"name": e.Name, "status_before": e.Status,
		"reason": reason})
}

// CancelUnpaid membatalkan event yang masih menunggu pembayaran (invoice event di-void platform).
// Event dengan status lain dibiarkan. Ikut transaksi pemanggil.
func (s *Service) CancelUnpaid(ctx context.Context, eventID uuid.UUID, reason string) error {
	return mapRepoError(s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, eventID)
		if err != nil {
			return err
		}
		if e.Status != StatusAwaitingPayment {
			return nil
		}
		return s.cancel(ctx, e, reason)
	}))
}

// CancelUnpaidExpired membatalkan event awaiting_payment yang ends_on-nya sudah lewat (zona waktu
// sekolah) beserta invoice-nya. Dipanggil job scheduler; idempoten.
func (s *Service) CancelUnpaidExpired(ctx context.Context) (int, error) {
	ids, err := s.repo.UnpaidExpired(ctx, s.clock.Now().UTC())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		err := s.tx.Do(ctx, func(ctx context.Context) error {
			e, err := s.repo.Lock(ctx, id)
			if err != nil {
				return err
			}
			if e.Status != StatusAwaitingPayment {
				return nil
			}
			n++
			return s.cancel(ctx, e, ReasonUnpaidExpired)
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// RequestParticipants: sekolah meminta tambahan peserta untuk event aktif. Diterbitkan invoice
// tambahan (harga per peserta = harga terkunci event); siswa baru menjadi peserta setelah invoice
// lunas (billing memanggil AddParticipants).
func (s *Service) RequestParticipants(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req AddParticipantsRequest) (*AddonResponse, error) {
	if _, err := s.find(ctx, actor, schoolParam, id); err != nil {
		return nil, err
	}
	var res *AddonResponse
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, id)
		if err != nil {
			return err
		}
		if e.Status != StatusActive {
			return apperror.Conflict("Peserta tambahan hanya dapat diminta untuk event yang aktif")
		}
		ids := dedupe(req.StudentIDs)
		if len(ids) == 0 {
			return apperror.Validation([]apperror.FieldError{{Field: "student_ids", Message: "pilih minimal satu siswa"}})
		}
		active, err := s.repo.ActiveStudents(ctx, e.SchoolID, e.SemesterID, ids)
		if err != nil {
			return err
		}
		if len(active) != len(ids) {
			return apperror.Validation([]apperror.FieldError{{Field: "student_ids",
				Message: "sebagian siswa tidak ditemukan atau tidak aktif di sekolah event"}})
		}
		registered, err := s.repo.Registered(ctx, e.ID, ids)
		if err != nil {
			return err
		}
		if len(registered) > 0 {
			return apperror.Validation([]apperror.FieldError{{Field: "student_ids",
				Message: "sebagian siswa sudah menjadi peserta event"}})
		}
		labels, err := s.repo.StudentLabels(ctx, ids)
		if err != nil {
			return err
		}
		price := 0.0
		if e.PricePerParticipant != nil {
			price = *e.PricePerParticipant
		}
		if price == 0 {
			// Event trial (Rp0): peserta tambahan ditagih dengan harga berlaku.
			if price, err = s.prices.PricePerParticipant(ctx, e.SchoolID); err != nil {
				return err
			}
		}
		students := make([]AddonStudent, 0, len(ids))
		for _, sid := range ids {
			l := labels[sid]
			students = append(students, AddonStudent{ID: sid, Name: l.Name, NIS: l.NIS})
		}
		inv, err := s.invoices.IssueAddonInvoice(ctx, AddonInvoiceRequest{SchoolID: e.SchoolID, EventID: e.ID,
			EventName: e.Name, PricePerParticipant: price, Students: students})
		if err != nil {
			return err
		}
		res = &AddonResponse{InvoiceID: inv.ID, InvoiceNumber: inv.Number, Participants: len(ids),
			PricePerParticipant: price, Amount: inv.Amount}
		return nil
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return res, nil
}

// ActivateManually mengaktifkan event tanpa invoice (alat internal/test). Jalur resmi: invoice event
// ditandai lunas di modul billing.
func (s *Service) ActivateManually(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*EventResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Aktivasi event hanya dapat dilakukan oleh pengguna platform")
	}
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := s.Activate(ctx, id); err != nil {
		return nil, err
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Activate mengaktifkan event yang menunggu pembayaran (dipanggil billing setelah invoice lunas,
// atau Submit untuk jatah trial). paid_participants = jumlah peserta event saat itu. Ikut transaksi pemanggil bila ada.
func (s *Service) Activate(ctx context.Context, eventID uuid.UUID) error {
	return mapRepoError(s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, eventID)
		if err != nil {
			return err
		}
		if e.Status != StatusAwaitingPayment {
			return apperror.Conflict("Hanya event yang menunggu pembayaran yang dapat diaktifkan")
		}
		n, err := s.repo.StudentCount(ctx, eventID)
		if err != nil {
			return err
		}
		if err := s.repo.UpdateFields(ctx, eventID, map[string]any{"status": StatusActive,
			"activated_at": s.clock.Now().UTC(), "paid_participants": n}); err != nil {
			return err
		}
		return s.record(ctx, e.SchoolID, auditActivate, e.ID, map[string]any{"name": e.Name, "paid_participants": n})
	}))
}

// AddParticipants menambah peserta event aktif setelah tagihan tambahan lunas (dipanggil billing).
// Siswa harus aktif di sekolah event; yang sudah terdaftar dilewati. Mengembalikan jumlah yang
// ditambahkan. Ikut transaksi pemanggil bila ada.
func (s *Service) AddParticipants(ctx context.Context, eventID uuid.UUID, studentIDs []uuid.UUID, invoiceID *uuid.UUID) (int, error) {
	var added int
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		e, err := s.repo.Lock(ctx, eventID)
		if err != nil {
			return err
		}
		if e.Status != StatusActive {
			return apperror.Conflict("Peserta hanya dapat ditambahkan pada event yang aktif")
		}
		ids := dedupe(studentIDs)
		students, err := s.repo.ActiveStudents(ctx, e.SchoolID, e.SemesterID, ids)
		if err != nil {
			return err
		}
		if len(students) != len(ids) {
			return apperror.Validation([]apperror.FieldError{{Field: "student_ids",
				Message: "sebagian siswa tidak ditemukan atau tidak aktif di sekolah event"}})
		}
		if added, err = s.repo.AddStudents(ctx, e, students, invoiceID); err != nil {
			return err
		}
		n, err := s.repo.StudentCount(ctx, eventID)
		if err != nil {
			return err
		}
		return s.repo.UpdateFields(ctx, eventID, map[string]any{"paid_participants": n})
	})
	return added, mapRepoError(err)
}

// CloseExpired menutup event aktif yang sudah melewati ends_on (zona waktu sekolah). Dipanggil job
// scheduler; idempoten.
func (s *Service) CloseExpired(ctx context.Context) (int, error) {
	var closed []ClosedEvent
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if closed, err = s.repo.CloseExpired(ctx, s.clock.Now().UTC()); err != nil {
			return err
		}
		for _, e := range closed {
			if err := s.record(ctx, e.SchoolID, auditClose, e.ID, map[string]any{"name": e.Name, "automatic": true}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(closed), nil
}

// Students menampilkan peserta event (snapshot + tambahan).
func (s *Service) Students(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) ([]StudentResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Students(ctx, row.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loc := location(row.Timezone)
	out := make([]StudentResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, StudentResponse{StudentID: r.StudentID, Name: r.Name, NIS: r.NIS, NISN: r.NISN,
			ClassID: r.ClassID, ClassName: r.ClassName, Source: r.Source, InvoiceID: r.InvoiceID,
			CreatedAt: r.CreatedAt.In(loc)})
	}
	return out, nil
}

// ---- untuk modul schedule ----

// Info mengembalikan data event untuk penjadwalan, atau apperror NotFound.
func (s *Service) Info(ctx context.Context, schoolID, id uuid.UUID) (*Info, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	classes, err := s.repo.Classes(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	ids := make([]uuid.UUID, 0, len(classes))
	for _, c := range classes {
		ids = append(ids, c.ID)
	}
	return &Info{ID: row.ID, SchoolID: row.SchoolID, SemesterID: row.SemesterID, AcademicYearID: row.AcademicYearID,
		Name: row.Name, Status: row.Status, StartsOn: row.StartsOn, EndsOn: row.EndsOn, Timezone: row.Timezone,
		ClassIDs: ids}, nil
}

// ---- helper ----

func (s *Service) find(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*EventRow, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return row, nil
}

// apply mengisi event draft dari request dan memvalidasi tanggal terhadap semester.
func (s *Service) apply(ctx context.Context, e *Event, req EventRequest) error {
	starts, ends, err := parseDates(req.StartsOn, req.EndsOn)
	if err != nil {
		return err
	}
	e.Name = strings.TrimSpace(req.Name)
	if len([]rune(e.Name)) < 3 {
		return apperror.Validation([]apperror.FieldError{{Field: "name", Message: "minimal 3 karakter"}})
	}
	e.Category = req.Category
	e.SemesterID = req.SemesterID
	if err := s.checkDates(ctx, e, starts, ends); err != nil {
		return err
	}
	e.StartsOn, e.EndsOn = starts, ends
	return nil
}

// checkDates memeriksa batas 31 hari dan rentang semester; mengisi academic_year_id dari semester.
func (s *Service) checkDates(ctx context.Context, e *Event, starts, ends date.Date) error {
	if err := ValidateSpan(starts, ends); err != nil {
		return err
	}
	sem, err := s.calendar.Semester(ctx, e.SchoolID, e.SemesterID)
	if apperror.HasCode(err, apperror.CodeNotFound) {
		return apperror.Validation([]apperror.FieldError{{Field: "semester_id", Message: "semester tidak ditemukan"}})
	}
	if err != nil {
		return apperror.Internal(err)
	}
	if starts.Before(sem.StartDate) || ends.After(sem.EndDate) {
		return apperror.Validation([]apperror.FieldError{{Field: "starts_on",
			Message: "rentang event harus di dalam semester (" + sem.StartDate.String() + " s.d. " + sem.EndDate.String() + ")"}})
	}
	e.AcademicYearID = sem.AcademicYearID
	return nil
}

// ValidateSpan memeriksa ends_on >= starts_on dan rentang maksimal 31 hari kalender.
func ValidateSpan(starts, ends date.Date) error {
	if ends.Before(starts) {
		return apperror.Validation([]apperror.FieldError{{Field: "ends_on", Message: "tidak boleh sebelum tanggal mulai"}})
	}
	if spanDays(starts, ends) > MaxSpanDays {
		return apperror.Validation([]apperror.FieldError{{Field: "ends_on", Message: "rentang event maksimal 31 hari"}})
	}
	return nil
}

func spanDays(starts, ends date.Date) int {
	return int(math.Round(ends.Sub(starts.Time).Hours() / 24))
}

func parseDates(startsRaw, endsRaw string) (date.Date, date.Date, error) {
	starts, err := date.Parse(startsRaw)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "starts_on", Message: "format tanggal YYYY-MM-DD"}})
	}
	ends, err := date.Parse(endsRaw)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "ends_on", Message: "format tanggal YYYY-MM-DD"}})
	}
	return starts, ends, nil
}

func (s *Service) replaceClasses(ctx context.Context, e *Event, ids []uuid.UUID) error {
	ids = dedupe(ids)
	items := make([]EventClass, 0, len(ids))
	for _, c := range ids {
		items = append(items, EventClass{EventID: e.ID, ClassID: c, SchoolID: e.SchoolID, AcademicYearID: e.AcademicYearID})
	}
	err := s.repo.ReplaceClasses(ctx, e.ID, items)
	if errors.Is(err, ErrInvalid) {
		return apperror.Validation([]apperror.FieldError{{Field: "class_ids",
			Message: "kelas tidak ditemukan atau berbeda tahun pelajaran dengan semester event"}})
	}
	return err
}

func (s *Service) today(tz string) date.Date {
	return date.Of(s.clock.Now().In(location(tz)))
}

func (s *Service) detail(ctx context.Context, row *EventRow) (*EventResponse, error) {
	classes, err := s.repo.Classes(ctx, row.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	counts, err := s.repo.Counts(ctx, &row.Event)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toResponse(row)
	res.Classes = make([]ClassResponse, 0, len(classes))
	for _, c := range classes {
		res.Classes = append(res.Classes, ClassResponse{ID: c.ID, Name: c.Name, GradeLevel: c.GradeLevel})
	}
	sum := &SummaryResponse{TargetClasses: counts.TargetClasses, ActiveStudents: counts.ActiveStudents,
		RegisteredParticipants: counts.Registered, PaidParticipants: row.PaidParticipants,
		UnregisteredStudents: counts.Unregistered, Schedules: counts.Schedules}
	if row.PricePerParticipant != nil {
		sum.PricePerParticipant = *row.PricePerParticipant
		sum.EstimatedAmount = amount(counts.Registered, sum.PricePerParticipant)
	} else if row.Status == StatusDraft {
		price, err := s.prices.PricePerParticipant(ctx, row.SchoolID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		sum.PricePerParticipant = price
		sum.EstimatedAmount = amount(counts.ActiveStudents, price)
	}
	res.Summary = sum
	return &res, nil
}

func toResponse(row *EventRow) EventResponse {
	loc := location(row.Timezone)
	return EventResponse{ID: row.ID, SchoolID: row.SchoolID, AcademicYearID: row.AcademicYearID,
		AcademicYearName: row.AcademicYearName, SemesterID: row.SemesterID, SemesterTerm: row.SemesterTerm,
		Name: row.Name, Category: row.Category, StartsOn: row.StartsOn, EndsOn: row.EndsOn,
		Days: spanDays(row.StartsOn, row.EndsOn) + 1, Timezone: loc.String(), Status: row.Status,
		IsLegacy: row.IsLegacy, PricePerParticipant: row.PricePerParticipant, PaidParticipants: row.PaidParticipants,
		SubmittedAt: inLoc(row.SubmittedAt, loc), ActivatedAt: inLoc(row.ActivatedAt, loc),
		ClosedAt: inLoc(row.ClosedAt, loc), CancelledAt: inLoc(row.CancelledAt, loc),
		CancelReason: row.CancelReason, CreatedBy: row.CreatedBy, CreatorName: row.CreatorName,
		CreatedAt: row.CreatedAt.In(loc), UpdatedAt: row.UpdatedAt.In(loc)}
}

func amount(n int, price float64) float64 {
	return math.Round(float64(n)*price*100) / 100
}

func sameClasses(current []ClassRef, ids []uuid.UUID) bool {
	ids = dedupe(ids)
	if len(current) != len(ids) {
		return false
	}
	set := make(map[uuid.UUID]bool, len(current))
	for _, c := range current {
		set[c.ID] = true
	}
	for _, id := range ids {
		if !set[id] {
			return false
		}
	}
	return true
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

var locations sync.Map

// location memuat zona waktu sekolah (tersimpan di cache); zona tidak dikenal → UTC.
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

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func mapRepoError(err error) error {
	var ge *GuardError
	var ae *apperror.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ae):
		return ae
	case errors.As(err, &ge):
		return apperror.Conflict(ge.Message)
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Event ujian tidak ditemukan")
	case errors.Is(err, ErrInUse):
		return apperror.Conflict("Event ujian masih dipakai")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data event ujian tidak konsisten dengan data sekolah")
	default:
		return apperror.Internal(err)
	}
}
