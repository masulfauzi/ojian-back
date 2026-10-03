package grader

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
)

// categorize: pengelompokan item ke kategori (banyak item boleh di satu kategori).
type categorize struct{}

func (categorize) Type() string { return "categorize" }

type category struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type categorizeContent struct {
	Prompt     string     `json:"prompt"`
	Categories []category `json:"categories"`
	Items      []Element  `json:"items"`
}

type placement struct {
	Placement map[string]string `json:"placement"`
}

func (c categorizeContent) categoryIDs() (map[string]bool, error) {
	if len(c.Categories) < 2 || len(c.Categories) > 10 {
		return nil, errorf("content.categories", "jumlah harus 2 sampai 10")
	}
	ids := map[string]bool{}
	for i, cat := range c.Categories {
		f := fmt.Sprintf("content.categories[%d]", i)
		if err := checkID(f+".id", cat.ID); err != nil {
			return nil, err
		}
		if ids[cat.ID] {
			return nil, errorf(f+".id", "ID %q dipakai lebih dari sekali", cat.ID)
		}
		if strings.TrimSpace(cat.Label) == "" {
			return nil, errorf(f+".label", "wajib diisi")
		}
		ids[cat.ID] = true
	}
	return ids, nil
}

func (categorize) ValidateQuestion(content, key, scoring json.RawMessage, _ float64) error {
	var c categorizeContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	if err := requirePrompt(c.Prompt); err != nil {
		return err
	}
	cats, err := c.categoryIDs()
	if err != nil {
		return err
	}
	items, err := checkElements("content.items", c.Items, 1, 30)
	if err != nil {
		return err
	}
	var k placement
	if err := decode(key, "answer_key", &k); err != nil {
		return err
	}
	if err := sameKeys("answer_key.placement", items, k.Placement); err != nil {
		return err
	}
	for item, cat := range k.Placement {
		if !cats[cat] {
			return errorf("answer_key.placement", "kategori %q untuk item %q tidak dikenal", cat, item)
		}
	}
	_, err = parseScoring(scoring, true, false)
	return err
}

func (categorize) PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error) {
	return prepare(content, seed, func(obj map[string]any, rng *rand.Rand) {
		if shuffleEnabled(obj) {
			shuffleField(obj, "items", rng)
		}
	})
}

func (categorize) ValidateAnswer(content, answer json.RawMessage) error {
	if isEmpty(answer) {
		return nil
	}
	var c categorizeContent
	if err := decode(content, "content", &c); err != nil {
		return err
	}
	var a placement
	if err := decode(answer, "answer", &a); err != nil {
		return err
	}
	cats := map[string]bool{}
	for _, cat := range c.Categories {
		cats[cat.ID] = true
	}
	for item, cat := range a.Placement {
		if !hasElement(c.Items, item) || !cats[cat] {
			return errorf("answer.placement", "item atau kategori tidak dikenal")
		}
	}
	return nil
}

func (categorize) Grade(in GradeInput) (GradeResult, error) {
	s, err := parseScoring(in.Scoring, true, false)
	if err != nil {
		return GradeResult{}, err
	}
	var k, a placement
	if err := json.Unmarshal(in.Key, &k); err != nil {
		return GradeResult{}, err
	}
	if !isEmpty(in.Answer) {
		if err := json.Unmarshal(in.Answer, &a); err != nil {
			return GradeResult{}, err
		}
	}
	return gradeMap(k.Placement, a.Placement, s), nil
}
