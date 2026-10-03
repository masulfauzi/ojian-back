package grader

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// essay: uraian, dinilai manual dengan rubrik. Total max_points rubrik harus sama dengan bobot.
type essay struct{}

func (essay) Type() string { return "essay" }

const maxEssayLength = 20000

type rubricItem struct {
	ID        string  `json:"id"`
	Criterion string  `json:"criterion"`
	MaxPoints float64 `json:"max_points"`
}

type essayKey struct {
	ModelAnswer string       `json:"model_answer"`
	Rubric      []rubricItem `json:"rubric"`
	Keywords    []string     `json:"keywords"`
}

func (essay) ValidateQuestion(content, key, scoring json.RawMessage, points float64) error {
	var c textContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	if c.MaxLength < 0 || c.MaxLength > maxEssayLength {
		return errorf("content.max_length", "harus 1 sampai %d", maxEssayLength)
	}
	var k essayKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if len(k.Rubric) == 0 || len(k.Rubric) > 10 {
		return errorf("answer_key.rubric", "jumlah kriteria harus 1 sampai 10")
	}
	seen := map[string]bool{}
	total := 0.0
	for i, r := range k.Rubric {
		f := fmt.Sprintf("answer_key.rubric[%d]", i)
		if err := checkID(f+".id", r.ID); err != nil {
			return err
		}
		if seen[r.ID] {
			return errorf(f+".id", "ID %q dipakai lebih dari sekali", r.ID)
		}
		seen[r.ID] = true
		if strings.TrimSpace(r.Criterion) == "" {
			return errorf(f+".criterion", "wajib diisi")
		}
		if r.MaxPoints <= 0 {
			return errorf(f+".max_points", "harus lebih dari 0")
		}
		total += r.MaxPoints
	}
	if math.Abs(total-points) > 0.001 {
		return errorf("answer_key.rubric", "total max_points (%g) harus sama dengan bobot soal (%g)", total, points)
	}
	_, err := parseScoring(scoring, false, false)
	return err
}

func (essay) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return trueFalse{}.PrepareForStudent(content, seed)
}

func (essay) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c textContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a struct {
		HTML string `json:"html"`
	}
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	max := c.MaxLength
	if max == 0 {
		max = maxEssayLength
	}
	if utf8.RuneCountInString(a.HTML) > max*2 { // HTML memuat tag; batas longgar dua kali teks
		return errorf("answer.html", "jawaban terlalu panjang")
	}
	return nil
}

// Grade: uraian dinilai guru. Jawaban kosong langsung 0 tanpa perlu dinilai.
func (essay) Grade(in GradeInput) (GradeResult, error) {
	if isEmpty(in.Answer) {
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}, nil
	}
	return GradeResult{Manual: true}, nil
}
