package grader

import (
	"encoding/json"
)

// trueFalse: benar/salah (label bisa diganti, mis. Fakta/Opini).
type trueFalse struct{}

func (trueFalse) Type() string { return "true_false" }

type tfContent struct {
	Prompt string `json:"prompt"`
}

func (trueFalse) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c tfContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	var k struct {
		Correct *bool `json:"correct"`
	}
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if k.Correct == nil {
		return errorf("answer_key.correct", "wajib true atau false")
	}
	_, err := parseScoring(scoring, false, true)
	return err
}

// PrepareForStudent: tidak ada yang diacak; konten disalin apa adanya.
func (trueFalse) PrepareForStudent(content json.RawMessage, _ int32) (json.RawMessage, error) {
	var obj map[string]any
	if err := json.Unmarshal(content, &obj); err != nil {
		return nil, errorf("content", "format tidak valid")
	}
	return json.Marshal(obj)
}

func (trueFalse) ValidateAnswer(_, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var a struct {
		Value *bool `json:"value"`
	}
	return decode(answer, "answer", &a)
}

func (trueFalse) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, false, true)
	if err != nil {
		return GradeResult{}, err
	}
	var k struct {
		Correct bool `json:"correct"`
	}
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a struct {
		Value *bool `json:"value"`
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	return choiceResult(a.Value == nil, a.Value != nil && *a.Value == k.Correct, s), nil
}
