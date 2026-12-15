//go:build integration

package integration

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPaymentInstructionsHTTP: sekolah membaca placeholder seed → super admin mengubah (audit di transaksi
// yang sama) → sekolah melihat perubahan; non-platform dan impersonasi tidak dapat mengubah; PDF invoice
// belum lunas tetap terbit.
func TestPaymentInstructionsHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	platformID := meID(t, api, platform)

	// Kembalikan placeholder seed agar test lain (dan run berikutnya) melihat data awal.
	t.Cleanup(func() {
		exec(t, db, `UPDATE payment_instructions SET bank_name = 'BANK CONTOH', account_number = '0000000000',
			account_holder = 'NAMA PEMILIK REKENING', confirmation_contact = '08xx-xxxx-xxxx', confirmation_email = NULL,
			notes = 'Placeholder — ubah di Konsol Platform', updated_by = NULL WHERE id = 1`)
	})

	npsn := fmt.Sprintf("%08d", rand.Intn(1e8))
	tag := uuid.NewString()[:8]
	reg := api.do(fiber.MethodPost, "/api/v1/auth/register-school", "", map[string]any{
		"npsn": npsn, "school_name": "SMA Uji Rekening " + tag, "education_level": "SMA",
		"admin_name": "Admin Uji", "admin_username": "adm" + tag, "admin_email": "adm" + tag + "@contoh.sch.id",
		"password": "Rahasia123"})
	require.Equal(t, 201, reg.Status, string(reg.Raw))
	admin := reg.data()["access_token"].(string)
	var schoolID uuid.UUID
	require.NoError(t, db.Raw(`SELECT id FROM schools WHERE npsn = ?`, npsn).Row().Scan(&schoolID))

	// Sekolah membaca placeholder seed; updated_by tidak dikirim ke sekolah.
	res := api.do(fiber.MethodGet, "/api/v1/billing/payment-instructions", admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	d := res.data()
	assert.Equal(t, "BANK CONTOH", d["bank_name"])
	assert.Equal(t, "0000000000", d["account_number"])
	assert.Equal(t, "NAMA PEMILIK REKENING", d["account_holder"])
	assert.Equal(t, "08xx-xxxx-xxxx", d["confirmation_contact"])
	assert.Equal(t, "Placeholder — ubah di Konsol Platform", d["notes"])
	assert.NotContains(t, d, "updated_by")
	assert.Equal(t, 401, api.do(fiber.MethodGet, "/api/v1/billing/payment-instructions", "", nil).Status)

	body := map[string]any{"bank_name": "BANK BRI", "account_number": "0123-01-000123-30-1",
		"account_holder": "PT Mulang Indonesia", "confirmation_contact": "0812-3456-7890",
		"confirmation_email": "Tagihan@Mulang.id", "notes": "Cantumkan nomor invoice pada berita transfer."}

	// Non-platform tidak dapat membaca atau mengubah pengaturan platform.
	assert.Equal(t, 403, api.do(fiber.MethodPut, "/api/v1/platform/payment-instructions", admin, body).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/platform/payment-instructions", admin, nil).Status)

	// Validasi.
	bad := api.do(fiber.MethodPut, "/api/v1/platform/payment-instructions", platform, map[string]any{
		"bank_name": "BANK BRI", "account_number": "12AB", "account_holder": "PT Mulang Indonesia",
		"confirmation_contact": "08xx-xxxx-xxxx", "confirmation_email": "bukan-email"})
	require.Equal(t, 400, bad.Status, string(bad.Raw))
	var badFields []string
	for _, e := range bad.Body["errors"].([]any) {
		badFields = append(badFields, e.(map[string]any)["field"].(string))
	}
	assert.ElementsMatch(t, []string{"account_number", "confirmation_contact", "confirmation_email"}, badFields)
	var audits int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM audit_logs WHERE action = 'payment_instructions.update'
		AND actor_user_id = ?`, platformID).Row().Scan(&audits))
	assert.Zero(t, audits, "permintaan tidak valid tidak dicatat")

	// Platform mengubah; audit tercatat.
	res = api.do(fiber.MethodPut, "/api/v1/platform/payment-instructions", platform, body)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "BANK BRI", res.data()["bank_name"])
	assert.Equal(t, "tagihan@mulang.id", res.data()["confirmation_email"])
	assert.Equal(t, platformID, res.data()["updated_by"])

	var row struct {
		SchoolID   *uuid.UUID
		EntityType string
		EntityID   string
		ActorRole  string
		Before     string
		After      string
	}
	require.NoError(t, db.Raw(`SELECT school_id, entity_type, entity_id, actor_role,
			changes->'before'->>'bank_name' AS before, changes->'after'->>'bank_name' AS after
		FROM audit_logs WHERE action = 'payment_instructions.update' AND actor_user_id = ?`, platformID).Scan(&row).Error)
	assert.Nil(t, row.SchoolID, "aksi level platform")
	assert.Equal(t, "payment_instructions", row.EntityType)
	assert.Equal(t, "1", row.EntityID)
	assert.Equal(t, "super_admin", row.ActorRole)
	assert.Equal(t, "BANK CONTOH", row.Before)
	assert.Equal(t, "BANK BRI", row.After)

	plat := api.do(fiber.MethodGet, "/api/v1/platform/payment-instructions", platform, nil)
	require.Equal(t, 200, plat.Status, string(plat.Raw))
	assert.Equal(t, "PT Mulang Indonesia", plat.data()["account_holder"])

	// Sekolah melihat perubahan.
	res = api.do(fiber.MethodGet, "/api/v1/billing/payment-instructions", admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "BANK BRI", res.data()["bank_name"])
	assert.Equal(t, "0123-01-000123-30-1", res.data()["account_number"])
	assert.Equal(t, "0812-3456-7890", res.data()["confirmation_contact"])

	// Impersonasi: resource platform ditolak.
	imp := api.do(fiber.MethodPost, "/api/v1/platform/impersonate", platform, map[string]any{
		"school_id": schoolID, "user_id": schoolAdminID(t, db, schoolID), "reason": "Cek halaman tagihan"})
	require.Equal(t, 201, imp.Status, string(imp.Raw))
	impToken := imp.data()["access_token"].(string)
	for _, method := range []string{fiber.MethodGet, fiber.MethodPut} {
		r := api.do(method, "/api/v1/platform/payment-instructions", impToken, body)
		assert.Equal(t, 403, r.Status, method)
		assert.Equal(t, "IMPERSONATION_FORBIDDEN", r.Body["code"], method)
	}
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/billing/payment-instructions", impToken, nil).Status,
		"sebagai admin sekolah tetap bisa membaca")

	// PDF invoice belum lunas tetap terbit (dengan bagian Cara Pembayaran).
	year, sem := uuid.New(), uuid.New()
	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date)
		VALUES (?, ?, '2026/2027', current_date - 60, current_date + 300)`, year, schoolID)
	exec(t, db, `INSERT INTO semesters (id, school_id, academic_year_id, term, start_date, end_date, is_active)
		VALUES (?, ?, ?, 1, current_date - 30, current_date + 90, true)`, sem, schoolID, year)
	invID, _ := subscribe(t, api, admin, "learning")
	pdf := api.do(fiber.MethodGet, "/api/v1/billing/invoices/"+invID+"/pdf", admin, nil)
	require.Equal(t, 200, pdf.Status, string(pdf.Raw))
	assert.Equal(t, "application/pdf", pdf.Type)
	assert.Equal(t, "%PDF", string(pdf.Raw[:4]))
}
