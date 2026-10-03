package grader

import (
	"encoding/json"
	"math/rand"
)

// singleChoice: pilihan ganda, tepat satu jawaban benar. Mendukung penalti jawaban salah.
type singleChoice struct{}

type choiceContent struct {
	Prompt         string    `json:"prompt"`
	Options        []Element `json:"options"`
	ShuffleOptions bool      `json:"shuffle_options"`
	MinSelect      int       `json:"min_select,omitempty"`
	MaxSelect      int       `json:"max_select,omitempty"`
}

func (singleChoice) Type() string { return "single_choice" }

func (singleChoice) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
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
	var k struct {
		Correct string `json:"correct"`
	}
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if !ids[k.Correct] {
		return errorf("answer_key.correct", "harus ID salah satu opsi")
	}
	_, err = parseScoring(scoring, false, true)
	return err
}

func (singleChoice) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		if boolField(obj, "shuffle_options") {
			shuffleField(obj, "options", rng)
		}
	})
}

type singleAnswer struct {
	Selected string `json:"selected"`
}

func (singleChoice) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c choiceContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a singleAnswer
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	if a.Selected != "" && !hasElement(c.Options, a.Selected) {
		return errorf("answer.selected", "opsi tidak dikenal")
	}
	return nil
}

func (singleChoice) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, false, true)
	if err != nil {
		return GradeResult{}, err
	}
	var k struct {
		Correct string `json:"correct"`
	}
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a singleAnswer
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	return choiceResult(a.Selected == "", a.Selected == k.Correct, s), nil
}

// choiceResult menilai jenis pilihan satu jawaban: kosong 0, benar 1, salah −penalti.
func choiceResult(empty, correct bool, s Scoring) GradeResult {
	switch {
	case empty:
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}
	case correct:
		return GradeResult{Ratio: 1, Detail: detail(map[string]any{"answered": true, "correct": true})}
	default:
		return GradeResult{Ratio: -s.WrongPenalty, Detail: detail(map[string]any{"answered": true, "correct": false})}
	}
}

func hasElement(elems []Element, id string) bool {
	for _, e := range elems {
		if e.ID == id {
			return true
		}
	}
	return false
}
