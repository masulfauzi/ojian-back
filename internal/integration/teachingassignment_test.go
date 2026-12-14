//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"mime/multipart"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// upload mengirim file multipart pada field "file".
func (c apiClient) upload(path, token, filename string, data []byte) apiResult {
	c.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", filename)
	require.NoError(c.t, err)
	_, _ = part.Write(data)
	require.NoError(c.t, w.Close())
	req := httptest.NewRequest(fiber.MethodPost, path, &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.app.Test(req, 30_000)
	require.NoError(c.t, err)
	raw, _ := io.ReadAll(res.Body)
	out := apiResult{Status: res.StatusCode, Raw: raw, Type: res.Header.Get("Content-Type")}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

// adminWorld: sekolah terdaftar lewat API (trial admin aktif), dua tahun pelajaran, guru, dan mapel.
type adminWorld struct {
	school                  uuid.UUID
	admin, teacherToken     string
	year, year2             uuid.UUID
	sem1, sem2, sem3        uuid.UUID
	x1, x2, nextX1          uuid.UUID
	mtk, bin                uuid.UUID
	t1, t2, inactive, staff uuid.UUID
	t1Username, t2Username  string
}

func newAdminWorld(t *testing.T, db *gorm.DB, api apiClient) *adminWorld {
	t.Helper()
	npsn := fmt.Sprintf("%08d", rand.Intn(1e8))
	tag := uuid.NewString()[:8]
	reg := api.do(fiber.MethodPost, "/api/v1/auth/register-school", "", map[string]any{
		"npsn": npsn, "school_name": "SMA Uji Administrasi " + tag, "education_level": "SMA",
		"admin_name": "Admin Uji", "admin_username": "adm" + tag, "admin_email": "adm" + tag + "@contoh.sch.id",
		"password": "Rahasia123"})
	require.Equal(t, 201, reg.Status, string(reg.Raw))
	w := &adminWorld{admin: reg.data()["access_token"].(string), year: uuid.New(), year2: uuid.New(), sem1: uuid.New(),
		sem2: uuid.New(), sem3: uuid.New(), x1: uuid.New(), x2: uuid.New(), nextX1: uuid.New(), mtk: uuid.New(), bin: uuid.New(),
		t1: uuid.New(), t2: uuid.New(), inactive: uuid.New(), staff: uuid.New()}
	require.NoError(t, db.Raw(`SELECT id FROM schools WHERE npsn = ?`, npsn).Row().Scan(&w.school))

	exec(t, db, `INSERT INTO academic_years (id, school_id, name, start_date, end_date) VALUES
		(?, ?, '2026/2027', current_date - 60, current_date + 300), (?, ?, '2027/2028', current_date + 301, current_date + 660)`,
		w.year, w.school, w.year2, w.school)
	exec(t, db, `INSERT INTO semesters (id, school_id, academic_year_id, term, start_date, end_date, is_active) VALUES
		(?, ?, ?, 1, current_date - 30, current_date + 90, true),
		(?, ?, ?, 2, current_date + 91, current_date + 300, false),
		(?, ?, ?, 1, current_date + 301, current_date + 480, false)`,
		w.sem1, w.school, w.year, w.sem2, w.school, w.year, w.sem3, w.school, w.year2)
	exec(t, db, `INSERT INTO classes (id, school_id, academic_year_id, name, grade_level) VALUES
		(?, ?, ?, 'X-1', 10), (?, ?, ?, 'X-2', 10), (?, ?, ?, 'X-1', 10)`,
		w.x1, w.school, w.year, w.x2, w.school, w.year, w.nextX1, w.school, w.year2)
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'MTK', 'Matematika'), (?, ?, 'BIN', 'Bahasa Indonesia')`,
		w.mtk, w.school, w.bin, w.school)

	hash, err := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.MinCost)
	require.NoError(t, err)
	w.t1Username, w.t2Username = "sari"+tag, "budi"+tag
	users := []struct {
		id              uuid.UUID
		name, username  string
		active, teacher bool
	}{
		{w.t1, "Bu Sari", w.t1Username, true, true},
		{w.t2, "Pak Budi", w.t2Username, true, true},
		{w.inactive, "Pak Nonaktif", "non" + tag, false, true},
		{w.staff, "Staf TU", "tu" + tag, true, false},
	}
	for _, u := range users {
		exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash, is_active) VALUES (?, ?, ?, ?, ?, ?)`,
			u.id, w.school, u.name, u.username, string(hash), u.active)
		if u.teacher {
			exec(t, db, `INSERT INTO user_roles (user_id, role_id, is_default)
				SELECT ?, id, true FROM roles WHERE code = 'teacher' AND school_id IS NULL`, u.id)
		}
	}
	login := api.do(fiber.MethodPost, "/api/v1/auth/login", "", map[string]any{"login": w.t1Username, "password": "rahasia123"})
	require.Equal(t, 200, login.Status, string(login.Raw))
	w.teacherToken = login.data()["access_token"].(string)
	return w
}

func items(r apiResult) []any {
	if l, ok := r.data()["items"].([]any); ok {
		return l
	}
	return nil
}

func importFile(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sh := f.GetSheetName(0)
	for i, r := range rows {
		for j, v := range r {
			cell, _ := excelize.CoordinatesToCellName(j+1, i+1)
			require.NoError(t, f.SetCellStr(sh, cell, v))
		}
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return buf.Bytes()
}

// TestTeachingAssignmentHTTP: struktur kurikulum, CRUD tugas mengajar dengan validasi (role guru, kelas,
// alokasi), tugas tambahan, laporan validasi, rekap beban termasuk tugas tambahan, impor Excel dengan
// error per baris, salin semester (satu tahun dan lintas tahun), dokumen SK, lalu produk tidak aktif
// (tulis 403, baca dan pratinjau tetap boleh).
func TestTeachingAssignmentHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	w := newAdminWorld(t, db, api)
	const base = "/api/v1/teaching-assignments"
	assign := func(teacher, class, subject uuid.UUID, hours int, role string) apiResult {
		body := map[string]any{"teacher_id": teacher, "class_id": class, "subject_id": subject, "hours_per_week": hours}
		if role != "" {
			body["role"] = role
		}
		return api.do(fiber.MethodPost, base, w.admin, body)
	}

	// Struktur kurikulum tingkat 10: MTK 4 JP, BIN 3 JP.
	res := api.do(fiber.MethodPost, "/api/v1/curriculum-allocations/bulk", w.admin, map[string]any{"items": []map[string]any{
		{"grade_level": 10, "subject_id": w.mtk, "hours_per_week": 4}, {"grade_level": 10, "subject_id": w.bin, "hours_per_week": 3}}})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.EqualValues(t, 2, res.data()["saved"])
	res = api.do(fiber.MethodPost, "/api/v1/curriculum-allocations", w.admin, map[string]any{
		"grade_level": 10, "subject_id": w.mtk, "hours_per_week": 2})
	assert.Equal(t, 409, res.Status, "alokasi ganda")
	res = api.do(fiber.MethodGet, "/api/v1/curriculum-allocations?grade_level=10", w.admin, nil)
	require.Equal(t, 200, res.Status)
	assert.Len(t, items(res), 2)

	// CRUD dan validasi.
	res = assign(w.t1, w.x1, w.mtk, 3, "")
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Equal(t, "main", res.data()["role"])
	mainID := res.data()["id"].(string)

	res = assign(w.t2, w.x1, w.mtk, 2, "")
	assert.Equal(t, 422, res.Status)
	assert.Equal(t, "ALLOCATION_EXCEEDED", res.Body["code"])
	assert.Contains(t, res.Body["message"], "melebihi alokasi kurikulum: alokasi 4 JP, sudah dibagi 3 JP, diminta 2 JP")
	res = assign(w.t2, w.x1, w.mtk, 1, "main")
	assert.Equal(t, 409, res.Status)
	assert.Equal(t, "MAIN_TEACHER_EXISTS", res.Body["code"])
	res = assign(w.inactive, w.x1, w.bin, 1, "")
	assert.Equal(t, "NOT_A_TEACHER", res.Body["code"], "guru nonaktif")
	res = assign(w.staff, w.x1, w.bin, 1, "")
	assert.Equal(t, "NOT_A_TEACHER", res.Body["code"], "pengguna tanpa role teacher")
	res = assign(w.t1, w.nextX1, w.mtk, 1, "")
	assert.Equal(t, "CLASS_NOT_IN_SEMESTER", res.Body["code"], "kelas tahun pelajaran lain")

	res = assign(w.t2, w.x1, w.mtk, 1, "")
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Equal(t, "team", res.data()["role"], "team teaching otomatis")
	teamID := res.data()["id"].(string)
	res = api.do(fiber.MethodPut, base+"/"+teamID, w.admin, map[string]any{"hours_per_week": 2})
	assert.Equal(t, "ALLOCATION_EXCEEDED", res.Body["code"], "ubah JP juga dibatasi alokasi")
	res = api.do(fiber.MethodPut, base+"/"+teamID, w.admin, map[string]any{"notes": "Praktikum"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "Praktikum", res.data()["notes"])
	assert.Equal(t, 200, api.do(fiber.MethodGet, base+"/"+mainID, w.admin, nil).Status)

	// Bulk: semua atau tidak sama sekali.
	res = api.do(fiber.MethodPost, base+"/bulk", w.admin, map[string]any{"items": []map[string]any{
		{"teacher_id": w.t1, "class_id": w.x2, "subject_id": w.bin, "hours_per_week": 3},
		{"teacher_id": w.t2, "class_id": w.x2, "subject_id": w.bin, "hours_per_week": 1}}})
	assert.Equal(t, 400, res.Status, string(res.Raw))
	assert.Contains(t, string(res.Raw), "items[1]")
	res = api.do(fiber.MethodGet, base+"?class_id="+w.x2.String(), w.admin, nil)
	assert.Empty(t, items(res), "bulk gagal tidak menyimpan apa pun")

	// Tugas tambahan.
	res = api.do(fiber.MethodPost, "/api/v1/duty-types", w.admin, map[string]any{"name": "Wali Kelas", "default_equivalent_hours": 2})
	require.Equal(t, 201, res.Status, string(res.Raw))
	dutyType := res.data()["id"].(string)
	res = api.do(fiber.MethodPost, "/api/v1/additional-duties", w.admin, map[string]any{"teacher_id": w.t1, "duty_type_id": dutyType})
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Equal(t, "Wali Kelas", res.data()["name"])
	assert.EqualValues(t, 2, res.data()["equivalent_hours"])
	res = api.do(fiber.MethodPost, "/api/v1/additional-duties", w.admin, map[string]any{"teacher_id": w.t1, "duty_type_id": dutyType})
	assert.Equal(t, "DUTY_EXISTS", res.Body["code"])
	res = api.do(fiber.MethodPost, "/api/v1/additional-duties", w.admin, map[string]any{"teacher_id": w.t2,
		"name": "Pembina OSIS", "equivalent_hours": 1.5})
	require.Equal(t, 201, res.Status, string(res.Raw))
	res = api.do(fiber.MethodDelete, "/api/v1/duty-types/"+dutyType, w.admin, nil)
	assert.Equal(t, "IN_USE", res.Body["code"], "preset yang dipakai tidak bisa dihapus")

	// Laporan validasi: X-1 MTK lengkap; X-1 BIN, X-2 MTK, X-2 BIN belum ada guru.
	res = api.do(fiber.MethodGet, base+"/validation", w.admin, nil)
	require.Equal(t, 200, res.Status)
	sum := res.data()["summary"].(map[string]any)
	assert.EqualValues(t, 4, sum["pairs"])
	assert.EqualValues(t, 1, sum["complete"])
	assert.EqualValues(t, 3, sum["unassigned"])
	assert.Len(t, items(res), 3)

	// Rekap beban termasuk tugas tambahan.
	recap := func() map[string]map[string]any {
		res := api.do(fiber.MethodGet, "/api/v1/workload", w.admin, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		out := map[string]map[string]any{}
		for _, it := range items(res) {
			m := it.(map[string]any)
			out[m["teacher"].(map[string]any)["name"].(string)] = m
		}
		return out
	}
	r := recap()
	assert.EqualValues(t, 3, r["Bu Sari"]["teaching_hours"])
	assert.EqualValues(t, 2, r["Bu Sari"]["duty_hours"])
	assert.EqualValues(t, 5, r["Bu Sari"]["total_hours"])
	assert.Equal(t, "below", r["Bu Sari"]["status"])
	assert.EqualValues(t, 2.5, r["Pak Budi"]["total_hours"])
	assert.NotContains(t, r, "Pak Nonaktif")
	res = api.do(fiber.MethodPut, "/api/v1/workload/settings", w.admin, map[string]any{"min_weekly_hours": 4, "max_weekly_hours": 6,
		"principal_name": "Drs. Ahmad", "principal_nip": "196801011990031001", "sk_city": "Semarang"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	r = recap()
	assert.Equal(t, "ok", r["Bu Sari"]["status"])
	assert.Equal(t, "below", r["Pak Budi"]["status"])
	res = api.do(fiber.MethodGet, base+"/matrix", w.admin, nil)
	require.Equal(t, 200, res.Status)
	assert.Len(t, res.data()["cells"].([]any), 4)

	// Guru: beban dan tugas miliknya; tidak bisa mengelola pembagian tugas.
	res = api.do(fiber.MethodGet, "/api/v1/workload/me", w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.EqualValues(t, 5, res.data()["total_hours"])
	assert.Len(t, res.data()["duties"].([]any), 1)
	res = api.do(fiber.MethodGet, base+"/me", w.teacherToken, nil)
	require.Equal(t, 200, res.Status)
	assert.Len(t, items(res), 1)
	assert.Equal(t, 403, api.do(fiber.MethodGet, base, w.teacherToken, nil).Status)
	assert.Equal(t, 403, assignAs(api, w.teacherToken, w.t1, w.x2, w.mtk).Status)

	// Impor Excel: template, lalu file dengan error per baris (pratinjau tidak menyimpan).
	tpl := api.do(fiber.MethodGet, base+"/import/template", w.admin, nil)
	require.Equal(t, 200, tpl.Status)
	x, err := excelize.OpenReader(bytes.NewReader(tpl.Raw))
	require.NoError(t, err)
	header, _ := x.GetRows("Pembagian Tugas")
	_ = x.Close()
	assert.Equal(t, []string{"guru", "kelas", "mapel", "jp", "peran", "catatan"}, header[0])
	file := importFile(t, [][]string{
		{"guru", "kelas", "mapel", "jp", "peran", "catatan"},
		{w.t1Username, "X-2", "MTK", "4", "utama", ""},           // 2: berhasil
		{"tidakada", "X-2", "BIN", "2", "", ""},                  // 3: guru tidak ditemukan
		{w.t2Username, "X-2", "Bahasa Indonesia", "abc", "", ""}, // 4: jp bukan angka
		{w.t2Username, "X-2", "MTK", "1", "tim", ""},             // 5: melebihi alokasi (4 + 1 > 4)
		{}, // baris kosong dilewati
		{w.t2Username, "XII-9", "MTK", "1", "", ""},           // 7: kelas tidak ada
		{w.t2Username, "X-2", "BIN", "3", "", "Kelas bahasa"}, // 8: berhasil
	})
	check := func(res apiResult) {
		require.Equal(t, 200, res.Status, string(res.Raw))
		d := res.data()
		assert.EqualValues(t, 6, d["total"])
		assert.EqualValues(t, 2, d["created"])
		assert.EqualValues(t, 4, d["failed"])
		rows := map[float64]map[string]any{}
		for _, it := range d["rows"].([]any) {
			m := it.(map[string]any)
			rows[m["row"].(float64)] = m
		}
		assert.Equal(t, "created", rows[2]["status"])
		assert.Contains(t, rows[3]["message"], "guru: tidak ditemukan")
		assert.Contains(t, rows[4]["message"], "jp: wajib bilangan bulat")
		assert.Contains(t, rows[5]["message"], "melebihi alokasi kurikulum")
		assert.Contains(t, rows[7]["message"], "kelas XII-9 tidak ada")
		assert.Equal(t, "created", rows[8]["status"])
	}
	check(api.upload(base+"/import/preview", w.admin, "pembagian.xlsx", file))
	assert.Empty(t, items(api.do(fiber.MethodGet, base+"?class_id="+w.x2.String(), w.admin, nil)), "pratinjau tidak menyimpan")
	check(api.upload(base+"/import", w.admin, "pembagian.xlsx", file))
	assert.Len(t, items(api.do(fiber.MethodGet, base+"?class_id="+w.x2.String(), w.admin, nil)), 2)
	res = api.upload(base+"/import", w.admin, "pembagian.csv", file)
	assert.Equal(t, 400, res.Status)

	// Salin semester (satu tahun pelajaran): semua tugas mengajar dan tugas tambahan.
	copyTo := func(target, source uuid.UUID, preview bool) apiResult {
		path := base + "/copy"
		if preview {
			path += "/preview"
		}
		return api.do(fiber.MethodPost, path+"?semester_id="+target.String(), w.admin, map[string]any{"source_semester_id": source})
	}
	res = copyTo(w.sem2, w.sem1, true)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, false, res.data()["applied"])
	assert.EqualValues(t, 4, res.data()["assignments"].(map[string]any)["copied"])
	assert.Empty(t, items(api.do(fiber.MethodGet, base+"?semester_id="+w.sem2.String(), w.admin, nil)), "pratinjau tidak menyimpan")
	res = copyTo(w.sem2, w.sem1, false)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, false, res.data()["cross_year"])
	assert.EqualValues(t, 4, res.data()["assignments"].(map[string]any)["copied"])
	assert.EqualValues(t, 2, res.data()["duties"].(map[string]any)["copied"])
	res = copyTo(w.sem2, w.sem1, false)
	assert.EqualValues(t, 0, res.data()["assignments"].(map[string]any)["copied"], "salin ulang: sudah ada")
	assert.EqualValues(t, 4, res.data()["assignments"].(map[string]any)["skipped"])
	assert.EqualValues(t, 2, res.data()["duties"].(map[string]any)["skipped"])
	assert.Equal(t, 400, copyTo(w.sem1, w.sem1, false).Status, "asal = tujuan")

	// Lintas tahun: X-1 terpetakan berdasarkan nama, X-2 tidak ada di 2027/2028.
	res = copyTo(w.sem3, w.sem1, false)
	require.Equal(t, 200, res.Status, string(res.Raw))
	d := res.data()
	assert.Equal(t, true, d["cross_year"])
	assert.Equal(t, []any{"X-2"}, d["unmapped_classes"])
	a := d["assignments"].(map[string]any)
	assert.EqualValues(t, 2, a["copied"])
	assert.EqualValues(t, 2, a["skipped"])
	for _, it := range a["items"].([]any) {
		m := it.(map[string]any)
		if m["status"] == "skipped" {
			assert.Equal(t, "class_unmapped", m["reason"])
		} else {
			assert.Equal(t, w.nextX1.String(), m["target_class"].(map[string]any)["id"])
		}
	}

	// Dokumen.
	sk := api.do(fiber.MethodGet, base+"/export/sk?sk_number=421/001&sk_date=2026-07-13", w.admin, nil)
	require.Equal(t, 200, sk.Status, string(sk.Raw))
	assert.Equal(t, "application/pdf", sk.Type)
	assert.Equal(t, "%PDF", string(sk.Raw[:4]))
	sk = api.do(fiber.MethodGet, base+"/export/sk?format=xlsx&sk_number=421/001&sk_date=2026-07-13", w.admin, nil)
	require.Equal(t, 200, sk.Status)
	x, err = excelize.OpenReader(bytes.NewReader(sk.Raw))
	require.NoError(t, err)
	v, _ := x.GetCellValue("Lampiran SK", "A2")
	assert.Contains(t, v, "421/001")
	assert.Contains(t, v, "13 Juli 2026")
	_ = x.Close()
	assert.Equal(t, 400, api.do(fiber.MethodGet, base+"/export/sk?format=doc", w.admin, nil).Status)
	assert.Equal(t, 400, api.do(fiber.MethodGet, base+"/export/sk?sk_date=13-07-2026", w.admin, nil).Status)
	rec := api.do(fiber.MethodGet, "/api/v1/workload/export", w.admin, nil)
	require.Equal(t, 200, rec.Status)
	x, err = excelize.OpenReader(bytes.NewReader(rec.Raw))
	require.NoError(t, err)
	assert.Equal(t, []string{"Rekap", "Rincian", "Tugas Tambahan"}, x.GetSheetList())
	_ = x.Close()

	res = api.do(fiber.MethodDelete, base+"/"+teamID, w.admin, nil)
	assert.Equal(t, 200, res.Status)
	assert.Equal(t, 404, api.do(fiber.MethodDelete, base+"/"+teamID, w.admin, nil).Status)

	// Produk Administrasi tidak aktif: tulis 403, baca dan pratinjau tetap boleh.
	exec(t, db, `UPDATE entitlements SET valid_from = now() - interval '40 days', valid_until = now() - interval '10 days'
		WHERE school_id = ? AND product = 'admin'`, w.school)
	time.Sleep(1100 * time.Millisecond) // cache status produk 1 detik
	res = assign(w.t2, w.x1, w.bin, 1, "")
	assert.Equal(t, 403, res.Status)
	assert.Equal(t, "PRODUCT_INACTIVE", res.Body["code"])
	for _, path := range []string{"/api/v1/additional-duties", "/api/v1/duty-types", "/api/v1/curriculum-allocations"} {
		assert.Equal(t, 403, api.do(fiber.MethodPost, path, w.admin, map[string]any{}).Status, path)
	}
	assert.Equal(t, 403, api.do(fiber.MethodPut, "/api/v1/workload/settings", w.admin, map[string]any{"max_weekly_hours": 40}).Status)
	assert.Equal(t, 403, copyTo(w.sem2, w.sem1, false).Status)
	assert.Equal(t, 403, api.upload(base+"/import", w.admin, "pembagian.xlsx", file).Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, base, w.admin, nil).Status, "baca tetap boleh")
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/workload", w.admin, nil).Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/workload/me", w.teacherToken, nil).Status)
	assert.Equal(t, 200, copyTo(w.sem2, w.sem1, true).Status, "pratinjau salin dikecualikan")
	assert.Equal(t, 200, api.upload(base+"/import/preview", w.admin, "pembagian.xlsx", file).Status, "pratinjau impor dikecualikan")

	// Pengguna platform dikecualikan dari guard.Product.
	platform := platformToken(t, db, api)
	res = api.do(fiber.MethodPut, "/api/v1/workload/settings?school_id="+w.school.String(), platform, map[string]any{
		"school_id": w.school, "min_weekly_hours": 24, "max_weekly_hours": 40})
	assert.Equal(t, 200, res.Status, string(res.Raw))
}

func assignAs(api apiClient, token string, teacher, class, subject uuid.UUID) apiResult {
	return api.do(fiber.MethodPost, "/api/v1/teaching-assignments", token, map[string]any{
		"teacher_id": teacher, "class_id": class, "subject_id": subject, "hours_per_week": 1})
}

// TestTeachingAssignmentConstraints: FK gabungan menolak kelas lintas tahun dan guru sekolah lain
// langsung di database; satu guru utama per mapel-kelas.
func TestTeachingAssignmentConstraints(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	other := newWorld(t, db, "Asia/Jakarta")
	subject := uuid.New()
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'MTK', 'Matematika')`, subject, w.school)
	insert := func(teacher, class uuid.UUID, role string) error {
		return db.Exec(`INSERT INTO teaching_assignments (school_id, academic_year_id, semester_id, teacher_id, class_id, subject_id,
			hours_per_week, role, created_by) VALUES (?, ?, ?, ?, ?, ?, 2, ?, ?)`,
			w.school, w.year, w.sem1, teacher, class, subject, role, w.admin).Error
	}
	require.NoError(t, insert(w.admin, w.class, "main"))
	assert.Error(t, insert(w.admin, w.class, "team"), "unik (semester, guru, kelas, mapel)")
	t2 := uuid.New()
	exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, 'Guru 2', ?, 'x')`,
		t2, w.school, "g2"+t2.String()[:8])
	assert.Error(t, insert(t2, w.class, "main"), "satu guru utama per mapel-kelas")
	require.NoError(t, insert(t2, w.class, "team"))
	assert.Error(t, insert(other.admin, w.class, "team"), "guru sekolah lain")
	assert.Error(t, insert(t2, other.class, "team"), "kelas sekolah lain")
}
