//go:build integration

package integration

import (
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPaidBeatsLongerTrial: langganan berbayar yang berakhir lebih cepat daripada trial tetap tampil
// aktif di status produk sekolah, daftar/filter sekolah, dan dasbor; kembali trial saat langganan habis.
func TestPaidBeatsLongerTrial(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	w := newAdminWorld(t, db, api)
	var name string
	require.NoError(t, db.Raw(`SELECT name FROM schools WHERE id = ?`, w.school).Row().Scan(&name))
	tag := name[len(name)-8:]

	state := func(product string) map[string]any {
		t.Helper()
		res := api.do(fiber.MethodGet, "/api/v1/billing/products", w.admin, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		for _, p := range list(res) {
			if p["product"] == product {
				return p
			}
		}
		t.Fatalf("produk %s tidak ada", product)
		return nil
	}
	matches := func(filter string) int {
		t.Helper()
		res := api.do(fiber.MethodGet, "/api/v1/platform/schools?search="+tag+filter, platform, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		return total(res)
	}
	school := func() (map[string]string, string) {
		t.Helper()
		res := api.do(fiber.MethodGet, "/api/v1/platform/schools/"+w.school.String(), platform, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		sources := map[string]string{}
		for _, p := range res.data()["products"].([]any) {
			m := p.(map[string]any)
			sources[m["product"].(string)] = m["source"].(string)
		}
		return sources, res.data()["trial"].(map[string]any)["status"].(string)
	}
	dashboard := func() (float64, []string) {
		t.Helper()
		res := api.do(fiber.MethodGet, "/api/v1/platform/dashboard", platform, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		expiring := []string{}
		for _, e := range res.data()["expiring"].([]any) {
			m := e.(map[string]any)
			if m["school_id"] == w.school.String() {
				expiring = append(expiring, m["product"].(string)+":"+m["source"].(string))
			}
		}
		return res.data()["schools"].(map[string]any)["trial"].(float64), expiring
	}
	trialsBefore, _ := dashboard()

	// Trial 20 hari lagi; langganan kedua produk berakhir 4 hari lagi.
	exec(t, db, `UPDATE entitlements SET valid_until = now() + interval '20 days'
		WHERE school_id = ? AND source = 'trial' AND product <> 'exam'`, w.school)
	for _, product := range []string{"learning", "admin"} {
		inv, _ := subscribe(t, api, w.admin, product)
		require.Equal(t, 200, api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+inv+"/mark-paid", platform, nil).Status)
	}
	exec(t, db, `UPDATE entitlements SET valid_until = now() + interval '4 days' WHERE school_id = ? AND source = 'payment'`, w.school)

	for _, product := range []string{"learning", "admin"} {
		p := state(product)
		assert.Equal(t, "active", p["state"], product)
		assert.Equal(t, "payment", p["current"].(map[string]any)["source"], product)
	}
	sources, trial := school()
	assert.Equal(t, map[string]string{"admin": "payment", "learning": "payment"}, sources)
	assert.Equal(t, "expired", trial)
	assert.Equal(t, 0, matches("&trial=active"))
	assert.Equal(t, 1, matches("&trial=expired"))
	trials, expiring := dashboard()
	assert.Equal(t, trialsBefore-1, trials, "sekolah berbayar tidak dihitung trial")
	assert.ElementsMatch(t, []string{"admin:payment", "learning:payment"}, expiring, "trial yang tertutup langganan tidak diperingatkan")

	// Langganan habis: kembali trial, akses tetap ada.
	exec(t, db, `UPDATE entitlements SET valid_until = now() - interval '1 minute' WHERE school_id = ? AND source = 'payment'`, w.school)
	p := state("learning")
	assert.Equal(t, "trial", p["state"])
	assert.Equal(t, true, p["active"])
	sources, trial = school()
	assert.Equal(t, map[string]string{"admin": "trial", "learning": "trial"}, sources)
	assert.Equal(t, "active", trial)
	assert.Equal(t, 1, matches("&trial=active"))
	trials, expiring = dashboard()
	assert.Equal(t, trialsBefore, trials)
	assert.ElementsMatch(t, []string{"admin:trial", "learning:trial"}, expiring)
}
