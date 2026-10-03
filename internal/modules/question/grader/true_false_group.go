package grader

import (
	"encoding/json"
	"math/rand"
)

// trueFalseGroup: benar/salah majemuk (tabel pernyataan). Mendukung skor parsial.
type trueFalseGroup struct{}

func (trueFalseGroup) Type() string { return "true_false_group" }

type tfgContent struct {
	Prompt            string    `json:"prompt"`
	Statements        []Element `json:"statements"`
	ShuffleStatements bool      `json:"shuffle_statements"`
}

type tfgKey struct {
	Correct map[string]bool `json:"correct"`
}

func (trueFalseGroup) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c tfgContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	ids, err := checkElements("content.statements", c.Statements, 1, 20)
	if err != nil {
		return err
	}
	var k tfgKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if err := sameKeys("answer_key.correct", ids, k.Correct); err != nil {
		return err
	}
	_, err = parseScoring(scoring, true, false)
	return err
}

func (trueFalseGroup) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		if boolField(obj, "shuffle_statements") {
			shuffleField(obj, "statements", rng)
		}
	})
}

func (trueFalseGroup) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c tfgContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a struct {
		Values map[string]bool `json:"values"`
	}
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	for id := range a.Values {
		if !hasElement(c.Statements, id) {
			return errorf("answer.values", "pernyataan %q tidak dikenal", id)
		}
	}
	return nil
}

func (trueFalseGroup) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, false)
	if err != nil {
		return GradeResult{}, err
	}
	var k tfgKey
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a struct {
		Values map[string]bool `json:"values"`
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	per := map[string]bool{}
	right := 0
	for id, want := range k.Correct {
		got, ok := a.Values[id]
		per[id] = ok && got == want
		if per[id] {
			right++
		}
	}
	return mapResult(len(a.Values) == 0, right, len(k.Correct), s, per), nil
}

// mapResult menilai jenis berbasis elemen: kosong 0; all_or_nothing 1 bila semua benar;
// partial = benar / total.
func mapResult(empty bool, right, total int, s Scoring, per map[string]bool) GradeResult {
	d := detail(map[string]any{"correct": right, "total": total, "items": per})
	switch {
	case empty || total == 0:
		return GradeResult{Ratio: 0, Detail: d}
	case s.Mode == ModePartial:
		return GradeResult{Ratio: float64(right) / float64(total), Detail: d}
	case right == total:
		return GradeResult{Ratio: 1, Detail: d}
	default:
		return GradeResult{Ratio: 0, Detail: d}
	}
}

// sameKeys memastikan peta kunci mencakup tepat semua ID elemen.
func sameKeys[V any](field string, ids map[string]bool, m map[string]V) error {
	if len(m) != len(ids) {
		return errorf(field, "harus berisi kunci untuk setiap elemen")
	}
	for id := range m {
		if !ids[id] {
			return errorf(field, "ID %q tidak ada di konten", id)
		}
	}
	return nil
}
