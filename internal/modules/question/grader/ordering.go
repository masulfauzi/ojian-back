package grader

import (
	"encoding/json"
	"math/rand"
)

// ordering: mengurutkan item. Urutan benar hanya ada di kunci; konten tidak boleh tersimpan urut.
type ordering struct{}

func (ordering) Type() string { return "ordering" }

type orderingContent struct {
	Prompt string    `json:"prompt"`
	Items  []Element `json:"items"`
}

type order struct {
	Order []string `json:"order"`
}

func (ordering) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c orderingContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	ids, err := checkElements("content.items", c.Items, 2, 20)
	if err != nil {
		return err
	}
	var k order
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if err := isPermutation("answer_key.order", k.Order, ids); err != nil {
		return err
	}
	same := true
	for i, it := range c.Items {
		if k.Order[i] != it.ID {
			same = false
			break
		}
	}
	if same {
		return errorf("content.items", "item tidak boleh disimpan dalam urutan yang benar")
	}
	_, err = parseScoring(scoring, true, false)
	return err
}

func isPermutation(field string, got []string, ids map[string]bool) error {
	if len(got) != len(ids) {
		return errorf(field, "harus memuat semua item tepat satu kali")
	}
	seen := map[string]bool{}
	for _, id := range got {
		if !ids[id] || seen[id] {
			return errorf(field, "harus memuat semua item tepat satu kali")
		}
		seen[id] = true
	}
	return nil
}

func (ordering) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		shuffleField(obj, "items", rng)
	})
}

func (ordering) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c orderingContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a order
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, it := range c.Items {
		ids[it.ID] = true
	}
	return isPermutation("answer.order", a.Order, ids)
}

// Grade: all_or_nothing = urutan identik; partial = pasangan bersebelahan yang benar / (n − 1).
func (ordering) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, false)
	if err != nil {
		return GradeResult{}, err
	}
	var k, a order
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	n := len(k.Order)
	if len(a.Order) == 0 || n < 2 {
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}, nil
	}
	pos := map[string]int{}
	for i, id := range k.Order {
		pos[id] = i
	}
	pairs := 0
	for i := 0; i+1 < len(a.Order); i++ {
		p, ok1 := pos[a.Order[i]]
		q, ok2 := pos[a.Order[i+1]]
		if ok1 && ok2 && q == p+1 {
			pairs++
		}
	}
	d := detail(map[string]any{"correct_pairs": pairs, "total_pairs": n - 1})
	switch {
	case pairs == n-1:
		return GradeResult{Ratio: 1, Detail: d}, nil
	case s.Mode == ModePartial:
		return GradeResult{Ratio: float64(pairs) / float64(n-1), Detail: d}, nil
	default:
		return GradeResult{Ratio: 0, Detail: d}, nil
	}
}
