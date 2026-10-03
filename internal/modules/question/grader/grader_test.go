package grader

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// soal contoh per jenis (format bagian 6 soal.md): content, answer_key, bobot.
type sample struct {
	content, key string
	points       float64
}

var samples = map[string]sample{
	"single_choice": {`{"prompt":"<p>Perangkat keluaran?</p>","options":[{"id":"o1","text":"Papan ketik"},{"id":"o2","text":"Monitor"},{"id":"o3","text":"Tetikus"},{"id":"o4","text":"Semua salah","fixed":true}],"shuffle_options":true}`,
		`{"correct":"o2"}`, 1},
	"multiple_choice": {`{"prompt":"<p>Pilih dua bahasa pemrograman</p>","options":[{"id":"o1","text":"Python"},{"id":"o2","text":"HTML"},{"id":"o3","text":"Go"},{"id":"o4","text":"PostgreSQL"}],"shuffle_options":true,"min_select":1,"max_select":2}`,
		`{"correct":["o1","o3"]}`, 2},
	"true_false": {`{"prompt":"<p>Go dikompilasi.</p>","labels":{"true":"Benar","false":"Salah"}}`, `{"correct":true}`, 1},
	"short_answer": {`{"prompt":"<p>Protokol web terenkripsi?</p>","max_length":50}`,
		`{"accepted":["HTTPS","HTTP over TLS"],"match":{"case_sensitive":false}}`, 1},
	"essay": {`{"prompt":"<p>Jelaskan PK dan FK.</p>","max_length":3000}`,
		`{"model_answer":"<p>...</p>","rubric":[{"id":"k1","criterion":"PK","max_points":3},{"id":"k2","criterion":"FK","max_points":3},{"id":"k3","criterion":"Contoh","max_points":2}],"keywords":["unik"]}`, 8},
	"true_false_group": {`{"prompt":"<p>Benar/salah</p>","statements":[{"id":"s1","text":"A"},{"id":"s2","text":"B"},{"id":"s3","text":"C"}]}`,
		`{"correct":{"s1":true,"s2":false,"s3":false}}`, 3},
	"matching": {`{"prompt":"<p>Jodohkan</p>","left":[{"id":"l1","text":"Python"},{"id":"l2","text":"HTML"},{"id":"l3","text":"SQL"}],"right":[{"id":"r1","text":"kueri"},{"id":"r2","text":"markup"},{"id":"r3","text":"umum"},{"id":"r4","text":"OS"}],"allow_reuse":false}`,
		`{"pairs":{"l1":"r3","l2":"r2","l3":"r1"}}`, 3},
	"ordering": {`{"prompt":"<p>Urutkan SDLC</p>","items":[{"id":"i3","text":"Implementasi"},{"id":"i1","text":"Analisis"},{"id":"i4","text":"Pengujian"},{"id":"i2","text":"Perancangan"}]}`,
		`{"order":["i1","i2","i3","i4"]}`, 3},
	"categorize": {`{"prompt":"<p>Kelompokkan</p>","categories":[{"id":"c1","label":"Masukan"},{"id":"c2","label":"Keluaran"}],"items":[{"id":"i1","text":"Tetikus"},{"id":"i2","text":"Pencetak"},{"id":"i3","text":"Pemindai"},{"id":"i4","text":"Speaker"}]}`,
		`{"placement":{"i1":"c1","i2":"c2","i3":"c1","i4":"c2"}}`, 4},
	"numeric": {`{"prompt":"<p>Luas lingkaran r=7</p>","unit_label":"cm²"}`, `{"value":154,"tolerance":0,"tolerance_type":"absolute"}`, 1},
	"fill_blank": {`{"prompt":"<p>Lengkapi</p>","template":"<p>Baca: {{b1}}, tambah: {{b2}}.</p>","blanks":[{"id":"b1","kind":"text","max_length":20},{"id":"b2","kind":"select","ui":"dropdown","options":[{"id":"o1","text":"INSERT"},{"id":"o2","text":"UPDATE"},{"id":"o3","text":"DELETE"}]}]}`,
		`{"blanks":{"b1":{"accepted":["SELECT"],"match":{"case_sensitive":false}},"b2":{"correct":"o1"}}}`, 2},
}

func g(t *testing.T, code string) Grader {
	t.Helper()
	gr, ok := Get(code)
	require.True(t, ok, "grader %s terdaftar", code)
	return gr
}

func grade(t *testing.T, code, scoring, answer string) GradeResult {
	t.Helper()
	s := samples[code]
	var ans json.RawMessage
	if answer != "" {
		ans = json.RawMessage(answer)
	}
	if scoring == "" {
		scoring = `{"mode":"all_or_nothing"}`
	}
	res, err := g(t, code).Grade(GradeInput{Content: json.RawMessage(s.content), Key: json.RawMessage(s.key),
		Scoring: json.RawMessage(scoring), Answer: ans})
	require.NoError(t, err)
	return res
}

func TestRegistryHasStage1And2(t *testing.T) {
	assert.Len(t, Types(), 11)
	for code := range samples {
		_, ok := Get(code)
		assert.True(t, ok, code)
	}
	_, ok := Get("hotspot")
	assert.False(t, ok, "jenis tahap 3 belum punya grader")
}

func TestSamplesAreValid(t *testing.T) {
	for code, s := range samples {
		t.Run(code, func(t *testing.T) {
			err := g(t, code).ValidateQuestion(json.RawMessage(s.content), json.RawMessage(s.key), nil, s.points)
			assert.NoError(t, err)
		})
	}
}

func TestValidateQuestionRejects(t *testing.T) {
	cases := []struct {
		name, code, content, key, scoring string
		points                            float64
	}{
		{"prompt kosong", "single_choice", `{"prompt":"","options":[{"id":"o1","text":"a"},{"id":"o2","text":"b"}]}`, `{"correct":"o1"}`, "", 1},
		{"ID opsi ganda", "single_choice", `{"prompt":"p","options":[{"id":"o1","text":"a"},{"id":"o1","text":"b"}]}`, `{"correct":"o1"}`, "", 1},
		{"opsi kurang dari 2", "single_choice", `{"prompt":"p","options":[{"id":"o1","text":"a"}]}`, `{"correct":"o1"}`, "", 1},
		{"kunci bukan opsi", "single_choice", samples["single_choice"].content, `{"correct":"o9"}`, "", 1},
		{"parsial tidak didukung", "single_choice", samples["single_choice"].content, `{"correct":"o2"}`, `{"mode":"partial"}`, 1},
		{"penalti di luar 0..1", "single_choice", samples["single_choice"].content, `{"correct":"o2"}`, `{"mode":"all_or_nothing","wrong_penalty":2}`, 1},
		{"tanpa jawaban benar", "multiple_choice", samples["multiple_choice"].content, `{"correct":[]}`, "", 1},
		{"jawaban benar > max_select", "multiple_choice", samples["multiple_choice"].content, `{"correct":["o1","o2","o3"]}`, "", 1},
		{"tf tanpa kunci", "true_false", samples["true_false"].content, `{}`, "", 1},
		{"isian tanpa accepted", "short_answer", samples["short_answer"].content, `{"accepted":[]}`, "", 1},
		{"rubrik tidak sama bobot", "essay", samples["essay"].content, samples["essay"].key, "", 10},
		{"kunci pernyataan kurang", "true_false_group", samples["true_false_group"].content, `{"correct":{"s1":true}}`, "", 1},
		{"pasangan dipakai ulang", "matching", samples["matching"].content, `{"pairs":{"l1":"r1","l2":"r1","l3":"r2"}}`, "", 1},
		{"urutan konten sudah benar", "ordering", `{"prompt":"p","items":[{"id":"i1","text":"a"},{"id":"i2","text":"b"}]}`, `{"order":["i1","i2"]}`, "", 1},
		{"urutan kunci tidak lengkap", "ordering", samples["ordering"].content, `{"order":["i1","i2"]}`, "", 1},
		{"kategori tidak dikenal", "categorize", samples["categorize"].content, `{"placement":{"i1":"c9","i2":"c2","i3":"c1","i4":"c2"}}`, "", 1},
		{"numeric tanpa nilai", "numeric", samples["numeric"].content, `{"tolerance":1}`, "", 1},
		{"tipe toleransi salah", "numeric", samples["numeric"].content, `{"value":1,"tolerance_type":"relatif"}`, "", 1},
		{"rumpang tidak ada di template", "fill_blank", `{"prompt":"p","template":"{{b1}}","blanks":[{"id":"b1","kind":"text"},{"id":"b2","kind":"text"}]}`, `{"blanks":{"b1":{"accepted":["a"]},"b2":{"accepted":["b"]}}}`, "", 1},
		{"kunci select bukan opsi", "fill_blank", samples["fill_blank"].content, `{"blanks":{"b1":{"accepted":["SELECT"]},"b2":{"correct":"o9"}}}`, "", 1},
		{"bentuk JSON salah", "matching", `{"prompt":"p","left":"bukan array"}`, `{}`, "", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var scoring json.RawMessage
			if tc.scoring != "" {
				scoring = json.RawMessage(tc.scoring)
			}
			err := g(t, tc.code).ValidateQuestion(json.RawMessage(tc.content), json.RawMessage(tc.key), scoring, tc.points)
			var ve *Error
			require.True(t, errors.As(err, &ve), "harus error validasi, didapat %v", err)
		})
	}
}

func TestGrade(t *testing.T) {
	partial := `{"mode":"partial"}`
	penalty := `{"mode":"all_or_nothing","wrong_penalty":0.25}`
	cases := []struct {
		name, code, scoring, answer string
		ratio                       float64
		review, manual              bool
	}{
		{"pg benar", "single_choice", "", `{"selected":"o2"}`, 1, false, false},
		{"pg salah", "single_choice", "", `{"selected":"o1"}`, 0, false, false},
		{"pg salah + penalti", "single_choice", penalty, `{"selected":"o1"}`, -0.25, false, false},
		{"pg kosong + penalti tetap 0", "single_choice", penalty, ``, 0, false, false},
		{"pgk tepat", "multiple_choice", "", `{"selected":["o3","o1"]}`, 1, false, false},
		{"pgk kurang (aon)", "multiple_choice", "", `{"selected":["o1"]}`, 0, false, false},
		{"pgk parsial 1 dari 2", "multiple_choice", partial, `{"selected":["o1"]}`, 0.5, false, false},
		{"pgk parsial benar-salah", "multiple_choice", partial, `{"selected":["o1","o2"]}`, 0, false, false},
		{"tf benar", "true_false", "", `{"value":true}`, 1, false, false},
		{"tf salah", "true_false", "", `{"value":false}`, 0, false, false},
		{"isian cocok (huruf kecil)", "short_answer", "", `{"text":"  https "}`, 1, false, false},
		{"isian tidak cocok → review", "short_answer", "", `{"text":"htps"}`, 0, true, false},
		{"isian kosong", "short_answer", "", `{"text":""}`, 0, false, false},
		{"uraian manual", "essay", "", `{"html":"<p>jawaban</p>"}`, 0, false, true},
		{"uraian kosong", "essay", "", ``, 0, false, false},
		{"tfg semua benar", "true_false_group", "", `{"values":{"s1":true,"s2":false,"s3":false}}`, 1, false, false},
		{"tfg parsial 2/3", "true_false_group", partial, `{"values":{"s1":true,"s2":false}}`, 2.0 / 3, false, false},
		{"jodoh parsial 2/3", "matching", partial, `{"pairs":{"l1":"r3","l2":"r2","l3":"r4"}}`, 2.0 / 3, false, false},
		{"jodoh aon salah satu", "matching", "", `{"pairs":{"l1":"r3","l2":"r2","l3":"r4"}}`, 0, false, false},
		{"urut tepat", "ordering", "", `{"order":["i1","i2","i3","i4"]}`, 1, false, false},
		{"urut parsial", "ordering", partial, `{"order":["i1","i3","i2","i4"]}`, 0, false, false},
		{"urut parsial 2/3", "ordering", partial, `{"order":["i3","i4","i1","i2"]}`, 2.0 / 3, false, false},
		{"kelompok parsial", "categorize", partial, `{"placement":{"i1":"c1","i2":"c2"}}`, 0.5, false, false},
		{"angka tepat", "numeric", "", `{"text":"154"}`, 1, false, false},
		{"angka koma", "numeric", "", `{"text":"154,0"}`, 1, false, false},
		{"angka salah", "numeric", "", `{"text":"150"}`, 0, false, false},
		{"angka tidak terbaca", "numeric", "", `{"text":"seratus"}`, 0, false, false},
		{"rumpang benar", "fill_blank", "", `{"blanks":{"b1":"select","b2":"o1"}}`, 1, false, false},
		{"rumpang teks lain → review", "fill_blank", partial, `{"blanks":{"b1":"pilih","b2":"o1"}}`, 0.5, true, false},
		{"rumpang select salah", "fill_blank", partial, `{"blanks":{"b1":"SELECT","b2":"o2"}}`, 0.5, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := grade(t, tc.code, tc.scoring, tc.answer)
			assert.InDelta(t, tc.ratio, res.Ratio, 1e-9)
			assert.Equal(t, tc.review, res.NeedsReview, "needs review")
			assert.Equal(t, tc.manual, res.Manual, "manual")
		})
	}
}

func TestEmptyAnswerAlwaysZero(t *testing.T) {
	for code := range samples {
		res := grade(t, code, "", "null")
		assert.Zero(t, res.Ratio, code)
		assert.False(t, res.NeedsReview, code)
	}
}

func TestValidateAnswer(t *testing.T) {
	cases := []struct {
		code, answer string
		ok           bool
	}{
		{"single_choice", `{"selected":"o2"}`, true},
		{"single_choice", `{"selected":"o9"}`, false},
		{"multiple_choice", `{"selected":["o1","o1"]}`, false},
		{"multiple_choice", `{"selected":["o1","o2","o3"]}`, false}, // melebihi max_select
		{"true_false", `{"value":"ya"}`, false},
		{"short_answer", `{"text":"` + strings.Repeat("a", 51) + `"}`, false},
		{"true_false_group", `{"values":{"s9":true}}`, false},
		{"matching", `{"pairs":{"l1":"r1","l2":"r1"}}`, false},
		{"ordering", `{"order":["i1","i2","i3"]}`, false},
		{"ordering", `{"order":["i4","i3","i2","i1"]}`, true},
		{"categorize", `{"placement":{"i1":"c9"}}`, false},
		{"numeric", `{"text":"12,5"}`, true},
		{"fill_blank", `{"blanks":{"b2":"o9"}}`, false},
		{"fill_blank", `{"blanks":{"b1":"select"}}`, true},
		{"essay", `null`, true},
	}
	for _, tc := range cases {
		err := g(t, tc.code).ValidateAnswer(json.RawMessage(samples[tc.code].content), json.RawMessage(tc.answer))
		if tc.ok {
			assert.NoError(t, err, "%s %s", tc.code, tc.answer)
		} else {
			assert.Error(t, err, "%s %s", tc.code, tc.answer)
		}
	}
}

func TestPrepareForStudent_DeterministicAndFixed(t *testing.T) {
	s := samples["single_choice"]
	gr := g(t, "single_choice")
	a, err := gr.PrepareForStudent(json.RawMessage(s.content), 42)
	require.NoError(t, err)
	b, err := gr.PrepareForStudent(json.RawMessage(s.content), 42)
	require.NoError(t, err)
	assert.JSONEq(t, string(a), string(b), "seed sama → urutan sama")

	var out struct {
		Options []Element `json:"options"`
	}
	require.NoError(t, json.Unmarshal(a, &out))
	assert.Equal(t, "o4", out.Options[3].ID, "opsi fixed tetap di posisinya")

	// Seed berbeda menghasilkan urutan berbeda pada setidaknya satu seed.
	different := false
	for seed := int32(1); seed < 20; seed++ {
		c, _ := gr.PrepareForStudent(json.RawMessage(s.content), seed)
		if string(c) != string(a) {
			different = true
			break
		}
	}
	assert.True(t, different)

	// Tidak ada kunci yang bocor ke tampilan siswa.
	for code, smp := range samples {
		out, err := g(t, code).PrepareForStudent(json.RawMessage(smp.content), 7)
		require.NoError(t, err)
		for _, secret := range []string{"correct", "accepted", "rubric", "model_answer", "placement", `"pairs"`, `"order"`} {
			assert.NotContains(t, string(out), secret, "%s membocorkan %s", code, secret)
		}
	}
}

func TestShuffleOptionsFlag(t *testing.T) {
	gr := g(t, "single_choice")
	off := `{"prompt":"p","options":[{"id":"o1","text":"a"},{"id":"o2","text":"b"},{"id":"o3","text":"c"},{"id":"o4","text":"d"}],"shuffle_options":false}`
	for seed := int32(1); seed < 10; seed++ {
		out, err := gr.PrepareForStudent(json.RawMessage(off), seed)
		require.NoError(t, err)
		var c struct{ Options []Element }
		require.NoError(t, json.Unmarshal(out, &c))
		assert.Equal(t, "o1", c.Options[0].ID, "shuffle_options=false tidak diacak")
	}
	// Tanpa flag: diacak (bawaan aktif, dikendalikan jadwal).
	absent := strings.Replace(off, `,"shuffle_options":false`, "", 1)
	changed := false
	for seed := int32(1); seed < 20 && !changed; seed++ {
		out, _ := gr.PrepareForStudent(json.RawMessage(absent), seed)
		var c struct{ Options []Element }
		_ = json.Unmarshal(out, &c)
		changed = c.Options[0].ID != "o1"
	}
	assert.True(t, changed)
}

func TestParseNumber(t *testing.T) {
	cases := map[string]float64{"154": 154, "3,14": 3.14, "3.14": 3.14, "1.234": 1234, "1.234.567": 1234567, "1.234,5": 1234.5, "-2,5": -2.5, " 7 ": 7}
	for in, want := range cases {
		got, ok := ParseNumber(in)
		assert.True(t, ok, in)
		assert.InDelta(t, want, got, 1e-9, in)
	}
	_, ok := ParseNumber("abc")
	assert.False(t, ok)
}

func TestMatchNormalization(t *testing.T) {
	yes, no := true, false
	m := Match{IgnoreDiacritics: &yes}
	assert.True(t, m.matches("  Ébène   noir ", []string{"ebene noir"}))
	strict := Match{CaseSensitive: &yes, CollapseSpaces: &no}
	assert.False(t, strict.matches("https", []string{"HTTPS"}))
}

func TestCheckLimits(t *testing.T) {
	assert.NoError(t, CheckLimits(json.RawMessage(`{"a":[1,{"b":"[[[["}]}`), 1024, 3))
	deep := strings.Repeat("[", 30) + strings.Repeat("]", 30)
	assert.Error(t, CheckLimits(json.RawMessage(deep), 1024, 20))
	assert.Error(t, CheckLimits(json.RawMessage(`"`+strings.Repeat("x", 2000)+`"`), 1024, 20))
}

func TestPresentForAttempt(t *testing.T) {
	sc := json.RawMessage(`{"prompt":"<p>Pilih</p>","options":[{"id":"a","text":"A"},{"id":"b","text":"B"},{"id":"c","text":"C"},{"id":"d","text":"D"},{"id":"e","text":"E"}]}`)
	key := json.RawMessage(`{"correct":"a"}`)
	ids := func(raw json.RawMessage, field string) string {
		var obj map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &obj))
		var items []map[string]any
		require.NoError(t, json.Unmarshal(obj[field], &items))
		out := ""
		for _, o := range items {
			out += o["id"].(string)
		}
		return out
	}
	// Jadwal mematikan pengacakan opsi → urutan tetap untuk semua seed.
	for seed := int32(1); seed < 20; seed++ {
		out, err := Present("single_choice", sc, key, seed, false)
		require.NoError(t, err)
		assert.Equal(t, "abcde", ids(out, "options"))
		assert.NotContains(t, string(out), "correct")
	}
	// Diacak dan deterministik untuk seed yang sama.
	shuffled := false
	for seed := int32(1); seed < 20; seed++ {
		a, _ := Present("single_choice", sc, key, seed, true)
		b, _ := Present("single_choice", sc, key, seed, true)
		assert.Equal(t, ids(a, "options"), ids(b, "options"))
		shuffled = shuffled || ids(a, "options") != "abcde"
	}
	assert.True(t, shuffled)

	// ordering: tidak pernah tampil sesuai kunci.
	oc := json.RawMessage(`{"prompt":"<p>Urutkan</p>","items":[{"id":"b","text":"B"},{"id":"a","text":"A"}]}`)
	ok := json.RawMessage(`{"order":["a","b"]}`)
	for seed := int32(0); seed < 50; seed++ {
		out, err := Present("ordering", oc, ok, seed, true)
		require.NoError(t, err)
		assert.Equal(t, "ba", ids(out, "items"), "seed %d", seed)
	}
}
