//go:build integration

package integration

import (
	"context"
	"fmt"
	"math/rand"
	"net/url"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

func list(r apiResult) []map[string]any {
	out := []map[string]any{}
	for _, it := range r.Body["data"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func total(r apiResult) int {
	return int(r.Body["meta"].(map[string]any)["total"].(float64))
}

func meID(t *testing.T, api apiClient, token string) string {
	t.Helper()
	res := api.do(fiber.MethodGet, "/api/v1/auth/me", token, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	return res.data()["user"].(map[string]any)["id"].(string)
}

func schoolAdminID(t *testing.T, db *gorm.DB, school uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, db.Raw(`SELECT u.id FROM users u JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles r ON r.id = ur.role_id AND r.code = 'school_admin' WHERE u.school_id = ? LIMIT 1`, school).Row().Scan(&id))
	return id
}

// subscribe: admin sekolah mengajukan langganan; mengembalikan id dan nominal invoice.
func subscribe(t *testing.T, api apiClient, token, product string) (string, float64) {
	t.Helper()
	res := api.do(fiber.MethodPost, "/api/v1/billing/subscriptions", token, map[string]any{"product": product})
	require.Equal(t, 201, res.Status, string(res.Raw))
	inv := res.data()["invoice"].(map[string]any)
	return inv["id"].(string), inv["amount"].(float64)
}

func addStudents(t *testing.T, db *gorm.DB, school uuid.UUID, active, inactive int) {
	t.Helper()
	for i := 0; i < active+inactive; i++ {
		uid, sid := uuid.New(), uuid.New()
		nisn := fmt.Sprintf("%010d", rand.Int63n(1e10))
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, ?, ?, 'x')`,
			uid, school, fmt.Sprintf("Siswa %d", i), nisn)
		status := "active"
		if i >= active {
			status = "graduated"
		}
		exec(t, db, `INSERT INTO students (id, school_id, user_id, nis, nisn, status) VALUES (?, ?, ?, ?, ?, ?)`,
			sid, school, uid, fmt.Sprintf("S%d", i), nisn, status)
	}
}

// TestAuditLogAppendOnly: trigger menolak UPDATE, DELETE, dan TRUNCATE; Store ikut transaksi.
func TestAuditLogAppendOnly(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	store := audit.NewStore(db)
	actor := uuid.New()
	entity := uuid.NewString()
	ctx = audit.WithMeta(ctx, audit.Meta{ActorUserID: &actor, ActorRole: "super_admin", IP: "10.1.2.3", RequestID: "uji"})
	require.NoError(t, store.Record(ctx, audit.Entry{Action: "plan.update", EntityType: "plan", EntityID: entity,
		Changes: audit.Diff(map[string]any{"price": 1}, map[string]any{"price": 2})}))

	codeOf := func(err error) string {
		var pg *pgconn.PgError
		if assert.ErrorAs(t, err, &pg) {
			return pg.Code
		}
		return ""
	}
	assert.Equal(t, "AU001", codeOf(db.Exec(`UPDATE audit_logs SET action = 'plan.delete' WHERE entity_id = ?`, entity).Error))
	assert.Equal(t, "AU001", codeOf(db.Exec(`DELETE FROM audit_logs WHERE entity_id = ?`, entity).Error))
	assert.Equal(t, "AU001", codeOf(db.Exec(`TRUNCATE audit_logs`).Error))
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM audit_logs WHERE entity_id = ? AND actor_user_id = ? AND ip = '10.1.2.3'
		AND changes = '{"before":{"price":1},"after":{"price":2}}'::jsonb`, entity, actor).Row().Scan(&n))
	assert.Equal(t, 1, n)

	// Rollback transaksi ikut membatalkan entri audit.
	rolled := uuid.NewString()
	err := database.NewTransactor(db).Do(ctx, func(ctx context.Context) error {
		require.NoError(t, store.Record(ctx, audit.Entry{Action: "plan.create", EntityType: "plan", EntityID: rolled}))
		return fmt.Errorf("batal")
	})
	require.Error(t, err)
	require.NoError(t, db.Raw(`SELECT count(*) FROM audit_logs WHERE entity_id = ?`, rolled).Row().Scan(&n))
	assert.Zero(t, n)

	// Aksi tanpa pelaku hanya boleh role system.
	assert.Error(t, db.Exec(`INSERT INTO audit_logs (actor_role, action, entity_type) VALUES ('teacher', 'x.y', 'x')`).Error)
}

// TestAuditLogHTTP: pelunasan, langganan manual, dan tugas mengajar tercatat; admin sekolah hanya
// melihat audit sekolahnya.
func TestAuditLogHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	platformID := meID(t, api, platform)
	a := newAdminWorld(t, db, api)
	b := newAdminWorld(t, db, api)

	assignBasics(t, api, a)
	invID, amount := subscribe(t, api, a.admin, "learning")
	res := api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/mark-paid", platform, map[string]any{"provider_ref": "TRF-" + invID})
	require.Equal(t, 200, res.Status, string(res.Raw))
	again := api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+invID+"/mark-paid", platform, nil)
	require.Equal(t, 200, again.Status)

	res = api.do(fiber.MethodPost, "/api/v1/platform/entitlements", platform, map[string]any{
		"school_id": b.school, "product": "admin", "valid_from": time.Now().Format("2006-01-02"),
		"valid_until": time.Now().AddDate(0, 0, 30).Format("2006-01-02"), "notes": "Pilot"})
	require.Equal(t, 201, res.Status, string(res.Raw))
	entID := res.data()["id"].(string)
	res = api.do(fiber.MethodPost, "/api/v1/platform/entitlements/"+entID+"/cancel", platform, map[string]any{"reason": "Salah sekolah"})
	require.Equal(t, 200, res.Status, string(res.Raw))

	// Baris pelunasan: satu kali (idempoten), pelaku platform, metadata request.
	var rows []struct {
		SchoolID    *uuid.UUID
		ActorUserID *uuid.UUID
		ActorRole   string
		RequestID   *string
		IP          *string
		Changes     database.JSON
	}
	require.NoError(t, db.Raw(`SELECT school_id, actor_user_id, actor_role, request_id, ip, changes FROM audit_logs
		WHERE action = 'invoice.mark_paid' AND entity_id = ?`, invID).Scan(&rows).Error)
	require.Len(t, rows, 1, "tandai lunas ulang tidak dicatat lagi")
	assert.Equal(t, a.school, *rows[0].SchoolID)
	assert.Equal(t, platformID, rows[0].ActorUserID.String())
	assert.Equal(t, "super_admin", rows[0].ActorRole)
	assert.NotNil(t, rows[0].RequestID)
	assert.NotNil(t, rows[0].IP)
	assert.Contains(t, string(rows[0].Changes), fmt.Sprintf(`"amount": %v`, amount))

	// Admin sekolah A: hanya audit sekolah A.
	res = api.do(fiber.MethodGet, "/api/v1/audit-logs?limit=100", a.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	seen := map[string]int{}
	for _, it := range list(res) {
		assert.Equal(t, a.school.String(), it["school_id"])
		seen[it["action"].(string)]++
	}
	assert.Equal(t, 3, seen["teaching_assignment.create"])
	assert.Equal(t, 1, seen["invoice.mark_paid"])
	assert.Zero(t, seen["entitlement.grant"])
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/audit-logs?school_id="+b.school.String(), a.admin, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/platform/audit-logs", a.admin, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/audit-logs", a.teacherToken, nil).Status, "guru tanpa menu audit")

	// Platform: filter sekolah, aksi, awalan aksi, pelaku, dan tanggal.
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?school_id="+b.school.String()+"&action_prefix=entitlement.", platform, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	require.Equal(t, 2, total(res))
	assert.Equal(t, "entitlement.cancel", list(res)[0]["action"])
	assert.Equal(t, "Salah sekolah", list(res)[0]["changes"].(map[string]any)["reason"])
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?school_id="+a.school.String()+"&action=teaching_assignment.create", platform, nil)
	assert.Equal(t, 3, total(res))
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?actor_user_id="+platformID, platform, nil)
	assert.Equal(t, 3, total(res), "mark_paid, grant, cancel")
	today := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02")
	tomorrow := time.Now().In(time.FixedZone("WIB", 7*3600)).AddDate(0, 0, 1).Format("2006-01-02")
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?actor_user_id="+platformID+"&from="+today+"&to="+today, platform, nil)
	assert.Equal(t, 3, total(res))
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?actor_user_id="+platformID+"&from="+tomorrow, platform, nil)
	assert.Equal(t, 0, total(res))
	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?from=kemarin", platform, nil).Status)
	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/audit-logs", platform, nil).Status, "platform wajib school_id")

	// Perubahan paket: aksi platform tanpa sekolah.
	code := "uji-" + uuid.NewString()[:8]
	res = api.do(fiber.MethodPost, "/api/v1/platform/plans", platform, map[string]any{"product": "admin", "code": code,
		"name": "Paket Uji", "price": 1000, "is_active": false})
	require.Equal(t, 201, res.Status, string(res.Raw))
	planID := res.data()["id"].(string)
	res = api.do(fiber.MethodPut, "/api/v1/platform/plans/"+planID, platform, map[string]any{"product": "admin", "code": code,
		"name": "Paket Uji", "price": 1500, "is_active": false})
	require.Equal(t, 200, res.Status, string(res.Raw))
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?scope=platform&entity_type=plan&entity_id="+planID, platform, nil)
	require.Equal(t, 2, total(res))
	upd := list(res)[0]
	assert.Equal(t, "plan.update", upd["action"])
	assert.Nil(t, upd["school_id"])
	assert.Equal(t, map[string]any{"before": map[string]any{"price": float64(1000)}, "after": map[string]any{"price": float64(1500)}},
		upd["changes"], "hanya field yang berubah")
}

// TestPlatformConsoleHTTP: angka daftar/detail sekolah, aktif/nonaktif sekolah, dan dasbor (selisih).
func TestPlatformConsoleHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	dash := func() map[string]any {
		res := api.do(fiber.MethodGet, "/api/v1/platform/dashboard", platform, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		return res.data()
	}
	num := func(m map[string]any, path ...string) float64 {
		var cur any = m
		for _, p := range path {
			cur = cur.(map[string]any)[p]
		}
		return cur.(float64)
	}
	before := dash()

	w := newAdminWorld(t, db, api)
	addStudents(t, db, w.school, 3, 1)
	var name string
	require.NoError(t, db.Raw(`SELECT name FROM schools WHERE id = ?`, w.school).Row().Scan(&name))
	tag := name[len(name)-8:]

	// Langganan pembelajaran lunas, administrasi belum lunas.
	paidInv, paidAmount := subscribe(t, api, w.admin, "learning")
	require.Equal(t, 200, api.do(fiber.MethodPost, "/api/v1/platform/invoices/"+paidInv+"/mark-paid", platform, nil).Status)
	_, unpaidAmount := subscribe(t, api, w.admin, "admin")
	// Trial administrasi berakhir 5 hari lagi (muncul di daftar langganan berakhir).
	exec(t, db, `UPDATE entitlements SET valid_until = now() + interval '5 days'
		WHERE school_id = ? AND product = 'admin' AND source = 'trial'`, w.school)

	// Daftar sekolah.
	res := api.do(fiber.MethodGet, "/api/v1/platform/schools?search="+tag, platform, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	require.Equal(t, 1, total(res))
	sc := list(res)[0]
	assert.Equal(t, w.school.String(), sc["id"])
	assert.EqualValues(t, 3, sc["students"], "hanya siswa aktif")
	assert.EqualValues(t, 2, sc["teachers"], "hanya guru aktif")
	assert.NotNil(t, sc["last_activity_at"])
	assert.EqualValues(t, 1, sc["unpaid_invoices"])
	assert.Equal(t, unpaidAmount, sc["unpaid_total"])
	products := map[string]string{}
	for _, p := range sc["products"].([]any) {
		m := p.(map[string]any)
		products[m["product"].(string)] = m["source"].(string)
	}
	assert.Equal(t, map[string]string{"admin": "trial", "learning": "payment"}, products)
	trial := sc["trial"].(map[string]any)
	assert.Equal(t, "active", trial["status"])
	assert.Equal(t, true, trial["exam_trial_available"])

	for q, want := range map[string]int{
		"&trial=active": 1, "&trial=none": 0, "&product=learning": 1, "&product=exam": 0,
		"&has_unpaid=true": 1, "&has_unpaid=false": 0, "&is_active=true": 1, "&is_active=false": 0,
	} {
		r := api.do(fiber.MethodGet, "/api/v1/platform/schools?search="+tag+q, platform, nil)
		require.Equal(t, 200, r.Status, q)
		assert.Equal(t, want, total(r), q)
	}
	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/platform/schools?trial=x", platform, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/platform/schools", w.admin, nil).Status)

	// Detail.
	res = api.do(fiber.MethodGet, "/api/v1/platform/schools/"+w.school.String(), platform, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	detail := res.data()
	assert.Len(t, detail["entitlements"].([]any), 5, "trial admin/learning/exam + 2 langganan")
	assert.Len(t, detail["invoices"].([]any), 2)
	usage := detail["usage"].(map[string]any)
	assert.EqualValues(t, 3, usage["active_students"])
	assert.EqualValues(t, 2, usage["teachers"])
	assert.EqualValues(t, 0, usage["events_this_year"])
	assert.Equal(t, paidAmount, usage["paid_this_year"])
	assert.Empty(t, detail["exam_events"].(map[string]any)["recent"])
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/platform/schools/"+uuid.NewString(), platform, nil).Status)

	// Dasbor: selisih terhadap sebelum.
	after := dash()
	assert.Equal(t, 1.0, num(after, "schools", "total")-num(before, "schools", "total"))
	assert.Equal(t, 1.0, num(after, "schools", "active")-num(before, "schools", "active"))
	assert.Equal(t, 1.0, num(after, "schools", "trial")-num(before, "schools", "trial"))
	assert.Equal(t, 1.0, num(after, "paying", "learning")-num(before, "paying", "learning"))
	assert.Equal(t, 0.0, num(after, "paying", "admin")-num(before, "paying", "admin"))
	assert.InDelta(t, paidAmount, num(after, "revenue", "month")-num(before, "revenue", "month"), 0.001)
	assert.InDelta(t, paidAmount, num(after, "revenue", "semester")-num(before, "revenue", "semester"), 0.001)
	assert.InDelta(t, paidAmount, num(after, "revenue", "month_by_product", "learning")-
		num(before, "revenue", "month_by_product", "learning"), 0.001)
	assert.Equal(t, 1.0, num(after, "unpaid", "count")-num(before, "unpaid", "count"))
	assert.InDelta(t, unpaidAmount, num(after, "unpaid", "total")-num(before, "unpaid", "total"), 0.001)
	expiring := map[string]string{}
	for _, e := range after["expiring"].([]any) {
		m := e.(map[string]any)
		if m["school_id"] == w.school.String() {
			expiring[m["product"].(string)] = m["source"].(string)
		}
	}
	assert.Equal(t, "trial", expiring["admin"], "trial administrasi berakhir 5 hari lagi")
	assert.NotContains(t, expiring, "exam", "jatah trial ujian tanpa akhir")

	// Nonaktifkan sekolah: login ditolak, dicatat, idempoten; aktifkan kembali.
	res = api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), platform, map[string]any{
		"is_active": false, "reason": "Permintaan sekolah"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, false, res.data()["is_active"])
	res = api.do(fiber.MethodPost, "/api/v1/auth/login", "", map[string]any{"login": w.t1Username, "password": "rahasia123"})
	assert.Equal(t, 401, res.Status)
	require.Equal(t, 200, api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), platform,
		map[string]any{"is_active": false}).Status)
	assert.Equal(t, 400, api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), platform,
		map[string]any{}).Status)
	require.Equal(t, 200, api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), platform,
		map[string]any{"is_active": true}).Status)
	assert.Equal(t, 200, api.do(fiber.MethodPost, "/api/v1/auth/login", "", map[string]any{"login": w.t1Username,
		"password": "rahasia123"}).Status)
	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?entity_type=school&entity_id="+w.school.String(), platform, nil)
	require.Equal(t, 2, total(res))
	assert.Equal(t, "school.activate", list(res)[0]["action"])
	assert.Equal(t, "school.deactivate", list(res)[1]["action"])
	assert.Equal(t, "Permintaan sekolah", list(res)[1]["changes"].(map[string]any)["reason"])
	assert.Equal(t, 403, api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), w.admin,
		map[string]any{"is_active": false}).Status)
}

// TestPlatformExamCalendar: event lintas sekolah dan perkiraan peserta serentak per jam (selisih).
func TestPlatformExamCalendar(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	lw := newLiveWorld(t, db)
	ctx := context.Background()
	events := eventService(db, clock.Real{})
	events.UseAudit(audit.NewStore(db))
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	day := date.Of(time.Now().In(jkt).AddDate(0, 0, 40))
	ev := activeEvent(t, events, lw.world, lw.sem, day.String(), day.AddDate(0, 0, 2).Format(date.Layout))

	calendar := func() map[string]any {
		res := api.do(fiber.MethodGet, "/api/v1/platform/exam-calendar?from="+day.String()+"&to="+day.AddDate(0, 0, 2).Format(date.Layout),
			platform, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		return res.data()
	}
	hours := func(cal map[string]any) map[int]float64 {
		out := map[int]float64{}
		d := cal["days"].([]any)[0].(map[string]any)
		require.Equal(t, day.String(), d["date"])
		for _, h := range d["hours"].([]any) {
			m := h.(map[string]any)
			at, err := time.Parse(time.RFC3339, m["hour"].(string))
			require.NoError(t, err)
			out[at.In(jkt).Hour()] = m["participants"].(float64)
		}
		return out
	}
	before := hours(calendar())

	svc := schedule.NewService(schedule.NewRepository(db), publishedExams{}, scheduleEventsAdapter{events: events}, noDeadlines{},
		database.NewTransactor(db))
	svc.UseAudit(audit.NewStore(db))
	admin := adminOf(lw.world)
	base := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, jkt)
	mk := func(title string, from, to time.Duration) {
		sc, err := svc.Create(ctx, admin, schedule.ScheduleRequest{ExamID: lw.exam, ExamEventID: ev.ID, Title: title,
			StartsAt: base.Add(from), EndsAt: base.Add(to), DurationMinutes: 30})
		require.NoError(t, err)
		_, err = svc.SetClasses(ctx, admin, nil, sc.ID, schedule.ClassesRequest{ClassIDs: []uuid.UUID{lw.class}})
		require.NoError(t, err)
		_, err = svc.Publish(ctx, admin, nil, sc.ID)
		require.NoError(t, err)
	}
	mk("Sesi 1", 8*time.Hour, 10*time.Hour)                              // jam 08, 09
	mk("Sesi 2", 9*time.Hour+15*time.Minute, 9*time.Hour+45*time.Minute) // jam 09

	cal := calendar()
	after := hours(cal)
	assert.Equal(t, 2.0, after[8]-before[8])
	assert.Equal(t, 4.0, after[9]-before[9], "dua jadwal beririsan di jam 09")
	assert.Equal(t, 0.0, after[10]-before[10])
	found := false
	for _, e := range cal["events"].([]any) {
		m := e.(map[string]any)
		if m["id"] == ev.ID.String() {
			found = true
			assert.Equal(t, "active", m["status"])
			assert.EqualValues(t, 2, m["participants"])
		}
	}
	assert.True(t, found)
	assert.Len(t, cal["days"].([]any), 3)
	require.NotNil(t, cal["peak"])

	// Publikasi jadwal tercatat (pelaku sistem karena dipanggil langsung lewat service).
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM audit_logs WHERE school_id = ? AND action = 'exam_schedule.publish'`,
		lw.school).Row().Scan(&n))
	assert.Equal(t, 2, n)
	require.NoError(t, db.Raw(`SELECT count(*) FROM audit_logs WHERE entity_id = ? AND action IN
		('exam_event.submit', 'exam_event.activate')`, ev.ID.String()).Row().Scan(&n))
	assert.Equal(t, 2, n)

	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/platform/exam-calendar?from=2026-01-01&to=2026-06-30", platform, nil).Status,
		"maks. 92 hari")
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/platform/exam-calendar", platform, nil).Status, "bawaan 30 hari")
}

// TestImpersonationFlow: token impersonasi berlaku sebagai admin sekolah, tulis tercatat dengan
// impersonator, aksi terlarang ditolak, refresh ditolak, berhenti mencabut token.
func TestImpersonationFlow(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	platform := platformToken(t, db, api)
	platformID := meID(t, api, platform)
	w := newAdminWorld(t, db, api)
	adminID := schoolAdminID(t, db, w.school)
	start := func(token string, body map[string]any) apiResult {
		return api.do(fiber.MethodPost, "/api/v1/platform/impersonate", token, body)
	}
	body := map[string]any{"school_id": w.school, "user_id": adminID, "reason": "Bantu atur pembagian tugas (tiket #7)"}

	// Hanya super admin platform; target harus admin sekolah aktif di sekolah tersebut.
	assert.Equal(t, 403, start(w.admin, body).Status, "admin sekolah")
	assert.Equal(t, 403, start(w.teacherToken, body).Status, "guru")
	assert.Equal(t, 400, start(platform, map[string]any{"school_id": w.school, "user_id": w.t1, "reason": "Bantu guru"}).Status,
		"bukan admin sekolah")
	assert.Equal(t, 400, start(platform, map[string]any{"school_id": w.school, "user_id": adminID}).Status, "alasan wajib")
	assert.Equal(t, 404, start(platform, map[string]any{"school_id": uuid.New(), "user_id": adminID, "reason": "Salah sekolah"}).Status)

	res := start(platform, body)
	require.Equal(t, 201, res.Status, string(res.Raw))
	imp := res.data()["access_token"].(string)
	session := res.data()["session_id"].(string)
	assert.Nil(t, res.data()["refresh_token"])
	exp, err := time.Parse(time.RFC3339, res.data()["access_token_expires_at"].(string))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(30*time.Minute), exp, time.Minute)

	me := api.do(fiber.MethodGet, "/api/v1/auth/me", imp, nil)
	require.Equal(t, 200, me.Status, string(me.Raw))
	assert.Equal(t, adminID.String(), me.data()["user"].(map[string]any)["id"])
	assert.Equal(t, "school_admin", me.data()["active_role"].(map[string]any)["code"])
	assert.Equal(t, platformID, me.data()["impersonation"].(map[string]any)["impersonator_user_id"])

	// Bertindak sebagai admin sekolah; tulis tercatat dengan impersonator.
	res = api.do(fiber.MethodPost, "/api/v1/curriculum-allocations/bulk", imp, map[string]any{"items": []map[string]any{
		{"grade_level": 10, "subject_id": w.mtk, "hours_per_week": 4}}})
	require.Equal(t, 200, res.Status, string(res.Raw))
	res = api.do(fiber.MethodPost, "/api/v1/teaching-assignments", imp, map[string]any{
		"teacher_id": w.t1, "class_id": w.x1, "subject_id": w.mtk, "hours_per_week": 4})
	require.Equal(t, 201, res.Status, string(res.Raw))
	assignment := res.data()["id"].(string)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/teaching-assignments", imp, nil).Status)

	var row struct {
		ActorUserID        uuid.UUID
		ActorRole          string
		ImpersonatorUserID *uuid.UUID
	}
	require.NoError(t, db.Raw(`SELECT actor_user_id, actor_role, impersonator_user_id FROM audit_logs
		WHERE action = 'teaching_assignment.create' AND entity_id = ?`, assignment).Scan(&row).Error)
	assert.Equal(t, adminID, row.ActorUserID)
	assert.Equal(t, "school_admin", row.ActorRole)
	require.NotNil(t, row.ImpersonatorUserID)
	assert.Equal(t, platformID, row.ImpersonatorUserID.String())
	var requests []string
	require.NoError(t, db.Raw(`SELECT changes->>'path' FROM audit_logs WHERE action = 'impersonation.request'
		AND entity_id = ? ORDER BY created_at`, session).Scan(&requests).Error)
	assert.Equal(t, []string{"/api/v1/curriculum-allocations/bulk", "/api/v1/teaching-assignments"}, requests,
		"setiap tulis tercatat, baca tidak")

	// Aksi terlarang selama impersonasi.
	for _, tc := range []struct{ method, path string }{
		{fiber.MethodPost, "/api/v1/auth/change-password"},
		{fiber.MethodPost, "/api/v1/auth/switch-role"},
		{fiber.MethodPost, "/api/v1/platform/invoices/" + uuid.NewString() + "/mark-paid"},
		{fiber.MethodGet, "/api/v1/platform/schools"},
		{fiber.MethodPost, "/api/v1/platform/impersonate"},
	} {
		r := api.do(tc.method, tc.path, imp, map[string]any{"old_password": "Rahasia123", "new_password": "Rahasia456",
			"role_id": uuid.New(), "school_id": w.school, "user_id": adminID, "reason": "berantai"})
		assert.Equal(t, 403, r.Status, tc.path)
		assert.Equal(t, "IMPERSONATION_FORBIDDEN", r.Body["code"], tc.path)
	}
	// Percobaan tulis non-platform yang ditolak tetap tercatat; resource platform ditolak sebelum dicatat.
	requests = nil
	require.NoError(t, db.Raw(`SELECT changes->>'path' FROM audit_logs WHERE action = 'impersonation.request'
		AND entity_id = ? ORDER BY created_at`, session).Scan(&requests).Error)
	assert.Equal(t, []string{"/api/v1/curriculum-allocations/bulk", "/api/v1/teaching-assignments",
		"/api/v1/auth/change-password", "/api/v1/auth/switch-role"}, requests)
	// Refresh tidak dapat memperpanjang sesi impersonasi.
	res = api.do(fiber.MethodPost, "/api/v1/auth/refresh", "", map[string]any{"refresh_token": imp})
	assert.Equal(t, 401, res.Status)

	// Admin sekolah melihat jejak impersonasi di audit sekolahnya.
	res = api.do(fiber.MethodGet, "/api/v1/audit-logs?impersonator_user_id="+platformID, w.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, 5, total(res), "4 request tulis + 1 tugas mengajar")

	// Berhenti: token langsung ditolak; idempoten lewat token platform.
	res = api.do(fiber.MethodPost, "/api/v1/platform/impersonate/stop", imp, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, false, res.data()["already_ended"])
	assert.Equal(t, 401, api.do(fiber.MethodGet, "/api/v1/auth/me", imp, nil).Status)
	res = api.do(fiber.MethodPost, "/api/v1/platform/impersonate/stop", platform, map[string]any{"session_id": session})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, true, res.data()["already_ended"])

	res = api.do(fiber.MethodGet, "/api/v1/platform/audit-logs?entity_type=impersonation&entity_id="+url.QueryEscape(session), platform, nil)
	require.Equal(t, 200, res.Status)
	var actions []string
	for _, it := range list(res) {
		actions = append(actions, it["action"].(string))
	}
	assert.Equal(t, []string{"impersonation.stop", "impersonation.request", "impersonation.request", "impersonation.request",
		"impersonation.request", "impersonation.start"}, actions)
	startRow := list(res)[len(actions)-1]
	assert.Equal(t, platformID, startRow["actor_user_id"])
	assert.Equal(t, w.school.String(), startRow["school_id"])
	assert.Equal(t, "Bantu atur pembagian tugas (tiket #7)", startRow["changes"].(map[string]any)["reason"])

	// Sekolah nonaktif tidak dapat di-impersonasi.
	require.Equal(t, 200, api.do(fiber.MethodPatch, "/api/v1/platform/schools/"+w.school.String(), platform,
		map[string]any{"is_active": false}).Status)
	assert.Equal(t, 409, start(platform, body).Status)
}
