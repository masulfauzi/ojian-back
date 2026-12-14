package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Payment adalah data pelunasan. Provider manual dipakai konfirmasi super admin; webhook payment
// gateway kelak memakai provider dan provider_ref dari gateway (idempoten lewat MarkPaid).
type Payment struct {
	Provider    string
	ProviderRef string
	PaidAt      time.Time
	PaidBy      *uuid.UUID
	Notes       string
}

// MarkPaidManually: pengguna platform menandai invoice lunas (transfer manual).
func (s *Service) MarkPaidManually(ctx context.Context, actor identity.Identity, id uuid.UUID, req MarkPaidRequest) (*InvoiceResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Hanya pengguna platform yang dapat menandai invoice lunas")
	}
	paidAt := s.clock.Now().UTC()
	if req.PaidAt != nil {
		if req.PaidAt.After(paidAt.Add(time.Minute)) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "paid_at", Message: "tidak boleh di masa depan"}})
		}
		paidAt = req.PaidAt.UTC()
	}
	user := actor.UserID
	if _, err := s.MarkPaid(ctx, id, Payment{Provider: ProviderManual, ProviderRef: req.ProviderRef, PaidAt: paidAt,
		PaidBy: &user, Notes: req.Notes}); err != nil {
		return nil, err
	}
	return s.invoiceResponse(ctx, id)
}

// MarkPaid menandai invoice lunas lalu menjalankan efeknya dalam satu transaksi:
//   - subscription: entitlement pending → active;
//   - exam_event: event awaiting_payment → active;
//   - exam_event_addon: siswa di rincian invoice ditambahkan sebagai peserta event.
//
// Idempoten: invoice yang sudah lunas dikembalikan tanpa efek ulang (alreadyPaid = true). Invoice
// void ditolak.
func (s *Service) MarkPaid(ctx context.Context, id uuid.UUID, p Payment) (alreadyPaid bool, err error) {
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		inv, err := s.repo.LockInvoice(ctx, id)
		if err != nil {
			return err
		}
		switch inv.Status {
		case InvoicePaid:
			alreadyPaid = true
			return nil
		case InvoiceVoid:
			return apperror.Conflict("Invoice " + inv.Number + " sudah dibatalkan (void)")
		}
		fields := map[string]any{"status": InvoicePaid, "paid_at": p.PaidAt, "provider": p.Provider}
		if p.PaidBy != nil {
			fields["paid_by"] = *p.PaidBy
		}
		if ref := strPtr(p.ProviderRef); ref != nil {
			fields["provider_ref"] = *ref
		}
		if n := strPtr(p.Notes); n != nil {
			fields["notes"] = *n
		}
		if err := s.repo.UpdateInvoice(ctx, inv.ID, fields); err != nil {
			if errors.Is(err, ErrDuplicate) {
				return apperror.Conflict("provider_ref sudah dipakai invoice lain")
			}
			return err
		}
		if err := s.applyPayment(ctx, inv); err != nil {
			return err
		}
		return s.record(ctx, &inv.SchoolID, auditInvoiceMarkPaid, "invoice", inv.ID, map[string]any{
			"number": inv.Number, "kind": inv.Kind, "ref_id": inv.RefID, "amount": inv.Amount,
			"provider": p.Provider, "provider_ref": strPtr(p.ProviderRef), "paid_at": p.PaidAt})
	})
	if err == nil && !alreadyPaid {
		s.invalidate()
	}
	return alreadyPaid, mapError(err)
}

func (s *Service) applyPayment(ctx context.Context, inv *Invoice) error {
	switch inv.Kind {
	case KindSubscription:
		ent, err := s.repo.LockEntitlement(ctx, inv.RefID)
		if err != nil {
			return err
		}
		if ent.Status != StatusPending {
			return apperror.Conflict("Langganan untuk invoice ini berstatus " + ent.Status + " dan tidak dapat diaktifkan")
		}
		return s.repo.UpdateEntitlement(ctx, ent.ID, map[string]any{"status": StatusActive})
	case KindExamEvent:
		return s.events.Activate(ctx, inv.RefID)
	case KindExamAddon:
		var items []Item
		if err := json.Unmarshal(inv.Items, &items); err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(items))
		for _, it := range items {
			if it.StudentID != nil {
				ids = append(ids, *it.StudentID)
			}
		}
		_, err := s.events.AddParticipants(ctx, inv.RefID, ids, &inv.ID)
		return err
	}
	return fmt.Errorf("jenis invoice tidak dikenal: %s", inv.Kind)
}

// Void membatalkan invoice yang belum lunas beserta efeknya: langganan pending → cancelled, event
// yang menunggu pembayaran ikut dibatalkan.
func (s *Service) Void(ctx context.Context, actor identity.Identity, id uuid.UUID, req VoidRequest) (*InvoiceResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Hanya pengguna platform yang dapat membatalkan invoice")
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		inv, err := s.repo.LockInvoice(ctx, id)
		if err != nil {
			return err
		}
		if inv.Status != InvoiceUnpaid {
			return apperror.Conflict("Hanya invoice yang belum lunas yang dapat dibatalkan")
		}
		if err := s.repo.UpdateInvoice(ctx, inv.ID, map[string]any{"status": InvoiceVoid,
			"voided_at": s.clock.Now().UTC(), "void_reason": req.Reason}); err != nil {
			return err
		}
		if err := s.record(ctx, &inv.SchoolID, auditInvoiceVoid, "invoice", inv.ID, map[string]any{
			"number": inv.Number, "kind": inv.Kind, "ref_id": inv.RefID, "amount": inv.Amount,
			"reason": req.Reason}); err != nil {
			return err
		}
		switch inv.Kind {
		case KindSubscription:
			ent, err := s.repo.LockEntitlement(ctx, inv.RefID)
			if err != nil {
				return err
			}
			if ent.Status == StatusPending {
				return s.repo.UpdateEntitlement(ctx, ent.ID, map[string]any{"status": StatusCancelled})
			}
		case KindExamEvent:
			return s.events.CancelUnpaid(ctx, inv.RefID, "Invoice dibatalkan: "+req.Reason)
		}
		return nil
	})
	if err != nil {
		return nil, mapError(err)
	}
	return s.invoiceResponse(ctx, id)
}

// ---- entitlement manual ----

// Grant memberi hak pakai manual (aktif langsung) oleh pengguna platform.
func (s *Service) Grant(ctx context.Context, actor identity.Identity, req GrantRequest) (*EntitlementResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Hanya pengguna platform yang dapat memberi langganan manual")
	}
	if req.Product != product.Admin && req.Product != product.Learning {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "product", Message: "harus admin atau learning"}})
	}
	ok, err := s.repo.SchoolExists(ctx, req.SchoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "school_id", Message: "sekolah tidak ditemukan"}})
	}
	ent := &Entitlement{SchoolID: req.SchoolID, Product: req.Product, Status: StatusActive, Source: SourceManual,
		Notes: strPtr(req.Notes), CreatedBy: &actor.UserID}
	if req.SemesterID != nil {
		sem, err := s.semesterFor(ctx, req.SchoolID, req.SemesterID)
		if err != nil {
			return nil, err
		}
		from, until := SemesterWindow(sem.StartDate, sem.EndDate, sem.Timezone)
		ent.SemesterID, ent.ValidFrom, ent.ValidUntil = &sem.ID, from, &until
	} else {
		if req.ValidFrom == "" || req.ValidUntil == "" {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "semester_id",
				Message: "isi semester_id atau valid_from dan valid_until"}})
		}
		f, err1 := date.Parse(req.ValidFrom)
		u, err2 := date.Parse(req.ValidUntil)
		if err1 != nil || err2 != nil || u.Before(f) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "valid_until",
				Message: "rentang tanggal tidak valid (YYYY-MM-DD, valid_until >= valid_from)"}})
		}
		tz := "Asia/Jakarta"
		if sem, err := s.repo.ActiveSemester(ctx, req.SchoolID); err == nil && sem != nil {
			tz = sem.Timezone
		}
		from, until := SemesterWindow(f, u, tz)
		ent.ValidFrom, ent.ValidUntil = from, &until
	}
	if p, err := s.repo.ActivePlan(ctx, req.Product); err == nil {
		ent.PlanID = &p.ID
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.CreateEntitlement(ctx, ent); err != nil {
			return err
		}
		return s.record(ctx, &ent.SchoolID, auditEntitlementGrant, "entitlement", ent.ID, map[string]any{
			"product": ent.Product, "semester_id": ent.SemesterID, "valid_from": ent.ValidFrom,
			"valid_until": ent.ValidUntil, "notes": ent.Notes})
	})
	if err != nil {
		if errors.Is(err, ErrDuplicate) {
			return nil, apperror.Conflict("Sudah ada langganan menunggu pembayaran atau aktif untuk produk dan semester ini")
		}
		return nil, mapError(err)
	}
	s.invalidate()
	return s.entitlementResponse(ctx, ent.ID)
}

// CancelEntitlement mencabut entitlement (pending atau aktif). Invoice pending-nya ikut void.
func (s *Service) CancelEntitlement(ctx context.Context, actor identity.Identity, id uuid.UUID, req CancelEntitlementRequest) (*EntitlementResponse, error) {
	if !actor.IsPlatform() {
		return nil, apperror.Forbidden("Hanya pengguna platform yang dapat mencabut langganan")
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		ent, err := s.repo.LockEntitlement(ctx, id)
		if err != nil {
			return err
		}
		if ent.Status != StatusPending && ent.Status != StatusActive {
			return apperror.Conflict("Hanya langganan pending atau aktif yang dapat dicabut")
		}
		fields := map[string]any{"status": StatusCancelled}
		if n := strPtr(req.Reason); n != nil {
			fields["notes"] = *n
		}
		if err := s.repo.UpdateEntitlement(ctx, id, fields); err != nil {
			return err
		}
		reason := "Langganan dicabut"
		if req.Reason != "" {
			reason += ": " + req.Reason
		}
		voided, err := s.repo.VoidUnpaid(ctx, id, []string{KindSubscription}, reason, s.clock.Now().UTC())
		if err != nil {
			return err
		}
		return s.record(ctx, &ent.SchoolID, auditEntitlementCancel, "entitlement", ent.ID, map[string]any{
			"product": ent.Product, "status_before": ent.Status, "source": ent.Source, "reason": req.Reason,
			"voided_invoices": voided})
	})
	if err != nil {
		return nil, mapError(err)
	}
	s.invalidate()
	return s.entitlementResponse(ctx, id)
}

// ExpireEntitlements menandai expired entitlement aktif yang masa berlakunya habis (job berkala).
// Status hanya untuk tampilan; IsActive tetap memeriksa tanggal.
func (s *Service) ExpireEntitlements(ctx context.Context) (int, error) {
	n, err := s.repo.ExpireEntitlements(ctx, s.clock.Now().UTC())
	if n > 0 {
		s.invalidate()
	}
	return n, err
}

// ---- ujian (dipanggil modul examevent lewat adapter, di dalam transaksinya) ----

// ExamPrice: harga per peserta dari paket ujian aktif; bila belum ada paket, FallbackExamPrice.
func (s *Service) ExamPrice(ctx context.Context, _ uuid.UUID) (float64, error) {
	p, err := s.repo.ActivePlan(ctx, product.Exam)
	if errors.Is(err, ErrNotFound) {
		return s.opts.FallbackExamPrice, nil
	}
	if err != nil {
		return 0, err
	}
	return p.Price, nil
}

// IssueEventInvoice menerbitkan invoice awal event. Bila sekolah masih punya jatah trial dan peserta
// tidak melebihi TrialExamMaxParticipants, invoice Rp0 langsung lunas (provider trial), jatah trial
// habis, dan Paid = true sehingga event langsung aktif.
func (s *Service) IssueEventInvoice(ctx context.Context, in EventInvoiceInput) (*IssuedInvoice, error) {
	trial, err := s.repo.LockExamTrial(ctx, in.SchoolID)
	if err != nil {
		return nil, err
	}
	if trial != nil && in.Participants <= s.opts.TrialExamMaxParticipants {
		items := []Item{{Description: "Event ujian " + in.EventName + " — jatah trial gratis (maks. " +
			strconv.Itoa(s.opts.TrialExamMaxParticipants) + " peserta)", Quantity: in.Participants}}
		inv, err := s.newInvoice(ctx, in.SchoolID, KindExamEvent, in.EventID, in.Participants, 0, items)
		if err != nil {
			return nil, err
		}
		now := s.clock.Now().UTC()
		if err := s.repo.UpdateInvoice(ctx, inv.ID, map[string]any{"status": InvoicePaid, "paid_at": now,
			"provider": ProviderTrial, "notes": "Jatah trial event ujian"}); err != nil {
			return nil, err
		}
		if err := s.repo.UpdateEntitlement(ctx, trial.ID, map[string]any{"status": StatusExpired,
			"invoice_id": inv.ID}); err != nil {
			return nil, err
		}
		return &IssuedInvoice{ID: inv.ID, Number: inv.Number, Paid: true}, nil
	}
	price := in.PricePerParticipant
	items := []Item{{Description: "Event ujian " + in.EventName + " — peserta terdaftar", Quantity: in.Participants,
		UnitPrice: price, Amount: Amount(in.Participants, price)}}
	inv, err := s.newInvoice(ctx, in.SchoolID, KindExamEvent, in.EventID, in.Participants, price, items)
	if err != nil {
		return nil, err
	}
	return &IssuedInvoice{ID: inv.ID, Number: inv.Number, UnitPrice: price, Amount: inv.Amount}, nil
}

// IssueAddonInvoice menerbitkan invoice peserta tambahan event aktif (satu baris per siswa). Siswa
// yang sudah ada di invoice tambahan lain yang belum lunas ditolak.
func (s *Service) IssueAddonInvoice(ctx context.Context, in AddonInvoiceInput) (*IssuedInvoice, error) {
	ids := make([]uuid.UUID, len(in.Students))
	for i, st := range in.Students {
		ids[i] = st.ID
	}
	overlap, err := s.repo.AddonOverlap(ctx, in.EventID, ids)
	if err != nil {
		return nil, err
	}
	if overlap {
		return nil, apperror.Conflict("Sebagian siswa sudah ada di invoice peserta tambahan yang belum lunas")
	}
	items := make([]Item, 0, len(in.Students))
	for _, st := range in.Students {
		id := st.ID
		items = append(items, Item{Description: "Peserta tambahan " + in.EventName + ": " + st.Name + " (" + st.NIS + ")",
			Quantity: 1, UnitPrice: in.PricePerParticipant, Amount: Amount(1, in.PricePerParticipant), StudentID: &id})
	}
	inv, err := s.newInvoice(ctx, in.SchoolID, KindExamAddon, in.EventID, len(items), in.PricePerParticipant, items)
	if err != nil {
		return nil, err
	}
	return &IssuedInvoice{ID: inv.ID, Number: inv.Number, UnitPrice: in.PricePerParticipant, Amount: inv.Amount}, nil
}

// VoidEventInvoices membatalkan semua invoice event (awal dan tambahan) yang belum lunas.
func (s *Service) VoidEventInvoices(ctx context.Context, eventID uuid.UUID, reason string) error {
	_, err := s.repo.VoidUnpaid(ctx, eventID, []string{KindExamEvent, KindExamAddon}, reason, s.clock.Now().UTC())
	return err
}
