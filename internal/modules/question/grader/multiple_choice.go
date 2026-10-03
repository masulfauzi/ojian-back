package grader

import (
	"encoding/json"
	"fmt"
	"math"
)

// multipleChoice: pilihan ganda kompleks (lebih dari satu jawaban benar). Mendukung skor parsial
// dan penalti (mode all_or_nothing).
type multipleChoice struct{}

func (multipleChoice) Type() string { return "multiple_choice" }

type multiKey struct {
	Correct []string `json:"correct"`
}

func (multipleChoice) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c choiceContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	ids, err := checkElements("content.options", c.Options, 2, 10)
	if err != nil {
		return err
	}
	if c.MinSelect < 0 || c.MaxSelect < 0 || (c.MaxSelect > 0 && c.MinSelect > c.MaxSelect) || c.MaxSelect > len(c.Options) {
		return errorf("content.max_select", "min_select dan max_select tidak valid")
	}
	var k multiKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if len(k.Correct) == 0 {
		return errorf("answer_key.correct", "minimal satu jawaban benar")
	}
	seen := map[string]bool{}
	for i, id := range k.Correct {
		if !ids[id] || seen[id] {
			return errorf(fmt.Sprintf("answer_key.correct[%d]", i), "harus ID opsi yang unik")
		}
		seen[id] = true
	}
	if (c.MaxSelect > 0 && len(k.Correct) > c.MaxSelect) || len(k.Correct) < c.MinSelect {
		return errorf("answer_key.correct", "jumlah jawaban benar harus di antara min_select dan max_select")
	}
	_, err = parseScoring(scoring, true, true)
	return err
}

func (multipleChoice) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return singleChoice{}.PrepareForStudent(content, seed)
}

type multiAnswer struct {
	Selected []string `json:"selected"`
}

func (multipleChoice) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c choiceContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a multiAnswer
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range a.Selected {
		if !hasElement(c.Options, id) || seen[id] {
			return errorf("answer.selected", "opsi tidak dikenal atau dipilih dua kali")
		}
		seen[id] = true
	}
	if c.MaxSelect > 0 && len(a.Selected) > c.MaxSelect {
		return errorf("answer.selected", "maksimal %d pilihan", c.MaxSelect)
	}
	return nil
}

func (multipleChoice) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, true)
	if err != nil {
		return GradeResult{}, err
	}
	var k multiKey
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a multiAnswer
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	if len(a.Selected) == 0 {
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}, nil
	}
	correct := map[string]bool{}
	for _, id := range k.Correct {
		correct[id] = true
	}
	right, wrong := 0, 0
	for _, id := range a.Selected {
		if correct[id] {
			right++
		} else {
			wrong++
		}
	}
	d := detail(map[string]any{"correct_selected": right, "wrong_selected": wrong, "total_correct": len(k.Correct)})
	if s.Mode == ModePartial {
		return GradeResult{Ratio: math.Max(0, float64(right-wrong)/float64(len(k.Correct))), Detail: d}, nil
	}
	if right == len(k.Correct) && wrong == 0 {
		return GradeResult{Ratio: 1, Detail: d}, nil
	}
	return GradeResult{Ratio: -s.WrongPenalty, Detail: d}, nil
}
