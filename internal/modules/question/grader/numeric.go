package grader

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// numeric: isian angka dengan toleransi. Input mengikuti kebiasaan Indonesia (koma desimal);
// teks asli disimpan dan diparsing saat penilaian.
type numeric struct{}

func (numeric) Type() string { return "numeric" }

const maxNumericText = 50

type numericKey struct {
	Value         *float64 `json:"value"`
	Tolerance     float64  `json:"tolerance"`
	ToleranceType string   `json:"tolerance_type"`
}

func (numeric) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c tfContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	var k numericKey
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if k.Value == nil {
		return errorf("answer_key.value", "wajib diisi")
	}
	if k.Tolerance < 0 {
		return errorf("answer_key.tolerance", "tidak boleh negatif")
	}
	if k.ToleranceType != "" && k.ToleranceType != "absolute" && k.ToleranceType != "percent" {
		return errorf("answer_key.tolerance_type", "harus absolute atau percent")
	}
	_, err := parseScoring(scoring, false, false)
	return err
}

func (numeric) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return trueFalse{}.PrepareForStudent(content, seed)
}

type textAnswer struct {
	Text string `json:"text"`
}

func (numeric) ValidateAnswer(_, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var a textAnswer
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	if len(a.Text) > maxNumericText {
		return errorf("answer.text", "maksimal %d karakter", maxNumericText)
	}
	return nil
}

func (numeric) Grade(in GradeInput) (GradeResult, error) {
	var k numericKey
	if err := json.Unmarshal(in.Key, &k); err != nil || k.Value == nil {
		return GradeResult{}, errorf("answer_key", "kunci tidak valid")
	}
	var a textAnswer
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	if strings.TrimSpace(a.Text) == "" {
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"answered": false})}, nil
	}
	v, ok := ParseNumber(a.Text)
	if !ok {
		return GradeResult{Ratio: 0, Detail: detail(map[string]any{"parsed": false})}, nil
	}
	tol := k.Tolerance
	if k.ToleranceType == "percent" {
		tol = math.Abs(*k.Value) * k.Tolerance / 100
	}
	d := detail(map[string]any{"parsed": true, "value": v})
	if math.Abs(v-*k.Value) <= tol+1e-9 {
		return GradeResult{Ratio: 1, Detail: d}, nil
	}
	return GradeResult{Ratio: 0, Detail: d}, nil
}

var thousandsPattern = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+$`)

// ParseNumber membaca angka format Indonesia: koma sebagai desimal ("3,14"), titik sebagai
// pemisah ribuan bila ada koma ("1.234,5") atau berpola ribuan ("1.234.567"); selain itu titik
// dianggap desimal ("3.14").
func ParseNumber(s string) (float64, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	switch {
	case strings.Contains(s, ","):
		s = strings.ReplaceAll(s, ".", "")
		s = strings.Replace(s, ",", ".", 1)
	case thousandsPattern.MatchString(s):
		s = strings.ReplaceAll(s, ".", "")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}
