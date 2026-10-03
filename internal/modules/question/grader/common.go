package grader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	maxIDLength   = 50
	maxShortText  = 1000
	defaultMaxLen = 255
)

// Element adalah opsi/pernyataan/item yang punya ID stabil.
type Element struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Fixed bool   `json:"fixed,omitempty"`
}

// CheckLimits menolak JSON yang terlalu besar atau terlalu dalam (masukan berbahaya).
func CheckLimits(raw json.RawMessage, maxBytes, maxDepth int) error {
	if len(raw) > maxBytes {
		return fmt.Errorf("ukuran JSON melebihi %d KB", maxBytes/1024)
	}
	depth, max := 0, 0
	inString, escaped := false, false
	for _, c := range raw {
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case inString:
		case c == '{' || c == '[':
			depth++
			if depth > max {
				max = depth
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	if max > maxDepth {
		return fmt.Errorf("struktur JSON terlalu dalam (maks %d tingkat)", maxDepth)
	}
	return nil
}

// decode membaca JSON ke struct; kesalahan bentuk menjadi Error pada field tertentu.
func decode(raw json.RawMessage, field string, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errorf(field, "wajib diisi")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return errorf(field, "format tidak sesuai jenis soal")
	}
	return nil
}

// isEmpty bernilai true untuk jawaban yang belum diisi (null atau kosong).
func isEmpty(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

func requirePrompt(prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return errorf("content.prompt", "wajib diisi")
	}
	return nil
}

// checkElements memastikan jumlah elemen dalam batas dan ID unik serta tidak kosong. Mengembalikan
// himpunan ID.
func checkElements(field string, elems []Element, min, max int) (map[string]bool, error) {
	if len(elems) < min || len(elems) > max {
		return nil, errorf(field, "jumlah harus %d sampai %d", min, max)
	}
	ids := make(map[string]bool, len(elems))
	for i, e := range elems {
		f := fmt.Sprintf("%s[%d]", field, i)
		if err := checkID(f+".id", e.ID); err != nil {
			return nil, err
		}
		if ids[e.ID] {
			return nil, errorf(f+".id", "ID %q dipakai lebih dari sekali", e.ID)
		}
		ids[e.ID] = true
	}
	return ids, nil
}

func checkID(field, id string) error {
	if strings.TrimSpace(id) == "" || len(id) > maxIDLength {
		return errorf(field, "wajib diisi (maks %d karakter)", maxIDLength)
	}
	return nil
}

// parseScoring membaca konfigurasi penilaian dan memeriksa mode serta penalti yang didukung jenis soal.
func parseScoring(raw json.RawMessage, partialAllowed, penaltyAllowed bool) (Scoring, error) {
	s := Scoring{Mode: ModeAllOrNothing}
	if !isEmpty(raw) {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, errorf("scoring", "format tidak valid")
		}
	}
	switch s.Mode {
	case "", ModeAllOrNothing:
		s.Mode = ModeAllOrNothing
	case ModePartial:
		if !partialAllowed {
			return s, errorf("scoring.mode", "jenis soal ini tidak mendukung skor parsial")
		}
	default:
		return s, errorf("scoring.mode", "harus all_or_nothing atau partial")
	}
	if s.WrongPenalty != 0 {
		if !penaltyAllowed {
			return s, errorf("scoring.wrong_penalty", "jenis soal ini tidak mendukung penalti")
		}
		if s.WrongPenalty < 0 || s.WrongPenalty > 1 {
			return s, errorf("scoring.wrong_penalty", "harus 0 sampai 1")
		}
	}
	return s, nil
}

// detail membuat JSON rincian penilaian.
func detail(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// ---- pengacakan deterministik ----

// shuffleField mengacak array content[key] dengan seed; elemen bertanda "fixed": true tetap di
// posisinya. Field lain pada content (termasuk yang tidak dikenal grader) dipertahankan.
func shuffleField(obj map[string]any, key string, rng *rand.Rand) {
	arr, ok := obj[key].([]any)
	if !ok || len(arr) < 2 {
		return
	}
	var movable []int
	for i, el := range arr {
		if m, ok := el.(map[string]any); ok && m["fixed"] == true {
			continue
		}
		movable = append(movable, i)
	}
	values := make([]any, len(movable))
	for i, idx := range movable {
		values[i] = arr[idx]
	}
	rng.Shuffle(len(values), func(i, j int) { values[i], values[j] = values[j], values[i] })
	for i, idx := range movable {
		arr[idx] = values[i]
	}
}

// prepare membaca content sebagai map generik, menjalankan fn (pengacakan), lalu menyusun ulang.
func prepare(content json.RawMessage, seed int32, fn func(obj map[string]any, rng *rand.Rand)) (json.RawMessage, error) {
	var obj map[string]any
	if err := json.Unmarshal(content, &obj); err != nil {
		return nil, errorf("content", "format tidak valid")
	}
	fn(obj, rand.New(rand.NewSource(int64(seed))))
	return Marshal(obj)
}

// Marshal menyusun JSON tanpa meng-escape <, >, & (konten soal berisi HTML).
func Marshal(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func boolField(obj map[string]any, key string) bool {
	v, _ := obj[key].(bool)
	return v
}

// shuffleEnabled: opsi diacak kecuali content.shuffle_options bernilai false. Modul ujian mengisi
// false bila jadwal mematikan pengacakan opsi, sehingga aturan efektifnya
// "jadwal.shuffle_options AND content.shuffle_options != false".
func shuffleEnabled(obj map[string]any) bool {
	v, ok := obj["shuffle_options"].(bool)
	return !ok || v
}

// ---- pencocokan teks (isian) ----

// Match adalah aturan normalisasi pencocokan isian. Nilai kosong memakai default: tidak peka
// huruf besar/kecil, trim, dan rapatkan spasi. Regex sengaja tidak didukung (risiko ReDoS).
type Match struct {
	CaseSensitive    *bool `json:"case_sensitive,omitempty"`
	Trim             *bool `json:"trim,omitempty"`
	CollapseSpaces   *bool `json:"collapse_spaces,omitempty"`
	IgnoreDiacritics *bool `json:"ignore_diacritics,omitempty"`
}

func flag(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func (m Match) normalize(s string) string {
	if flag(m.Trim, true) {
		s = strings.TrimSpace(s)
	}
	if flag(m.CollapseSpaces, true) {
		s = strings.Join(strings.Fields(s), " ")
	}
	if !flag(m.CaseSensitive, false) {
		s = strings.ToLower(s)
	}
	if flag(m.IgnoreDiacritics, false) {
		t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
		if out, _, err := transform.String(t, s); err == nil {
			s = out
		}
	}
	return s
}

// matches memeriksa apakah jawaban cocok dengan salah satu jawaban yang diterima.
func (m Match) matches(answer string, accepted []string) bool {
	a := m.normalize(answer)
	for _, acc := range accepted {
		if a == m.normalize(acc) {
			return true
		}
	}
	return false
}

func checkAccepted(field string, accepted []string) error {
	if len(accepted) == 0 {
		return errorf(field, "minimal satu jawaban yang diterima")
	}
	for i, a := range accepted {
		if strings.TrimSpace(a) == "" || len(a) > maxShortText {
			return errorf(fmt.Sprintf("%s[%d]", field, i), "wajib diisi (maks %d karakter)", maxShortText)
		}
	}
	return nil
}
