//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recentWeekday: hari kerja paling akhir yang aman dari selisih zona waktu (≥ 2 hari lalu).
func recentWeekday(back int) string {
	d := time.Now().AddDate(0, 0, -back)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format("2006-01-02")
}

func byPair(t *testing.T, list []any, teacher, class, subject uuid.UUID) map[string]any {
	t.Helper()
	for _, it := range list {
		m := it.(map[string]any)
		if m["teacher"].(map[string]any)["id"] == teacher.String() && m["class"].(map[string]any)["id"] == class.String() &&
			m["subject"].(map[string]any)["id"] == subject.String() {
			return m
		}
	}
	t.Fatalf("pasangan %s/%s/%s tidak ditemukan", teacher, class, subject)
	return nil
}

// TestJournalAssignmentsHTTP: pilihan jurnal dari tugas mengajar, peringatan jurnal di luar tugas (tidak
// memblokir), laporan realisasi vs rencana dan kecocokan jadwal, lalu Administrasi tidak aktif → jurnal
// kembali bebas isi tanpa peringatan.
func TestJournalAssignmentsHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	w := newAdminWorld(t, db, api)
	assignBasics(t, api, w)
	exec(t, db, `INSERT INTO attendance_settings (school_id) VALUES (?) ON CONFLICT DO NOTHING`, w.school)

	// Pilihan kelas-mapel dari tugas mengajar.
	res := api.do(fiber.MethodGet, "/api/v1/journals/options", w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "assignments", res.data()["source"])
	assert.Len(t, items(res), 2)

	journal := func(class, subject uuid.UUID, day string, from, to int) apiResult {
		return api.do(fiber.MethodPost, "/api/v1/journals", w.teacherToken, map[string]any{"journal_date": day,
			"period_from": from, "period_to": to, "class_id": class, "subject_id": subject, "topic": "Persamaan linear"})
	}
	day := recentWeekday(2)
	res = journal(w.x1, w.mtk, day, 1, 2)
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Nil(t, res.data()["outside_assignment"], "sesuai tugas mengajar")
	res = journal(w.x1, w.bin, day, 3, 4)
	require.Equal(t, 201, res.Status, "di luar tugas mengajar tetap boleh: "+string(res.Raw))
	assert.Equal(t, true, res.data()["outside_assignment"])
	assert.NotEmpty(t, res.data()["warning"])
	res = api.do(fiber.MethodGet, "/api/v1/journals/me", w.teacherToken, nil)
	require.Equal(t, 200, res.Status)
	outside := 0
	for _, it := range items(res) {
		if it.(map[string]any)["outside_assignment"] == true {
			outside++
		}
	}
	assert.Equal(t, 1, outside)

	// Realisasi: 14 hari pertama semester = 10 hari kerja = 2 minggu efektif.
	var start time.Time
	require.NoError(t, db.Raw(`SELECT start_date FROM semesters WHERE id = ?`, w.sem1).Row().Scan(&start))
	until := start.AddDate(0, 0, 13).Format("2006-01-02")
	for i := 0; i < 2; i++ {
		exec(t, db, `INSERT INTO teaching_journals (school_id, semester_id, academic_year_id, teacher_id, class_id, subject_id,
			journal_date, period_from, period_to, topic, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 3, 'Materi', ?)`,
			w.school, w.sem1, w.year, w.t1, w.x1, w.mtk, start.AddDate(0, 0, i).Format("2006-01-02"), w.t1)
	}
	slot := func(teacher, class, subject uuid.UUID, dow, from, to int) {
		exec(t, db, `INSERT INTO teaching_schedules (school_id, semester_id, academic_year_id, teacher_id, class_id, subject_id,
			day_of_week, period_from, period_to, source, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'manual', ?)`,
			w.school, w.sem1, w.year, teacher, class, subject, dow, from, to, teacher)
	}
	slot(w.t1, w.x1, w.mtk, 1, 1, 2)
	slot(w.t1, w.x1, w.mtk, 3, 1, 2) // total 4 JP/minggu: cocok
	slot(w.t1, w.x2, w.mtk, 2, 1, 2) // 2 dari 4 JP: kurang
	slot(w.t2, w.x2, w.bin, 4, 1, 2) // tanpa tugas mengajar

	res = api.do(fiber.MethodGet, "/api/v1/teaching-assignments/realization?until="+until, w.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	d := res.data()
	assert.EqualValues(t, 10, d["effective_days"])
	assert.EqualValues(t, 5, d["days_per_week"])
	assert.EqualValues(t, 2, d["effective_weeks"])
	list := items(res)
	require.Len(t, list, 3)
	x1 := byPair(t, list, w.t1, w.x1, w.mtk)
	assert.EqualValues(t, 8, x1["planned_hours"])
	assert.EqualValues(t, 6, x1["realized_hours"], "jurnal setelah until tidak dihitung")
	assert.EqualValues(t, 2, x1["meetings"])
	assert.EqualValues(t, 75, x1["percent"])
	assert.Equal(t, "match", x1["schedule_status"])
	assert.Equal(t, "under", byPair(t, list, w.t1, w.x2, w.mtk)["schedule_status"])
	assert.Equal(t, "unscheduled", byPair(t, list, w.t2, w.x1, w.bin)["schedule_status"])
	mismatches := d["schedule_mismatches"].([]any)
	require.Len(t, mismatches, 3)
	assert.Equal(t, "unassigned", byPair(t, mismatches, w.t2, w.x2, w.bin)["status"])
	sum := d["summary"].(map[string]any)
	assert.EqualValues(t, 3, sum["assignments"])
	assert.EqualValues(t, 22, sum["planned_hours"])
	assert.EqualValues(t, 6, sum["realized_hours"])
	assert.Empty(t, d["unassigned_journals"])

	res = api.do(fiber.MethodGet, "/api/v1/teaching-assignments/realization", w.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.EqualValues(t, 8, byPair(t, items(res), w.t1, w.x1, w.mtk)["realized_hours"], "sampai hari ini")
	unassigned := res.data()["unassigned_journals"].([]any)
	require.Len(t, unassigned, 1)
	assert.EqualValues(t, 2, byPair(t, unassigned, w.t1, w.x1, w.bin)["realized_hours"])
	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/teaching-assignments/realization?until=31-12-2026", w.admin, nil).Status)

	res = api.do(fiber.MethodGet, "/api/v1/teaching-assignments/me/realization?until="+until, w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Len(t, items(res), 2, "hanya tugas guru yang login")
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/teaching-assignments/realization", w.teacherToken, nil).Status)

	// Administrasi tidak aktif: jurnal bebas isi tanpa peringatan; laporan tetap bisa dibaca.
	exec(t, db, `UPDATE entitlements SET valid_from = now() - interval '40 days', valid_until = now() - interval '10 days'
		WHERE school_id = ? AND product = 'admin'`, w.school)
	time.Sleep(1100 * time.Millisecond) // cache status produk 1 detik
	res = api.do(fiber.MethodGet, "/api/v1/journals/options", w.teacherToken, nil)
	require.Equal(t, 200, res.Status)
	assert.Equal(t, "free", res.data()["source"])
	assert.Empty(t, items(res))
	res = journal(w.x2, w.bin, day, 5, 6)
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Nil(t, res.data()["outside_assignment"])
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/teaching-assignments/realization", w.admin, nil).Status)
}
