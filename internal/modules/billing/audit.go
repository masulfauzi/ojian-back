package billing

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/audit"
)

// Aksi audit modul billing.
const (
	auditInvoiceMarkPaid   = "invoice.mark_paid"
	auditInvoiceVoid       = "invoice.void"
	auditEntitlementGrant  = "entitlement.grant"
	auditEntitlementCancel = "entitlement.cancel"
	auditPlanCreate        = "plan.create"
	auditPlanUpdate        = "plan.update"
	auditPlanDelete        = "plan.delete"
)

// UseAudit memasang pencatat audit (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder) { s.audit = audit.OrNop(rec) }

func (s *Service) record(ctx context.Context, school *uuid.UUID, action, entity string, id uuid.UUID, changes any) error {
	return s.audit.Record(ctx, audit.Entry{SchoolID: school, Action: action, EntityType: entity,
		EntityID: audit.ID(id), Changes: changes})
}

// planSnapshot adalah field paket yang dibandingkan di audit plan.update.
func planSnapshot(p *Plan) map[string]any {
	return map[string]any{"product": p.Product, "code": p.Code, "name": p.Name, "description": p.Description,
		"price": p.Price, "limits": json.RawMessage(nonEmptyJSON(p.Limits)), "is_active": p.IsActive}
}

func nonEmptyJSON(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}
