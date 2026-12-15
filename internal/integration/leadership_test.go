//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

const (
	principalCode = "principal"
	viceCode      = "vice_principal_curriculum"
)

func systemRole(t *testing.T, db *gorm.DB, code string) string {
	t.Helper()
	var id string
	require.NoError(t, db.Raw(`SELECT id::text FROM roles WHERE code = ? AND school_id IS NULL`, code).Row().Scan(&id))
	return id
}

// createStaff membuat pengguna lewat API admin sekolah dengan role sistem tertentu, lalu login.
func createStaff(t *testing.T, db *gorm.DB, api apiClient, admin string, roles ...string) (id, token string) {
	t.Helper()
	ids := []string{}
	for _, r := range roles {
		ids = append(ids, systemRole(t, db, r))
	}
	username := "staf" + uuid.NewString()[:8]
	res := api.do(fiber.MethodPost, "/api/v1/users", admin, map[string]any{"name": "Staf " + roles[0], "username": username,
		"password": "rahasia123", "role_ids": ids})
	require.Equal(t, 201, res.Status, string(res.Raw))
	return res.data()["id"].(string), login(t, api, username)
}

func switchRole(t *testing.T, db *gorm.DB, api apiClient, token, code string) string {
	t.Helper()
	res := api.do(fiber.MethodPost, "/api/v1/auth/switch-role", token, map[string]any{"role_id": systemRole(t, db, code)})
	require.Equal(t, 200, res.Status, string(res.Raw))
	return res.data()["access_token"].(string)
}

type call struct {
	method, path string
	status       int
}

func runCalls(t *testing.T, api apiClient, who, token string, calls []call) {
	t.Helper()
	for _, c := range calls {
		var body any
		if c.method != fiber.MethodGet {
			body = map[string]any{}
		}
		res := api.do(c.method, "/api/v1"+c.path, token, body)
		assert.Equal(t, c.status, res.Status, "%s %s %s: %s", who, c.method, c.path, res.Raw)
	}
}

// TestLeadershipMatrix: hak menu persis seperti rencana §3 (menu lain tidak ada sama sekali).
func TestLeadershipMatrix(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	w := newAdminWorld(t, db, api)
	want := map[string]map[string]string{
		principalCode: {"dashboard": "L", "academic_years": "L", "classes": "L", "subjects": "L", "students": "L",
			"curriculum_structure": "L", "teaching_assignments": "L", "additional_duties": "L", "workload_recap": "L",
			"learning_doc_types": "L", "learning_doc_review": "LU", "learning_doc_recap": "L", "teaching_schedules": "L",
			"journal_reports": "L", "attendance_reports": "L", "exam_events": "L", "exam_schedules": "L", "exam_results": "L"},
		viceCode: {"dashboard": "L", "academic_years": "L", "classes": "L", "subjects": "L",
			"curriculum_structure": "LTUH", "teaching_assignments": "LTUH", "additional_duties": "LTUH", "workload_recap": "LU",
			"learning_doc_types": "LTUH", "learning_doc_review": "LU", "learning_doc_recap": "L", "teaching_schedules": "LTUH",
			"journal_reports": "L"},
	}
	for code, expected := range want {
		_, token := createStaff(t, db, api, w.admin, code)
		res := api.do(fiber.MethodGet, "/api/v1/auth/permissions", token, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		perms := res.data()
		if p, ok := perms["permissions"].(map[string]any); ok {
			perms = p
		}
		got := map[string]string{}
		for menu, raw := range perms {
			p := raw.(map[string]any)
			s := ""
			for _, f := range [][2]string{{"can_view", "L"}, {"can_create", "T"}, {"can_update", "U"}, {"can_delete", "H"}} {
				if p[f[0]] == true {
					s += f[1]
				}
			}
			got[menu] = s
		}
		assert.Equal(t, expected, got, code)
	}
}

// TestLeadershipHTTP: akses baca dan penolakan tiap role lewat route sungguhan, pilihan guru, rekap
// presensi semua kelas tanpa selfie, isolasi sekolah, dan perlindungan role sistem.
func TestLeadershipHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	w := newAdminWorld(t, db, api)
	assignBasics(t, api, w)
	other := newAdminWorld(t, db, api)
	_, principal := createStaff(t, db, api, w.admin, principalCode)
	_, vice := createStaff(t, db, api, w.admin, viceCode)
	_, foreign := createStaff(t, db, api, other.admin, principalCode)
	id := uuid.NewString()
	addStudents(t, db, w.school, 1, 0)
	var student string
	require.NoError(t, db.Raw(`SELECT id::text FROM students WHERE school_id = ?`, w.school).Row().Scan(&student))
	exec(t, db, `DELETE FROM class_students WHERE student_id = ?`, student)
	exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
		VALUES (?, ?, ?, ?, ?)`, student, w.sem1, w.x1, w.school, w.year)
	today := time.Now().Format(date.Layout)

	get, post, put, del, patch := fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodDelete, fiber.MethodPatch
	// Tertutup untuk kedua role.
	closed := []call{
		{get, "/users", 403}, {post, "/users", 403}, {get, "/roles", 403}, {get, "/schools", 403},
		{get, "/audit-logs", 403}, {get, "/billing/invoices", 403}, {get, "/billing/entitlements", 403},
		{post, "/billing/subscriptions", 403}, {get, "/attendance/records", 403},
		{get, "/attendance/records/" + student + "/" + today + "/selfie", 403},
		{put, "/attendance/records/" + student + "/" + today, 403}, {get, "/attendance/unassigned-students", 403},
		{get, "/attendance/settings", 403}, {get, "/leaves", 403}, {get, "/journal-settings", 403}, {get, "/holidays", 403},
		{get, "/media/" + id, 403}, {get, "/questions", 403}, {get, "/questions/" + id, 403}, {get, "/exams", 403},
		{get, "/exams/" + id, 403}, {get, "/exam-schedules/" + id + "/token", 403}, {get, "/exam-schedules/" + id + "/monitor", 403},
		{get, "/grading/queue?schedule_id=" + id, 403}, {post, "/classes", 403}, {post, "/subjects", 403},
		{post, "/students", 403}, {post, "/academic-years", 403}, {get, "/platform/schools", 403},
		{post, "/journals", 403}, {get, "/learning-docs/me", 403},
	}
	runCalls(t, api, "kepsek", principal, closed)
	runCalls(t, api, "wakasek", vice, closed)

	read := []call{
		{get, "/academic-years", 200}, {get, "/classes", 200}, {get, "/subjects", 200}, {get, "/curriculum-allocations", 200},
		{get, "/teaching-assignments", 200}, {get, "/additional-duties", 200}, {get, "/workload", 200},
		{get, "/workload/settings", 200}, {get, "/learning-doc-types", 200}, {get, "/learning-docs/submissions", 200},
		{get, "/learning-docs/completeness", 200}, {get, "/schedules", 200}, {get, "/journals", 200},
		{get, "/teachers/options", 200},
	}
	runCalls(t, api, "kepsek", principal, read)
	runCalls(t, api, "wakasek", vice, read)

	// Kepsek: baca saja di administrasi dan ujian.
	runCalls(t, api, "kepsek", principal, []call{
		{get, "/students", 200}, {get, "/exam-events", 200}, {get, "/exam-schedules", 200},
		{post, "/curriculum-allocations", 403}, {post, "/teaching-assignments", 403}, {put, "/teaching-assignments/" + id, 403},
		{del, "/teaching-assignments/" + id, 403}, {post, "/additional-duties", 403}, {put, "/workload/settings", 403},
		{post, "/learning-doc-types", 403}, {put, "/learning-doc-requirements", 403}, {post, "/schedules", 403},
		{post, "/exam-events", 403}, {put, "/exam-events/" + id, 403}, {del, "/exam-events/" + id, 403},
		{post, "/exam-events/" + id + "/submit", 403}, {post, "/exam-events/" + id + "/cancel", 403},
		{post, "/exam-events/" + id + "/participants", 403}, {post, "/exam-questions/" + id + "/regrade", 403},
		{put, "/answers/" + id + "/" + id + "/score", 403}, {post, "/attempts/" + id + "/force-submit", 403},
		{post, "/attempts/" + id + "/void", 403}, {patch, "/attempts/" + id + "/extra-time", 403},
	})
	// Wakasek: mengatur jam mengajar; tanpa siswa, rekap presensi, dan ujian.
	runCalls(t, api, "wakasek", vice, []call{
		{get, "/students", 403}, {get, "/attendance/summary/today", 403}, {get, "/attendance/reports/class?class_id=" + w.x1.String(), 403},
		{get, "/exam-events", 403}, {get, "/exam-schedules", 403}, {get, "/exam-schedules/" + id + "/results", 403},
		{get, "/exam-questions/" + id + "/analysis", 403}, {put, "/classes/" + id, 403},
	})
	res := assignAs(api, vice, w.t2, w.x2, w.bin)
	assert.Equal(t, 201, res.Status, string(res.Raw))

	// Pilihan guru: aktif, ber-role teacher, sekolah sendiri, hanya tiga field, urut nama.
	res = api.do(get, "/api/v1/teachers/options", vice, nil)
	opts := list(res)
	require.Len(t, opts, 2, string(res.Raw))
	assert.Equal(t, map[string]any{"id": w.t1.String(), "name": "Bu Sari", "username": w.t1Username}, opts[0])
	assert.Equal(t, w.t2.String(), opts[1]["id"])
	assert.Equal(t, 404, api.do(get, "/api/v1/teachers/options?school_id="+other.school.String(), vice, nil).Status)
	assert.Equal(t, 401, api.do(get, "/api/v1/teachers/options", "", nil).Status)
	platform := platformToken(t, db, api)
	assert.Len(t, list(api.do(get, "/api/v1/teachers/options?school_id="+w.school.String(), platform, nil)), 2)
	assert.Equal(t, 400, api.do(get, "/api/v1/teachers/options", platform, nil).Status)
	exec(t, db, `INSERT INTO user_roles (user_id, role_id, is_default) VALUES (?, ?, true)`, w.staff, systemRole(t, db, "attendance_admin"))
	assert.Equal(t, 403, api.do(get, "/api/v1/teachers/options", login(t, api, usernameOf(t, db, w.staff)), nil).Status)

	// Rekap presensi: Kepsek semua kelas, guru hanya perwaliannya, tanpa data selfie/lokasi.
	exec(t, db, `UPDATE classes SET homeroom_user_id = ? WHERE id = ?`, w.t1, w.x1)
	for _, class := range []uuid.UUID{w.x1, w.x2} {
		res = api.do(get, "/api/v1/attendance/reports/class?class_id="+class.String(), principal, nil)
		assert.Equal(t, 200, res.Status, string(res.Raw))
	}
	assert.Equal(t, 200, api.do(get, "/api/v1/attendance/reports/class?class_id="+w.x1.String(), w.teacherToken, nil).Status)
	assert.Equal(t, 403, api.do(get, "/api/v1/attendance/reports/class?class_id="+w.x2.String(), w.teacherToken, nil).Status)
	assert.Equal(t, 200, api.do(get, "/api/v1/attendance/summary/today", principal, nil).Status)
	res = api.do(get, "/api/v1/attendance/reports/students/"+student, principal, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	for _, field := range []string{"selfie_media_id", "has_selfie", "latitude", "longitude", "within_geofence"} {
		assert.NotContains(t, string(res.Raw), field)
	}

	// Isolasi sekolah.
	runCalls(t, api, "kepsek sekolah lain", foreign, []call{
		{get, "/attendance/reports/class?class_id=" + w.x1.String(), 404}, {get, "/attendance/reports/students/" + student, 404},
		{get, "/students/" + student, 404}, {get, "/classes/" + w.x1.String(), 404},
		{get, "/teaching-assignments?school_id=" + w.school.String(), 404}, {get, "/exam-schedules?school_id=" + w.school.String(), 404},
	})

	// Admin sekolah melihat dan memberi role pimpinan, tetapi tidak mengubah role sistem.
	for _, code := range []string{principalCode, viceCode} {
		rid := systemRole(t, db, code)
		assert.Equal(t, 200, api.do(get, "/api/v1/roles/"+rid+"/menus", w.admin, nil).Status)
		assert.Equal(t, 403, api.do(put, "/api/v1/roles/"+rid+"/menus", w.admin, map[string]any{"items": []any{}}).Status)
		assert.Equal(t, 403, api.do(put, "/api/v1/roles/"+rid, w.admin, map[string]any{"code": code, "name": "Ubah"}).Status)
		assert.Equal(t, 403, api.do(del, "/api/v1/roles/"+rid, w.admin, nil).Status)
		assert.Equal(t, 409, api.do(post, "/api/v1/roles", w.admin, map[string]any{"code": code, "name": "Tiruan"}).Status)
	}

	// Role kustom berkode sama (dimasukkan langsung ke database) tidak mewarisi aturan Kepsek.
	custom := uuid.New()
	exec(t, db, `INSERT INTO roles (id, school_id, code, name) VALUES (?, ?, 'principal', 'Tiruan')`, custom, w.school)
	t.Cleanup(func() {
		exec(t, db, `DELETE FROM user_roles WHERE role_id = ?`, custom)
		exec(t, db, `DELETE FROM roles WHERE id = ?`, custom)
	})
	exec(t, db, `INSERT INTO role_menus (role_id, menu_id, can_view) SELECT ?, id, true FROM menus WHERE code = 'attendance_reports'`, custom)
	exec(t, db, `UPDATE user_roles SET role_id = ? WHERE user_id = ?`, custom, w.t2)
	fake := login(t, api, w.t2Username)
	assert.Equal(t, 403, api.do(get, "/api/v1/attendance/reports/class?class_id="+w.x1.String(), fake, nil).Status)
}

func usernameOf(t *testing.T, db *gorm.DB, id uuid.UUID) string {
	t.Helper()
	var u string
	require.NoError(t, db.Raw(`SELECT username FROM users WHERE id = ?`, id).Row().Scan(&u))
	return u
}

// TestLearningDocSelfReview: pemilik perangkat tidak dapat menyetujui, meminta revisi, atau membuka
// ulang miliknya lewat role apa pun; peninjau lain (satu tahap) dapat.
func TestLearningDocSelfReview(t *testing.T) {
	db := openDB(t)
	api := newAPIWithStore(t, db, newMemStore())
	w := newAdminWorld(t, db, api)
	assignBasics(t, api, w)
	_, principal := createStaff(t, db, api, w.admin, principalCode)
	for _, code := range []string{viceCode, principalCode, "school_admin"} {
		exec(t, db, `INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)`, w.t1, systemRole(t, db, code))
	}
	teacher := login(t, api, w.t1Username)
	res := api.do(fiber.MethodPost, "/api/v1/learning-doc-types/presets", w.admin, map[string]any{"preset": "merdeka"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	types := typeIDs(api.do(fiber.MethodGet, "/api/v1/learning-doc-types", w.admin, nil))
	res = api.uploadForm("/api/v1/learning-docs/me/files", teacher, map[string]string{"doc_type_id": types["PROTA"],
		"subject_id": w.mtk.String(), "grade_level": "10"}, "prota.pdf", pdfFile)
	require.Equal(t, 201, res.Status, string(res.Raw))
	sub := res.data()["id"].(string)
	res = api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+sub+"/submit", teacher, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))

	review := func(token, action string) apiResult {
		return api.do(fiber.MethodPost, "/api/v1/learning-docs/submissions/"+sub+"/"+action, token, map[string]any{"note": "Catatan"})
	}
	own := map[string]string{}
	for _, code := range []string{viceCode, principalCode, "school_admin"} {
		own[code] = switchRole(t, db, api, teacher, code)
	}
	refused := func(status string) {
		t.Helper()
		for code, token := range own {
			for _, action := range []string{"approve", "revision", "reopen"} {
				res := review(token, action)
				assert.Equal(t, 403, res.Status, "%s %s", code, action)
				assert.Equal(t, "LEARNING_DOC_SELF_REVIEW", res.Body["code"], "%s %s", code, action)
			}
		}
		res := api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+sub, own[viceCode], nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		assert.Equal(t, status, res.data()["status"])
		assert.Equal(t, w.t1.String(), res.data()["teacher"].(map[string]any)["id"], "pemilik diketahui frontend")
	}
	refused("submitted")
	assert.Equal(t, 403, review(teacher, "approve").Status)
	assert.Equal(t, 200, review(principal, "approve").Status, "peninjau lain, satu tahap")
	refused("approved")
	assert.Equal(t, 200, review(w.admin, "reopen").Status)
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM learning_doc_reviews WHERE submission_id = ?`, sub).Row().Scan(&n))
	assert.EqualValues(t, 4, n, "penolakan tidak meninggalkan riwayat: upload, submit, approve, reopen")

	// Peninjau dari sekolah lain tidak menemukan perangkat.
	other := newAdminWorld(t, db, api)
	_, foreign := createStaff(t, db, api, other.admin, principalCode)
	assert.Equal(t, 404, review(foreign, "approve").Status)
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+sub, foreign, nil).Status)
}

// TestPrincipalExamReadOnly: Kepsek melihat event, jadwal, peserta, dan hasil milik siapa pun tanpa
// token; semua aksi tulis 403, juga untuk jadwal yang dibuat akunnya sendiri sebagai guru.
func TestPrincipalExamReadOnly(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	ctx := context.Background()
	lw := newLiveWorld(t, db)
	events := eventService(db, clock.Real{})
	now := time.Now()
	ev := activeEvent(t, events, lw.world, lw.sem, now.AddDate(0, 0, 1).Format(date.Layout), now.AddDate(0, 0, 3).Format(date.Layout))
	svc := schedule.NewService(schedule.NewRepository(db), publishedExams{}, scheduleEventsAdapter{events: events}, noDeadlines{},
		database.NewTransactor(db))
	admin := loginAs(t, db, api, lw.admin, "school_admin")
	staff, _ := createStaff(t, db, api, admin, principalCode, "teacher")
	teacherActor := adminOf(lw.world)
	teacherActor.UserID, teacherActor.RoleCode = uuid.MustParse(staff), "teacher"
	principal := login(t, api, usernameOf(t, db, teacherActor.UserID))

	req := schedule.ScheduleRequest{ExamID: lw.exam, ExamEventID: ev.ID, Title: "Sesi", StartsAt: now.Add(48 * time.Hour),
		EndsAt: now.Add(49 * time.Hour), DurationMinutes: 30, TokenEnabled: true}
	byAdmin, err := svc.Create(ctx, adminOf(lw.world), req)
	require.NoError(t, err)
	byOwn, err := svc.Create(ctx, teacherActor, req)
	require.NoError(t, err)

	res := api.do(fiber.MethodGet, "/api/v1/exam-schedules", principal, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, 2, total(res))
	for _, s := range []uuid.UUID{byAdmin.ID, byOwn.ID} {
		p := "/exam-schedules/" + s.String()
		res := api.do(fiber.MethodGet, "/api/v1"+p, principal, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		assert.Equal(t, false, res.data()["can_edit"])
		assert.NotContains(t, res.data(), "token")
		assert.NotContains(t, string(res.Raw), "token_secret")
		runCalls(t, api, "kepsek", principal, []call{
			{fiber.MethodGet, p + "/participants", 200}, {fiber.MethodGet, p + "/results", 200},
			{fiber.MethodGet, p + "/token", 403}, {fiber.MethodPost, p + "/token/regenerate", 403}, {fiber.MethodGet, p + "/monitor", 403},
			{fiber.MethodPut, p, 403}, {fiber.MethodDelete, p, 403}, {fiber.MethodPut, p + "/classes", 403},
			{fiber.MethodPost, p + "/participants", 403}, {fiber.MethodPost, p + "/participants/sync", 403},
			{fiber.MethodPatch, p + "/participants/" + uuid.NewString(), 403}, {fiber.MethodPost, p + "/publish", 403},
			{fiber.MethodPost, p + "/cancel", 403}, {fiber.MethodPost, p + "/extend", 403}, {fiber.MethodPost, p + "/remedial", 403},
			{fiber.MethodPost, p + "/results/publish", 403}, {fiber.MethodPost, "/exam-schedules", 403},
			{fiber.MethodGet, "/grading/queue?schedule_id=" + s.String(), 403},
		})
	}
	runCalls(t, api, "kepsek", principal, []call{{fiber.MethodGet, "/exam-events/" + ev.ID.String(), 200},
		{fiber.MethodGet, "/exam-events/" + ev.ID.String() + "/students", 200}})
	// Role guru pada akun yang sama tetap dapat mengelola jadwal buatannya dan membuka antrian penilaian.
	teacher := switchRole(t, db, api, principal, "teacher")
	res = api.do(fiber.MethodGet, "/api/v1/exam-schedules/"+byOwn.ID.String(), teacher, nil)
	assert.Equal(t, true, res.data()["can_edit"])
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/grading/queue?schedule_id="+byOwn.ID.String(), teacher, nil).Status)

	other := newLiveWorld(t, db)
	_, foreign := createStaff(t, db, api, loginAs(t, db, api, other.admin, "school_admin"), principalCode)
	runCalls(t, api, "kepsek sekolah lain", foreign, []call{
		{fiber.MethodGet, "/exam-schedules/" + byAdmin.ID.String(), 404},
		{fiber.MethodGet, "/exam-schedules/" + byAdmin.ID.String() + "/results", 404},
		{fiber.MethodGet, "/exam-events/" + ev.ID.String(), 404}})
}

// TestLeadershipMigrationGuards: up berhenti bila kode dipakai role kustom; down berhenti bila role masih
// dipegang pengguna. Dijalankan dalam transaksi yang selalu dibatalkan.
func TestLeadershipMigrationGuards(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	w := newAdminWorld(t, db, api)
	createStaff(t, db, api, w.admin, viceCode)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	require.NoError(t, err)
	defer conn.Close(ctx)
	run := func(sql string) error { _, err := conn.PgConn().Exec(ctx, sql).ReadAll(); return err }
	file := func(name string) string {
		b, err := os.ReadFile("../../migrations/000055_seed_leadership_roles." + name + ".sql")
		require.NoError(t, err)
		return string(b)
	}
	require.NoError(t, run("BEGIN"))
	defer func() { _ = run("ROLLBACK") }()
	require.NoError(t, run("SAVEPOINT s"))
	require.ErrorContains(t, run(file("down")), "masih dipegang")
	require.NoError(t, run("ROLLBACK TO s"))

	leaders := `(SELECT id FROM roles WHERE school_id IS NULL AND code IN ('principal', 'vice_principal_curriculum'))`
	require.NoError(t, run(`DELETE FROM user_roles WHERE role_id IN `+leaders))
	require.NoError(t, run(file("down")))
	require.NoError(t, run(`SAVEPOINT s; INSERT INTO roles (school_id, code, name) VALUES ('`+w.school.String()+`', 'principal', 'Kepsek')`))
	err = run(file("up"))
	require.ErrorContains(t, err, "sudah dipakai: principal")
	require.ErrorContains(t, err, w.school.String())
	require.NoError(t, run("ROLLBACK TO s"))
	require.NoError(t, run(file("up")), "up setelah down")
	var n int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM role_menus WHERE role_id IN `+leaders).Scan(&n))
	assert.Equal(t, 31, n)
}
