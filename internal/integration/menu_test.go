//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/modules/menu"
	"github.com/masulfauzi/ojian-back/internal/modules/role"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// TestMenuProducts memeriksa peta menu → produk dari migrasi 000041 (dan menu baru sesudahnya) serta
// kolom product di sidebar.
func TestMenuProducts(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()

	menus, err := menu.NewRepository(db).FindAll(ctx)
	require.NoError(t, err)
	got := map[string]string{}
	for _, m := range menus {
		assert.True(t, product.Valid(m.Product), "menu %s: produk %q", m.Code, m.Product)
		got[m.Code] = m.Product
	}
	want := map[string]string{
		"dashboard": product.Core, "users": product.Core, "students": product.Core,
		"subjects": product.Core, "school_holidays": product.Core,
		"attendance": product.Learning, "my_leaves": product.Learning,
		"teaching": product.Learning, "my_journals": product.Learning, "teaching_schedules": product.Learning,
		"exam": product.Exam, "question_bank": product.Exam, "exams": product.Exam, "my_exams": product.Exam,
		"exam_events": product.Exam,
		"billing":     product.Core, "platform_plans": product.Core, "platform_invoices": product.Core,
		"platform_entitlements": product.Core, "platform_payment_settings": product.Core,
		"administration": product.Admin, "curriculum_structure": product.Admin,
		"teaching_assignments": product.Admin, "additional_duties": product.Admin,
		"workload_recap": product.Admin, "my_teaching_load": product.Admin,
		"learning_doc_types": product.Admin, "my_learning_docs": product.Admin,
		"learning_doc_review": product.Admin, "learning_doc_recap": product.Admin,
	}
	for code, p := range want {
		assert.Equal(t, p, got[code], "menu %s", code)
	}

	var superAdmin string
	require.NoError(t, db.Raw(`SELECT id::text FROM roles WHERE code = 'super_admin' AND school_id IS NULL`).Row().Scan(&superAdmin))
	rows, err := role.NewRepository(db).Sidebar(ctx, uuid.MustParse(superAdmin))
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		if want, ok := got[r.Code]; ok {
			assert.Equal(t, want, r.Product, "sidebar %s", r.Code)
		}
	}
}
