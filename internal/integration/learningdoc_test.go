//go:build integration

package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// memStore adalah penyimpanan objek di memori pengganti MinIO.
type memStore struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newMemStore() *memStore { return &memStore{objects: map[string][]byte{}} }

func (m *memStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = b
	return nil
}

func (m *memStore) PresignGet(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return "mem://" + key, nil
}

func (m *memStore) PresignDownload(_ context.Context, key string, _ time.Duration, _ string) (string, error) {
	return "mem://" + key + "?download", nil
}

func (m *memStore) Remove(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

// uploadForm mengirim multipart dengan field teks dan satu berkas.
func (c apiClient) uploadForm(path, token string, fields map[string]string, filename string, data []byte) apiResult {
	c.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		require.NoError(c.t, w.WriteField(k, v))
	}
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

func docxFile(t *testing.T) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("[Content_Types].xml")
	require.NoError(t, err)
	_, _ = f.Write([]byte("<Types/>"))
	require.NoError(t, w.Close())
	return buf.Bytes()
}

var pdfFile = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")

func login(t *testing.T, api apiClient, username string) string {
	t.Helper()
	res := api.do(fiber.MethodPost, "/api/v1/auth/login", "", map[string]any{"login": username, "password": "rahasia123"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	return res.data()["access_token"].(string)
}

// assignBasics: alokasi tingkat 10 dan tugas mengajar t1 MTK X-1, X-2 serta t2 BIN X-1.
func assignBasics(t *testing.T, api apiClient, w *adminWorld) {
	t.Helper()
	res := api.do(fiber.MethodPost, "/api/v1/curriculum-allocations/bulk", w.admin, map[string]any{"items": []map[string]any{
		{"grade_level": 10, "subject_id": w.mtk, "hours_per_week": 4}, {"grade_level": 10, "subject_id": w.bin, "hours_per_week": 3}}})
	require.Equal(t, 200, res.Status, string(res.Raw))
	res = api.do(fiber.MethodPost, "/api/v1/teaching-assignments/bulk", w.admin, map[string]any{"items": []map[string]any{
		{"teacher_id": w.t1, "class_id": w.x1, "subject_id": w.mtk, "hours_per_week": 4},
		{"teacher_id": w.t1, "class_id": w.x2, "subject_id": w.mtk, "hours_per_week": 4},
		{"teacher_id": w.t2, "class_id": w.x1, "subject_id": w.bin, "hours_per_week": 3}}})
	require.Equal(t, 201, res.Status, string(res.Raw))
}

func typeIDs(r apiResult) map[string]string {
	out := map[string]string{}
	for _, it := range r.Body["data"].([]any) {
		m := it.(map[string]any)
		out[m["code"].(string)] = m["id"].(string)
	}
	return out
}

func history(d map[string]any) []string {
	out := []string{}
	for _, h := range d["history"].([]any) {
		out = append(out, h.(map[string]any)["action"].(string))
	}
	return out
}

// TestLearningDocHTTP: preset (idempoten), pengaturan semester, kewajiban dari tugas mengajar, alur
// unggah → ajukan → revisi → ganti berkas → ajukan → terima → buka ulang dengan riwayat, validasi berkas,
// hak akses (guru lain, antrean), rekap kelengkapan dan ekspor, lalu produk tidak aktif.
func TestLearningDocHTTP(t *testing.T) {
	db := openDB(t)
	store := newMemStore()
	api := newAPIWithStore(t, db, store)
	w := newAdminWorld(t, db, api)
	assignBasics(t, api, w)
	t2Token := login(t, api, w.t2Username)

	// Preset idempoten.
	res := api.do(fiber.MethodPost, "/api/v1/learning-doc-types/presets", w.admin, map[string]any{"preset": "merdeka"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Len(t, res.data()["created"].([]any), 5)
	res = api.do(fiber.MethodPost, "/api/v1/learning-doc-types/presets", w.admin, map[string]any{"preset": "merdeka"})
	require.Equal(t, 200, res.Status)
	assert.Empty(t, res.data()["created"])
	assert.Len(t, res.data()["skipped"].([]any), 5)
	assert.Len(t, res.data()["items"].([]any), 5)
	assert.Equal(t, 400, api.do(fiber.MethodPost, "/api/v1/learning-doc-types/presets", w.admin, map[string]any{"preset": "x"}).Status)
	types := typeIDs(api.do(fiber.MethodGet, "/api/v1/learning-doc-types", w.admin, nil))
	require.Len(t, types, 5)
	res = api.do(fiber.MethodPost, "/api/v1/learning-doc-types", w.admin, map[string]any{"code": "prota", "name": "Ganda", "scope": "subject"})
	assert.Equal(t, 409, res.Status, "kode unik tanpa membedakan huruf")

	// Modul Ajar per kelas; KKTP tidak diminta semester ini; Prota batas waktu kemarin.
	res = api.do(fiber.MethodPut, "/api/v1/learning-doc-types/"+types["MODUL_AJAR"], w.admin, map[string]any{
		"code": "MODUL_AJAR", "name": "Modul Ajar", "scope": "class", "sort_order": 10})
	require.Equal(t, 200, res.Status, string(res.Raw))
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	res = api.do(fiber.MethodPut, "/api/v1/learning-doc-requirements", w.admin, map[string]any{"items": []map[string]any{
		{"doc_type_id": types["PROTA"], "due_date": yesterday}, {"doc_type_id": types["KKTP"], "is_active": false}}})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Len(t, items(res), 5)
	res = api.do(fiber.MethodPut, "/api/v1/learning-doc-requirements", w.admin, map[string]any{"items": []map[string]any{
		{"doc_type_id": uuid.New()}}})
	assert.Equal(t, 400, res.Status)

	// Kewajiban guru: MTK tingkat 10 (ATP, Prota, Promes) + Modul Ajar X-1 dan X-2.
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/me", w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	obs := items(res)
	require.Len(t, obs, 5)
	overdue := 0
	for _, it := range obs {
		m := it.(map[string]any)
		assert.Equal(t, "pending", m["status"])
		assert.Equal(t, w.t1.String(), m["teacher"].(map[string]any)["id"])
		if m["overdue"] == true {
			overdue++
			assert.Equal(t, "PROTA", m["doc_type"].(map[string]any)["code"])
			assert.Equal(t, []any{"X-1", "X-2"}, m["classes"])
		}
	}
	assert.Equal(t, 1, overdue)
	assert.EqualValues(t, 5, res.data()["summary"].(map[string]any)["required"])

	upload := func(token, docType, subject, grade, class, name string, data []byte) apiResult {
		fields := map[string]string{"doc_type_id": docType, "subject_id": subject}
		if grade != "" {
			fields["grade_level"] = grade
		}
		if class != "" {
			fields["class_id"] = class
		}
		return api.uploadForm("/api/v1/learning-docs/me/files", token, fields, name, data)
	}

	// Validasi unggahan.
	assert.Equal(t, 415, upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "prota.exe", pdfFile).Status)
	res = upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "prota.pdf", docxFile(t))
	assert.Equal(t, 415, res.Status, "isi tidak sesuai ekstensi")
	res = upload(w.teacherToken, types["PROTA"], w.bin.String(), "10", "", "prota.pdf", pdfFile)
	assert.Equal(t, "LEARNING_DOC_NOT_REQUIRED", res.Body["code"], "bukan mapel guru")
	res = upload(w.teacherToken, types["PROTA"], w.mtk.String(), "", w.x1.String(), "prota.pdf", pdfFile)
	assert.Equal(t, "LEARNING_DOC_NOT_REQUIRED", res.Body["code"], "scope subject memakai tingkat")
	res = upload(w.teacherToken, types["KKTP"], w.mtk.String(), "10", "", "kktp.pdf", pdfFile)
	assert.Equal(t, "LEARNING_DOC_NOT_REQUIRED", res.Body["code"], "tidak diminta semester ini")
	assert.Equal(t, 400, upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", w.x1.String(), "p.pdf", pdfFile).Status)

	// Unggah → ajukan.
	res = upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "prota.pdf", pdfFile)
	require.Equal(t, 201, res.Status, string(res.Raw))
	sub := res.data()
	subID := sub["id"].(string)
	assert.Equal(t, "pending", sub["status"])
	files := sub["files"].([]any)
	require.Len(t, files, 1)
	firstFile := files[0].(map[string]any)["media_id"].(string)
	assert.Contains(t, files[0].(map[string]any)["url"], "?download")
	assert.Len(t, store.objects, 1)

	res = api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+subID+"/submit", w.teacherToken, map[string]any{"note": "Mohon diperiksa"})
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "submitted", res.data()["status"])
	assert.EqualValues(t, 1, res.data()["version"])
	res = upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "prota2.pdf", pdfFile)
	assert.Equal(t, 409, res.Status)
	assert.Equal(t, "LEARNING_DOC_LOCKED", res.Body["code"])
	assert.Len(t, store.objects, 1, "berkas tidak disimpan saat terkunci")

	// Guru lain tidak dapat melihat atau mengunduh; antrean hanya untuk peninjau.
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/learning-docs/me/submissions/"+subID, t2Token, nil).Status)
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+subID+"/files/"+firstFile+"/url", t2Token, nil).Status)
	assert.Equal(t, 404, api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+subID+"/submit", t2Token, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions", w.teacherToken, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodPost, "/api/v1/learning-docs/submissions/"+subID+"/approve", w.teacherToken, nil).Status)
	assert.Equal(t, 403, api.do(fiber.MethodGet, "/api/v1/learning-docs/completeness", w.teacherToken, nil).Status)
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/me", t2Token, nil)
	require.Equal(t, 200, res.Status)
	assert.Len(t, items(res), 4, "BIN tingkat 10 (ATP, Prota, Promes) + Modul Ajar X-1")

	// Antrean peninjau.
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions", w.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	require.Len(t, items(res), 1)
	assert.Equal(t, "Bu Sari", items(res)[0].(map[string]any)["teacher"].(map[string]any)["name"])
	assert.Empty(t, items(api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions?status=approved", w.admin, nil)))
	assert.Empty(t, items(api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions?teacher_id="+w.t2.String(), w.admin, nil)))
	assert.Len(t, items(api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions?doc_type_id="+types["PROTA"]+"&subject_id="+w.mtk.String(), w.admin, nil)), 1)
	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions?status=selesai", w.admin, nil).Status)

	// Revisi (catatan wajib) → ganti berkas → ajukan ulang → terima → buka ulang.
	review := func(action, note string) apiResult {
		var body any
		if note != "" {
			body = map[string]any{"note": note}
		}
		return api.do(fiber.MethodPost, "/api/v1/learning-docs/submissions/"+subID+"/"+action, w.admin, body)
	}
	assert.Equal(t, 400, review("revision", "").Status)
	assert.Equal(t, "LEARNING_DOC_STATUS_INVALID", review("reopen", "x").Body["code"])
	res = review("revision", "Lengkapi alokasi waktu")
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "revision", res.data()["status"])
	assert.Equal(t, "Lengkapi alokasi waktu", res.data()["review_note"])
	res = api.do(fiber.MethodDelete, "/api/v1/learning-docs/me/submissions/"+subID+"/files/"+firstFile, w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Empty(t, res.data()["files"])
	res = api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+subID+"/submit", w.teacherToken, nil)
	assert.Equal(t, "LEARNING_DOC_EMPTY", res.Body["code"])
	res = upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "prota-revisi.docx", docxFile(t))
	require.Equal(t, 201, res.Status, string(res.Raw))
	assert.Equal(t, subID, res.data()["id"], "baris pengumpulan yang sama")
	res = api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+subID+"/submit", w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.EqualValues(t, 2, res.data()["version"])
	res = review("approve", "")
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "approved", res.data()["status"])
	assert.Equal(t, "Admin Uji", res.data()["reviewer"].(map[string]any)["name"])
	assert.Equal(t, "LEARNING_DOC_LOCKED", upload(w.teacherToken, types["PROTA"], w.mtk.String(), "10", "", "p.pdf", pdfFile).Body["code"],
		"setelah diterima tidak bisa diganti")
	res = review("reopen", "Format salah")
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Equal(t, "revision", res.data()["status"])
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/me/submissions/"+subID, w.teacherToken, nil)
	require.Equal(t, 200, res.Status)
	assert.Equal(t, []string{"upload", "submit", "revision", "remove", "upload", "submit", "approve", "reopen"}, history(res.data()))

	// Aksi peninjau tercatat di audit log sekolah (terbaru dulu).
	audits := api.do(fiber.MethodGet, "/api/v1/audit-logs?entity_type=learning_doc_submission&entity_id="+subID, w.admin, nil)
	require.Equal(t, 200, audits.Status, string(audits.Raw))
	var actions []string
	for _, it := range audits.Body["data"].([]any) {
		m := it.(map[string]any)
		actions = append(actions, m["action"].(string))
		assert.Equal(t, w.school.String(), m["school_id"])
		assert.Equal(t, "school_admin", m["actor_role"])
		assert.Equal(t, "Admin Uji", m["actor_name"])
	}
	assert.Equal(t, []string{"learning_doc_submission.reopen", "learning_doc_submission.approve",
		"learning_doc_submission.revision"}, actions)
	last := audits.Body["data"].([]any)[0].(map[string]any)["changes"].(map[string]any)
	assert.Equal(t, "approved", last["status_before"])
	assert.Equal(t, "Format salah", last["note"])
	newFile := res.data()["files"].([]any)[0].(map[string]any)["media_id"].(string)
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+subID+"/files/"+newFile+"/url", w.teacherToken, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	assert.Contains(t, res.data()["url"], "learning_doc/"+newFile+".docx")
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+subID+"/files/"+newFile+"/url", w.admin, nil).Status)
	assert.Equal(t, 404, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+subID+"/files/"+firstFile+"/url", w.admin, nil).Status,
		"berkas yang dihapus")
	var deleted int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM media_files WHERE id = ? AND deleted_at IS NOT NULL`, firstFile).Row().Scan(&deleted))
	assert.EqualValues(t, 1, deleted, "media berkas yang dihapus ditandai terhapus")

	// ATP diterima untuk rekap.
	res = upload(w.teacherToken, types["ATP"], w.mtk.String(), "10", "", "atp.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	require.Equal(t, 201, res.Status, string(res.Raw))
	atpID := res.data()["id"].(string)
	require.Equal(t, 200, api.do(fiber.MethodPost, "/api/v1/learning-docs/me/submissions/"+atpID+"/submit", w.teacherToken, nil).Status)
	require.Equal(t, 200, api.do(fiber.MethodPost, "/api/v1/learning-docs/submissions/"+atpID+"/approve", w.admin, nil).Status)

	// Rekap: wajib 9 (Sari 5, Budi 4); diterima 1; revisi 1; lewat batas 2 (Prota Sari revisi, Prota Budi).
	res = api.do(fiber.MethodGet, "/api/v1/learning-docs/completeness", w.admin, nil)
	require.Equal(t, 200, res.Status, string(res.Raw))
	school := res.data()["school"].(map[string]any)
	assert.EqualValues(t, 9, school["required"])
	assert.EqualValues(t, 1, school["approved"])
	assert.EqualValues(t, 1, school["revision"])
	assert.EqualValues(t, 7, school["pending"])
	assert.EqualValues(t, 2, school["overdue"])
	assert.EqualValues(t, 11.1, school["completion_percent"])
	byTeacher := res.data()["by_teacher"].([]any)
	require.Len(t, byTeacher, 2)
	sari := byTeacher[0].(map[string]any)
	assert.Equal(t, "Bu Sari", sari["teacher"].(map[string]any)["name"])
	assert.EqualValues(t, 20, sari["completion_percent"])
	assert.Len(t, res.data()["by_subject"].([]any), 2)
	byType := res.data()["by_doc_type"].([]any)
	require.Len(t, byType, 4, "KKTP tidak diminta")
	assert.Equal(t, "MODUL_AJAR", byType[0].(map[string]any)["doc_type"].(map[string]any)["code"])
	ex := api.do(fiber.MethodGet, "/api/v1/learning-docs/completeness/export", w.admin, nil)
	require.Equal(t, 200, ex.Status, string(ex.Raw))
	x, err := excelize.OpenReader(bytes.NewReader(ex.Raw))
	require.NoError(t, err)
	assert.Equal(t, []string{"Ringkasan", "Per Guru", "Per Mapel", "Per Jenis", "Rincian"}, x.GetSheetList())
	rows, _ := x.GetRows("Rincian")
	assert.Len(t, rows, 5+9, "judul, header, dan 9 kewajiban")
	_ = x.Close()

	// Jenis yang sudah dipakai tidak bisa dihapus atau diubah scope-nya.
	res = api.do(fiber.MethodDelete, "/api/v1/learning-doc-types/"+types["PROTA"], w.admin, nil)
	assert.Equal(t, "IN_USE", res.Body["code"])
	res = api.do(fiber.MethodPut, "/api/v1/learning-doc-types/"+types["PROTA"], w.admin, map[string]any{
		"code": "PROTA", "name": "Program Tahunan", "scope": "class"})
	assert.Equal(t, "IN_USE", res.Body["code"])
	assert.Equal(t, 200, api.do(fiber.MethodDelete, "/api/v1/learning-doc-types/"+types["KKTP"], w.admin, nil).Status)

	// Produk Administrasi tidak aktif: tulis 403, baca tetap boleh.
	exec(t, db, `UPDATE entitlements SET valid_from = now() - interval '40 days', valid_until = now() - interval '10 days'
		WHERE school_id = ? AND product = 'admin'`, w.school)
	time.Sleep(1100 * time.Millisecond) // cache status produk 1 detik
	res = upload(w.teacherToken, types["PROMES"], w.mtk.String(), "10", "", "promes.pdf", pdfFile)
	assert.Equal(t, 403, res.Status)
	assert.Equal(t, "PRODUCT_INACTIVE", res.Body["code"])
	assert.Equal(t, 403, api.do(fiber.MethodPost, "/api/v1/learning-doc-types/presets", w.admin, map[string]any{"preset": "k13"}).Status)
	assert.Equal(t, 403, review("approve", "").Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/learning-docs/me", w.teacherToken, nil).Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/learning-docs/completeness", w.admin, nil).Status)
	assert.Equal(t, 200, api.do(fiber.MethodGet, "/api/v1/learning-docs/submissions/"+subID+"/files/"+newFile+"/url", w.teacherToken, nil).Status)
}

// TestLearningDocConstraints: satu pengumpulan per kewajiban dan tepat satu target (tingkat/kelas).
func TestLearningDocConstraints(t *testing.T) {
	db := openDB(t)
	w := newWorld(t, db, "Asia/Jakarta")
	subject, docType := uuid.New(), uuid.New()
	exec(t, db, `INSERT INTO subjects (id, school_id, code, name) VALUES (?, ?, 'MTK', 'Matematika')`, subject, w.school)
	exec(t, db, `INSERT INTO learning_doc_types (id, school_id, code, name) VALUES (?, ?, 'PROTA', 'Program Tahunan')`, docType, w.school)
	insert := func(db *gorm.DB, grade any, class any) error {
		return db.Exec(`INSERT INTO learning_doc_submissions (school_id, semester_id, doc_type_id, teacher_id, subject_id,
			grade_level, class_id) VALUES (?, ?, ?, ?, ?, ?, ?)`, w.school, w.sem1, docType, w.admin, subject, grade, class).Error
	}
	require.NoError(t, insert(db, 10, nil))
	assert.Error(t, insert(db, 10, nil), "duplikat tingkat")
	require.NoError(t, insert(db, 11, nil))
	require.NoError(t, insert(db, nil, w.class))
	assert.Error(t, insert(db, nil, w.class), "duplikat kelas")
	assert.Error(t, insert(db, 10, w.class), "tidak boleh keduanya")
	assert.Error(t, insert(db, nil, nil), "wajib salah satu")
	assert.Error(t, db.Exec(`INSERT INTO learning_doc_types (school_id, code, name) VALUES (?, 'prota', 'Ganda')`, w.school).Error)
}
