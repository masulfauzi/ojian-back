package grader

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"unicode/utf8"
)

// fillBlank: melengkapi rumpang {{id}} di template. Rumpang "text" diketik (hibrida: tidak cocok →
// NeedsReview), rumpang "select" dipilih dari opsi (dropdown atau seret kata).
type fillBlank struct{}

func (fillBlank) Type() string { return "fill_blank" }

var placeholderPattern = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

type blank struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	UI        string    `json:"ui,omitempty"`
	MaxLength int       `json:"max_length,omitempty"`
	Options   []Element `json:"options,omitempty"`
}

type fillContent struct {
	Prompt   string  `json:"prompt"`
	Template string  `json:"template"`
	Blanks   []blank `json:"blanks"`
}

type blankKey struct {
	Accepted []string `json:"accepted,omitempty"`
	Match    Match    `json:"match"`
	Correct  string   `json:"correct,omitempty"`
}

type fillKey struct {
	Blanks map[string]blankKey `json:"blanks"`
}

func (fillBlank) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c fillContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	if len(c.Blanks) < 1 || len(c.Blanks) > 20 {
		return errorf("content.blanks", "jumlah rumpang harus 1 sampai 20")
	}
	inTemplate := map[string]int{}
	for _, m := range placeholderPattern.FindAllStringSubmatch(c.Template, -1) {
		inTemplate[m[1]]++
	}
	byID := map[string]blank{}
	for i, b := range c.Blanks {
		f := fmt.Sprintf("content.blanks[%d]", i)
		if err := checkID(f+".id", b.ID); err != nil {
			return err
		}
		if _, dup := byID[b.ID]; dup {
			return errorf(f+".id", "ID %q dipakai lebih dari sekali", b.ID)
		}
		if inTemplate[b.ID] != 1 {
			return errorf("content.template", "rumpang {{%s}} harus muncul tepat sekali", b.ID)
		}
		switch b.Kind {
		case "text":
		case "select":
			if b.UI != "" && b.UI != "dropdown" && b.UI != "drag" {
				return errorf(f+".ui", "harus dropdown atau drag")
			}
			if _, err := checkElements(f+".options", b.Options, 2, 10); err != nil {
				return err
			}
		default:
			return errorf(f+".kind", "harus text atau select")
		}
		byID[b.ID] = b
	}
	if len(inTemplate) != len(byID) {
		return errorf("content.template", "setiap rumpang di template harus didefinisikan di blanks")
	}

	var k fillKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if len(k.Blanks) != len(byID) {
		return errorf("answer_key.blanks", "harus berisi kunci untuk setiap rumpang")
	}
	for id, bk := range k.Blanks {
		b, ok := byID[id]
		if !ok {
			return errorf("answer_key.blanks", "rumpang %q tidak ada di konten", id)
		}
		f := "answer_key.blanks." + id
		if b.Kind == "text" {
			if err := checkAccepted(f+".accepted", bk.Accepted); err != nil {
				return err
			}
		} else if !hasElement(b.Options, bk.Correct) {
			return errorf(f+".correct", "harus ID salah satu opsi rumpang")
		}
	}
	_, err := parseScoring(scoring, true, false)
	return err
}

// PrepareForStudent mengacak opsi setiap rumpang pilihan.
func (fillBlank) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		if !shuffleEnabled(obj) {
			return
		}
		blanks, _ := obj["blanks"].([]any)
		for _, b := range blanks {
			if m, ok := b.(map[string]any); ok {
				shuffleField(m, "options", rng)
			}
		}
	})
}

type fillAnswer struct {
	Blanks map[string]string `json:"blanks"`
}

func (fillBlank) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c fillContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a fillAnswer
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	byID := map[string]blank{}
	for _, b := range c.Blanks {
		byID[b.ID] = b
	}
	for id, v := range a.Blanks {
		b, ok := byID[id]
		if !ok {
			return errorf("answer.blanks", "rumpang %q tidak dikenal", id)
		}
		if b.Kind == "select" && v != "" && !hasElement(b.Options, v) {
			return errorf("answer.blanks."+id, "opsi tidak dikenal")
		}
		max := b.MaxLength
		if max == 0 {
			max = defaultMaxLen
		}
		if b.Kind == "text" && utf8.RuneCountInString(v) > max {
			return errorf("answer.blanks."+id, "maksimal %d karakter", max)
		}
	}
	return nil
}

func (fillBlank) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, false)
	if err != nil {
		return GradeResult{}, err
	}
	var k fillKey
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a fillAnswer
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	per := map[string]bool{}
	right, review := 0, false
	for id, bk := range k.Blanks {
		got := a.Blanks[id]
		if len(bk.Accepted) > 0 { // rumpang teks
			per[id] = bk.Match.normalize(got) != "" && bk.Match.matches(got, bk.Accepted)
			if !per[id] && bk.Match.normalize(got) != "" {
				review = true // ejaan alternatif mungkin benar; periksa guru
			}
		} else {
			per[id] = got != "" && got == bk.Correct
		}
		if per[id] {
			right++
		}
	}
	res := mapResult(len(a.Blanks) == 0, right, len(k.Blanks), s, per)
	res.NeedsReview = review
	return res, nil
}
