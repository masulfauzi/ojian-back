package billing

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

var planCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{1,49}$`)

// Paket dikelola pengguna platform. Paling banyak satu paket aktif per produk; harga baru berlaku
// untuk tagihan berikutnya (invoice yang sudah terbit dan harga event yang sudah diajukan tidak berubah).

func (s *Service) ListPlans(ctx context.Context, actor identity.Identity) ([]PlanResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListPlans(ctx)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]PlanResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toPlanResponse(&rows[i]))
	}
	return out, nil
}

func (s *Service) GetPlan(ctx context.Context, actor identity.Identity, id uuid.UUID) (*PlanResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	p, err := s.repo.FindPlan(ctx, id)
	if err != nil {
		return nil, planError(err)
	}
	res := toPlanResponse(p)
	return &res, nil
}

func (s *Service) CreatePlan(ctx context.Context, actor identity.Identity, req PlanRequest) (*PlanResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	p := &Plan{Product: req.Product, BillingMode: billingModeFor(req.Product), IsActive: true}
	if err := applyPlan(p, req); err != nil {
		return nil, err
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.CreatePlan(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, nil, auditPlanCreate, "plan", p.ID, planSnapshot(p))
	})
	if err != nil {
		return nil, planError(err)
	}
	return s.GetPlan(ctx, actor, p.ID)
}

func (s *Service) UpdatePlan(ctx context.Context, actor identity.Identity, id uuid.UUID, req PlanRequest) (*PlanResponse, error) {
	if err := requirePlatform(actor); err != nil {
		return nil, err
	}
	p, err := s.repo.FindPlan(ctx, id)
	if err != nil {
		return nil, planError(err)
	}
	if req.Product != p.Product {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "product", Message: "produk paket tidak dapat diubah"}})
	}
	before := planSnapshot(p)
	if err := applyPlan(p, req); err != nil {
		return nil, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.UpdatePlan(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, nil, auditPlanUpdate, "plan", p.ID, audit.Diff(before, planSnapshot(p)))
	})
	if err != nil {
		return nil, planError(err)
	}
	return s.GetPlan(ctx, actor, id)
}

// DeletePlan menghapus paket yang belum pernah dipakai; paket terpakai cukup dinonaktifkan.
func (s *Service) DeletePlan(ctx context.Context, actor identity.Identity, id uuid.UUID) error {
	if err := requirePlatform(actor); err != nil {
		return err
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		p, err := s.repo.FindPlan(ctx, id)
		if err != nil {
			return err
		}
		if err := s.repo.DeletePlan(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, nil, auditPlanDelete, "plan", id, planSnapshot(p))
	})
	if errors.Is(err, ErrInUse) || errors.Is(err, ErrInvalid) {
		return apperror.Conflict("Paket sudah dipakai langganan; nonaktifkan saja")
	}
	return planError(err)
}

func applyPlan(p *Plan, req PlanRequest) error {
	var fields []apperror.FieldError
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !planCodePattern.MatchString(code) {
		fields = append(fields, apperror.FieldError{Field: "code", Message: "huruf kecil, angka, titik, minus, atau garis bawah; diawali huruf"})
	}
	if !product.IsPaid(req.Product) {
		fields = append(fields, apperror.FieldError{Field: "product", Message: "harus admin, learning, atau exam"})
	}
	if req.Price < 0 {
		fields = append(fields, apperror.FieldError{Field: "price", Message: "tidak boleh negatif"})
	}
	limits := req.Limits
	switch {
	case req.Product == product.Exam:
		if limits.Quantity == "" {
			limits.Quantity = QuantityParticipants
		}
		if limits.Quantity != QuantityParticipants {
			fields = append(fields, apperror.FieldError{Field: "limits.quantity", Message: "paket ujian harus participants"})
		}
	default:
		if limits.Quantity == "" {
			limits.Quantity = QuantityFlat
		}
		if limits.Quantity != QuantityFlat && limits.Quantity != QuantityActiveStudents {
			fields = append(fields, apperror.FieldError{Field: "limits.quantity", Message: "harus flat atau active_students"})
		}
	}
	if limits.MinQuantity < 0 {
		fields = append(fields, apperror.FieldError{Field: "limits.min_quantity", Message: "tidak boleh negatif"})
	}
	if len(fields) > 0 {
		return apperror.Validation(fields)
	}
	raw, err := json.Marshal(limits)
	if err != nil {
		return apperror.Internal(err)
	}
	p.Code, p.Name, p.Description, p.Price, p.Limits = code, strings.TrimSpace(req.Name), req.Description, req.Price, database.JSON(raw)
	if req.IsActive != nil {
		p.IsActive = *req.IsActive
	}
	return nil
}

func billingModeFor(prod string) string {
	if prod == product.Exam {
		return ModePerParticipant
	}
	return ModeSemester
}

func requirePlatform(actor identity.Identity) error {
	if !actor.IsPlatform() {
		return apperror.Forbidden("Hanya pengguna platform yang dapat mengelola paket")
	}
	return nil
}

func planError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Paket tidak ditemukan")
	}
	if errors.Is(err, ErrDuplicate) {
		return apperror.Conflict("Kode paket sudah dipakai, atau produk ini sudah punya paket aktif (nonaktifkan dulu)")
	}
	return mapError(err)
}
