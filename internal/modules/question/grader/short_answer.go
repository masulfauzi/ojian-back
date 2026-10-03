package grader

import (
	"encoding/json"
	"unicode/utf8"
)

// shortAnswer: isian singkat (hibrida). Jawaban yang tidak cocok dengan kunci diberi NeedsReview
// agar guru bisa menerima ejaan alternatif.
type shortAnswer struct{}

func (shortAnswer) Type() string { return "short_answer" }

type textContent struct {
	Prompt    string `json:"prompt"`
	MaxLength int    `json:"max_length,omitempty"`
}

type shortKey struct {
	Accepted []string `json:"accepted"`
	Match    Match    `json:"match"`
}

func (shortAnswer) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c textContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	if c.MaxLength < 0 || c.MaxLength > maxShortText {
		return errorf("content.max_length", "harus 1 sampai %d", maxShortText)
	}
	var k shortKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if err := checkAccepted("answer_key.accepted", k.Accepted); err != nil {
		return err
	}
	_, err := parseScoring(scoring, false, false)
	return err
}

func (shortAnswer) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return trueFalse{}.PrepareForStudent(content, seed)
}

func (shortAnswer) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c textContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a struct {
		Text string `json:"text"`
	}
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	max := c.MaxLength
	if max == 0 {
		max = defaultMaxLen
	}
	if utf8.RuneCountInString(a.Text) > max {
		return errorf("answer.text", "maksimal %d karakter", max)
	}
	return nil
}

func (shortAnswer) Grade(in GradeInput) (GradeResult, error) {
	var k shortKey
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	var a struct {
		Text string `json:"text"`
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	switch {
	case k.Match.normalize(a.Text) == "":
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}, nil
	case k.Match.matches(a.Text, k.Accepted):
		return GradeResult{Ratio: 1, Detail: detail(map[string]any{"matched": true})}, nil
	default:
		return GradeResult{Ratio: 0, NeedsReview: true, Detail: detail(map[string]any{"matched": false})}, nil
	}
}
