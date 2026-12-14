//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/app"
	"github.com/masulfauzi/ojian-back/internal/config"
	"github.com/masulfauzi/ojian-back/internal/storage"
)

// apiClient menjalankan app lengkap (router, guard, modul) di dalam proses terhadap database uji.
type apiClient struct {
	t   *testing.T
	app *fiber.App
}

type apiResult struct {
	Status int
	Body   map[string]any
	Raw    []byte
	Type   string
}

func (r apiResult) data() map[string]any {
	d, _ := r.Body["data"].(map[string]any)
	return d
}

func (c apiClient) do(method, path, token string, body any) apiResult {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(c.t, err)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.app.Test(req, 30_000)
	require.NoError(c.t, err)
	raw, _ := io.ReadAll(res.Body)
	out := apiResult{Status: res.StatusCode, Raw: raw, Type: res.Header.Get("Content-Type")}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

func newAPI(t *testing.T, db *gorm.DB) apiClient { return newAPIWithStore(t, db, nil) }

// newAPIWithStore seperti newAPI dengan penyimpanan objek (mis. memStore untuk unggahan).
func newAPIWithStore(t *testing.T, db *gorm.DB, store storage.Storage) apiClient {
	cfg := &config.Config{
		App:        config.AppConfig{Name: "ojian-test", Env: config.EnvDevelopment, CORSAllowedOrigins: "*"},
		JWT:        config.JWTConfig{Secret: "rahasia-uji-integrasi-yang-panjangnya-cukup-32", AccessTTL: time.Hour, RefreshTTL: time.Hour},
		BcryptCost: bcrypt.MinCost,
		Storage:    config.StorageConfig{URLTTL: time.Minute, MaxSizeBytes: 1 << 20},
		Attendance: config.AttendanceConfig{SignedURLTTL: time.Minute, MaxSelfieBytes: 1 << 20, MaxLeaveFileBytes: 1 << 20,
			SelfieMaxDimension: 640, SelfieJPEGQuality: 65, MaxImagePixels: 16000000, ImageConcurrency: 1,
			CheckinPerMinute: 100, UploadPerMinute: 100},
		Journal: config.JournalConfig{ExportMaxRows: 1000, ExportPerMinute: 100},
		Billing: config.BillingConfig{GraceDays: 14, TrialDays: 30, TrialExamMaxParticipants: 50, InvoiceDueDays: 14,
			CacheTTL: time.Second},
	}
	server, _ := app.New(cfg, db, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return apiClient{t: t, app: server}
}

// platformToken membuat super admin platform (school_id NULL) lalu login.
func platformToken(t *testing.T, db *gorm.DB, api apiClient) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.MinCost)
	require.NoError(t, err)
	id := uuid.New()
	username := "plat" + id.String()[:8]
	exec(t, db, `INSERT INTO users (id, name, username, password_hash) VALUES (?, 'Platform', ?, ?)`, id, username, string(hash))
	exec(t, db, `INSERT INTO user_roles (user_id, role_id, is_default)
		SELECT ?, id, true FROM roles WHERE code = 'super_admin' AND school_id IS NULL`, id)
	res := api.do(fiber.MethodPost, "/api/v1/auth/login", "", map[string]any{"login": username, "password": "rahasia123"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	return res.data()["access_token"].(string)
}

func journalSettings(api apiClient, token string) apiResult {
	return api.do(fiber.MethodPut, "/api/v1/journal-settings", token, map[string]any{
		"max_period": 10, "edit_window_days": 7, "schedule_min_occurrences": 2})
}

// TestBillingSubscriptionHTTP: pendaftaran → trial (tulis boleh) → trial habis (read-only, menu terkunci)
// → ajukan langganan → tandai lunas (idempoten) → tulis boleh → kedaluwarsa (read-only lagi) → PDF dan void.
func TestBillingSubscriptionHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)

	npsn := fmt.Sprintf("%08d", rand.Intn(1e8))
	tag := uuid.NewString()[:8]
	reg := api.do(fiber.MethodPost, "/api/v1/auth/register-school", "", map[string]any{
		"npsn": npsn, "school_name": "SMA Uji Tagihan " + tag, "education_level": "SMA",
		"admin_name": "Admin Uji", "admin_username": "adm" + tag, "admin_email": "adm" + tag + "@contoh.sch.id",
		"password": "Rahasia123"})
	require.Equal(t, 201, reg.Status, string(reg.Raw))
	admin := reg.data()["access_token"].(string)
	var schoolID uuid.UUID
	require.NoError(t, db.Raw(`SELECT id FROM schools WHERE npsn = ?`, npsn).Row().Scan(&schoolID))

	// Trial dibuat di transaksi pendaftaran: admin + learning 30 hari, 1 jatah event ujian.
	var trials int
	require.NoError(t, db.Raw(`SELECT count(*) FROM entitlements WHERE school_id = ? AND source = 'trial' AND status = 'active'`,
		schoolID).Row().Scan(&trials))
	assert.Equal(t, 3, trials)

	products := api.do(fiber.MethodGet, "/api/v1/billing/products", admin, nil)
	require.Equal(t, 200, products.Status, string(products.Raw))
	states := map[string]map[string]any{}
	for _, p := range products.Body["data"].([]any) {
		m := p.(map[string]any)
		states[m["product"].(string)] = m
	}
	assert.Equal(t, "trial", states["learning"]["state"])
	assert.Equal(t, true, states["exam"]["exam_trial_available"])
	assert.EqualValues(t, 50, states["exam"]["exam_trial_max_participants"])

	res := journalSettings(api, admin)
	assert.Equal(t, 200, res.Status, "trial: tulis boleh: %s", res.Raw)

	// Trial habis → read-only.
	exec(t, db, `UPDATE entitlements SET valid_from = now() - interval '40 days', valid_until = now() - interval '10 days'
		WHERE school_id = ? AND product IN ('admin', 'learning')`, schoolID)
	time.Sleep(1100 * time.Millisecond) // cache status produk 1 detik
	res = journalSettings(api, admin)
	assert.Equal(t, 403, res.Status)
	assert.Equal(t, "PRODUCT_INACTIVE", res.Body["code"])
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/journal-settings", admin, nil).Status, "baca tetap boleh")
	res = api.do(fiber.MethodPut, "/api/v1/journal-settings", platform, map[string]any{"school_id": schoolID,
		"max_period": 10, "edit_window_days": 7, "schedule_min_occurrences": 2})
	assert.Equal(t, 200, res.Status, "pengguna platform dikecualikan: %s", res.Raw)

	menus := api.do(fiber.MethodGet, "/api/v1/auth/menus", admin, nil)
	require.Equal(t, 200, menus.Status)
	locked := map[string]bool{}
	var walk func(items []any)
	walk = func(items []any) {
		for _, it := range items {
			m := it.(map[string]any)
			locked[m["code"].(string)] = m["locked"].(bool)
			if kids, ok := m["children"].([]any); ok {
				walk(kids)
			}
		}
	}
	walk(menus.Body["data"].([]any))
	assert.True(t, locked["journal_settings"], "menu pembelajaran terkunci")
	assert.False(t, locked["billing"], "menu langganan (core) terbuka")

	// Semester aktif (relatif terhadap hari ini) untuk langganan.
	year, sem := uuid.New(), uuid.New()
	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date)
		VALUES (?, ?, '2026/2027', current_date - 60, current_date + 300)`, year, schoolID)
	exec(t, db, `INSERT INTO semesters (id, school_id, academic_year_id, term, start_date, end_date, is_active)
		VALUES (?, ?, ?, 1, current_date - 30, current_date + 90, true)`, sem, schoolID, year)

	sub := api.do(fiber.MethodPost, "/api/v1/billing/subscriptions", admin, map[string]any{"product": "learning"})
	require.Equal(t, 201, sub.Status, string(sub.Raw))
	inv := sub.data()["invoice"].(map[string]any)
	ent := sub.data()["entitlement"].(map[string]any)
	assert.Equal(t, "pending", ent["status"])
	assert.Equal(t, "unpaid", inv["status"])
	assert.Regexp(t, `^INV/\d{4}/\d{2}/\d{4,}$`, inv["number"])
	assert.EqualValues(t, 100, inv["quantity"], "siswa aktif 0 → minimal 100 (seed)")
	assert.EqualValues(t, 400000, inv["amount"])
	invID := inv["id"].(string)

	dup := api.do(fiber.MethodPost, "/api/v1/billing/subscriptions", admin, map[string]any{"product": "learning"})
	assert.Equal(t, 409, dup.Status, "satu langganan per produk per semester")
	assert.Equal(t, 403, journalSettings(api, admin).Status, "belum dibayar")

	// Sekolah tidak bisa menandai lunas.
	assert.Equal(t, 403, api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/mark-paid", admin, nil).Status)

	ref := "TRF-" + uuid.NewString()
	paid := api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/mark-paid", platform, map[string]any{"provider_ref": ref})
	require.Equal(t, 200, paid.Status, string(paid.Raw))
	assert.Equal(t, "paid", paid.data()["status"])
	again := api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/mark-paid", platform, map[string]any{"provider_ref": "lain"})
	require.Equal(t, 200, again.Status, "idempoten")
	assert.Equal(t, ref, again.data()["provider_ref"])

	res = journalSettings(api, admin)
	assert.Equal(t, 200, res.Status, "langganan lunas: tulis boleh: %s", res.Raw)

	pdf := api.do(fiber.MethodGet, "/api/v1/billing/invoices/"+invID+"/pdf", admin, nil)
	require.Equal(t, 200, pdf.Status)
	assert.Equal(t, "application/pdf", pdf.Type)
	assert.Equal(t, "%PDF", string(pdf.Raw[:4]))

	list := api.do(fiber.MethodGet, "/api/v1/platform/invoices?status=paid&school_id="+schoolID.String(), platform, nil)
	require.Equal(t, 200, list.Status)
	assert.Len(t, list.Body["data"].([]any), 1)

	// Kedaluwarsa (di luar masa tenggang: semester sudah berjalan 30 hari) → read-only lagi.
	exec(t, db, `UPDATE entitlements SET valid_until = now() - interval '1 day', valid_from = now() - interval '100 days'
		WHERE id = ?`, ent["id"])
	time.Sleep(1100 * time.Millisecond)
	assert.Equal(t, 403, journalSettings(api, admin).Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/journal-settings", admin, nil).Status)

	// Void: langganan admin → invoice void, entitlement cancelled.
	sub = api.do(fiber.MethodPost, "/api/v1/billing/subscriptions", admin, map[string]any{"product": "admin"})
	require.Equal(t, 201, sub.Status, string(sub.Raw))
	assert.EqualValues(t, 1, sub.data()["invoice"].(map[string]any)["quantity"], "administrasi: tarif tetap")
	adminInv := sub.data()["invoice"].(map[string]any)["id"].(string)
	void := api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+adminInv+"/void", platform, map[string]any{"reason": "Salah pilih"})
	require.Equal(t, 200, void.Status, string(void.Raw))
	assert.Equal(t, "void", void.data()["status"])
	var st string
	require.NoError(t, db.Raw(`SELECT status FROM entitlements WHERE id = ?`, sub.data()["entitlement"].(map[string]any)["id"]).Row().Scan(&st))
	assert.Equal(t, "cancelled", st)
	assert.Equal(t, 409, api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+adminInv+"/mark-paid", platform, nil).Status,
		"invoice void tidak dapat dilunasi")
	assert.Equal(t, 409, api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/void", platform,
		map[string]any{"reason": "coba"}).Status, "invoice lunas tidak dapat di-void")

	// Langganan manual oleh platform.
	grant := api.do(fiber.MethodPost, "/api/v1/platform/entitlements", platform, map[string]any{
		"school_id": schoolID, "product": "learning", "valid_from": time.Now().AddDate(0, 0, -1).Format("2006-01-02"),
		"valid_until": time.Now().AddDate(0, 0, 7).Format("2006-01-02"), "notes": "Kompensasi"})
	require.Equal(t, 201, grant.Status, string(grant.Raw))
	assert.Equal(t, "manual", grant.data()["source"])
	assert.Equal(t, 200, journalSettings(api, admin).Status, "langganan manual aktif (cache dikosongkan)")
}
