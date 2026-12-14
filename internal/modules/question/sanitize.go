package question

import (
	"encoding/json"
	"html"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/microcosm-cc/bluemonday"

	"github.com/masulfauzi/ojian-back/internal/modules/question/grader"
)

// htmlPolicy: HTML dari editor (TipTap) — tag umum konten, kelas KaTeX, dan referensi media
// lewat data-media-id. Skrip, event handler, dan URL berbahaya dibuang.
var htmlPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Globally()
	p.AllowAttrs("data-latex", "data-type").Globally()
	p.AllowElements("audio", "video", "source")
	p.AllowAttrs("controls").OnElements("audio", "video")
	p.AllowAttrs("data-media-id").OnElements("img", "audio", "video", "source", "a", "span")
	return p
}()

var textPolicy = bluemonday.StrictPolicy()

// htmlKeys adalah field di content yang berisi HTML dan harus disanitasi. Field lain (ID, kunci
// isian) tidak diubah agar pencocokan jawaban tidak terpengaruh.
var htmlKeys = map[string]bool{
	"prompt": true, "text": true, "template": true, "label": true, "placeholder": true, "unit_label": true,
}

// SanitizeHTML membersihkan satu potong HTML.
func SanitizeHTML(s string) string { return htmlPolicy.Sanitize(s) }

// sanitizeContent membersihkan field HTML di content (termasuk semua nilai di dalam "labels").
func sanitizeContent(raw json.RawMessage) (json.RawMessage, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return grader.Marshal(walkSanitize(v, "", false))
}

func walkSanitize(v any, key string, underLabels bool) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			x[k] = walkSanitize(val, k, underLabels || k == "labels")
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = walkSanitize(val, key, underLabels)
		}
		return x
	case string:
		if htmlKeys[key] || underLabels {
			return SanitizeHTML(x)
		}
		return x
	default:
		return v
	}
}

// sanitizeKey membersihkan answer_key.model_answer (uraian); field kunci lain tidak diubah.
func sanitizeKey(raw json.RawMessage) (json.RawMessage, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if s, ok := m["model_answer"].(string); ok {
		m["model_answer"] = SanitizeHTML(s)
	}
	return grader.Marshal(m)
}

// plainText menyusun teks polos dari field HTML di content untuk kolom search_text.
func plainText(raw json.RawMessage, max int) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	var parts []string
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys) // urutan stabil; prompt didahulukan di bawah
			if p, ok := x["prompt"].(string); ok {
				parts = append(parts, toText(p))
			}
			for _, k := range keys {
				if k != "prompt" {
					walk(x[k], k)
				}
			}
		case []any:
			for _, val := range x {
				walk(val, key)
			}
		case string:
			if htmlKeys[key] {
				parts = append(parts, toText(x))
			}
		}
	}
	walk(v, "")
	s := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	if len([]rune(s)) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

func toText(s string) string {
	return html.UnescapeString(textPolicy.Sanitize(s))
}

var dataMediaPattern = regexp.MustCompile(`data-media-id="([0-9a-fA-F-]{36})"`)

// mediaIDs mengumpulkan ID media yang direferensikan: nilai "media_id" di JSON dan atribut
// data-media-id di HTML (content, answer_key, explanation).
func mediaIDs(explanation string, docs ...json.RawMessage) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	add := func(s string) {
		if id, err := uuid.Parse(s); err == nil {
			seen[id] = true
		}
	}
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				walk(val, k)
			}
		case []any:
			for _, val := range x {
				walk(val, key)
			}
		case string:
			if key == "media_id" {
				add(x)
			}
			for _, m := range dataMediaPattern.FindAllStringSubmatch(x, -1) {
				add(m[1])
			}
		}
	}
	for _, d := range docs {
		var v any
		if json.Unmarshal(d, &v) == nil {
			walk(v, "")
		}
	}
	for _, m := range dataMediaPattern.FindAllStringSubmatch(explanation, -1) {
		add(m[1])
	}
	out := make([]uuid.UUID, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}
