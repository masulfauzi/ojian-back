package grader

import (
	"encoding/json"
	"math/rand"
)

// matching: menjodohkan kolom kiri ke kolom kanan (kanan boleh berisi pengecoh).
type matching struct{}

func (matching) Type() string { return "matching" }

type matchingContent struct {
	Prompt     string    `json:"prompt"`
	Left       []Element `json:"left"`
	Right      []Element `json:"right"`
	AllowReuse bool      `json:"allow_reuse"`
}

type pairs struct {
	Pairs map[string]string `json:"pairs"`
}

func (matching) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c matchingContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	left, err := checkElements("content.left", c.Left, 1, 20)
	if err != nil {
		return err
	}
	right, err := checkElements("content.right", c.Right, 1, 30)
	if err != nil {
		return err
	}
	for id := range left {
		if right[id] {
			return errorf("content.right", "ID %q dipakai di kolom kiri dan kanan", id)
		}
	}
	if !c.AllowReuse && len(c.Right) < len(c.Left) {
		return errorf("content.right", "jumlah kolom kanan minimal sama dengan kolom kiri bila tidak boleh dipakai ulang")
	}
	var k pairs
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if err := sameKeys("answer_key.pairs", left, k.Pairs); err != nil {
		return err
	}
	if err := checkPairs("answer_key.pairs", k.Pairs, right, c.AllowReuse); err != nil {
		return err
	}
	_, err = parseScoring(scoring, true, false)
	return err
}

func checkPairs(field string, p map[string]string, right map[string]bool, allowReuse bool) error {
	used := map[string]bool{}
	for _, r := range p {
		if !right[r] {
			return errorf(field, "pasangan %q tidak ada di kolom kanan", r)
		}
		if used[r] && !allowReuse {
			return errorf(field, "pasangan %q dipakai lebih dari sekali", r)
		}
		used[r] = true
	}
	return nil
}

func (matching) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		if shuffleEnabled(obj) {
			shuffleField(obj, "right", rng)
		}
	})
}

func (matching) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c matchingContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a pairs
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	right := map[string]bool{}
	for _, r := range c.Right {
		right[r.ID] = true
	}
	for l := range a.Pairs {
		if !hasElement(c.Left, l) {
			return errorf("answer.pairs", "item %q tidak dikenal", l)
		}
	}
	return checkPairs("answer.pairs", a.Pairs, right, c.AllowReuse)
}

func (matching) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, false)
	if err != nil {
		return GradeResult{}, err
	}
	var k, a pairs
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	return gradeMap(k.Pairs, a.Pairs, s), nil
}

// gradeMap menilai peta jawaban (item → nilai) terhadap peta kunci.
func gradeMap(key, answer map[string]string, s Scoring) GradeResult {
	per := map[string]bool{}
	right := 0
	for id, want := range key {
		per[id] = answer[id] == want
		if per[id] {
			right++
		}
	}
	return mapResult(len(answer) == 0, right, len(key), s, per)
}
