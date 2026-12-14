package role

import (
	"context"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/audit"
)

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// UseAudit memasang pencatat audit dan transaksi agar perubahan role/hak akses dan entri auditnya
// atomik (dirakit di internal/app).
func (s *Service) UseAudit(rec audit.Recorder, tx Transactor) {
	s.audit = audit.OrNop(rec)
	s.tx = tx
}

// atomic menjalankan fn dalam transaksi bila Transactor dipasang.
func (s *Service) atomic(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.tx == nil {
		return fn(ctx)
	}
	return s.tx.Do(ctx, fn)
}

func (s *Service) record(ctx context.Context, r *Role, action string, changes any) error {
	return audit.OrNop(s.audit).Record(ctx, audit.Entry{SchoolID: r.SchoolID, Action: action, EntityType: "role",
		EntityID: audit.ID(r.ID), Changes: changes})
}

func roleSnapshot(r *Role) map[string]any {
	return map[string]any{"code": r.Code, "name": r.Name, "description": r.Description, "is_active": r.IsActive}
}

// permissionString meringkas hak satu menu menjadi huruf v/c/u/d (kosong = tanpa hak).
func permissionString(view, create, update, del bool) string {
	out := ""
	for _, p := range []struct {
		on bool
		c  string
	}{{view, "v"}, {create, "c"}, {update, "u"}, {del, "d"}} {
		if p.on {
			out += p.c
		}
	}
	return out
}

// currentMatrix memetakan kode menu → hak dari matriks tersimpan (menu tanpa hak dilewati).
func currentMatrix(rows []MatrixRow) map[string]any {
	out := map[string]any{}
	for _, r := range rows {
		if p := permissionString(r.CanView, r.CanCreate, r.CanUpdate, r.CanDelete); p != "" {
			out[r.Code] = p
		}
	}
	return out
}

// newMatrix memetakan kode menu → hak dari matriks baru.
func newMatrix(rows []RoleMenu, codes map[uuid.UUID]string) map[string]any {
	out := map[string]any{}
	for _, r := range rows {
		if p := permissionString(r.CanView, r.CanCreate, r.CanUpdate, r.CanDelete); p != "" {
			out[codes[r.MenuID]] = p
		}
	}
	return out
}
