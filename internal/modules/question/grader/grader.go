// Package grader berisi aturan per jenis soal: validasi soal saat disimpan, penyajian ke siswa
// (diacak, tanpa kunci), validasi jawaban, dan penilaian otomatis. Satu Grader per jenis soal,
// didaftarkan ke registry berdasarkan type_code.
package grader

import (
	"encoding/json"
	"fmt"
	"sort"
)

const (
	ModeAllOrNothing = "all_or_nothing"
	ModePartial      = "partial"
)

// Grader adalah aturan satu jenis soal.
type Grader interface {
	Type() string
	// ValidateQuestion dipanggil saat soal disimpan. points adalah bobot soal (dipakai essay:
	// total rubrik harus sama dengan bobot).
	ValidateQuestion(content, key, scoring json.RawMessage, points float64) error
	// PrepareForStudent mengacak elemen dengan seed (elemen "fixed" tetap di tempatnya) dan tidak
	// pernah menyertakan kunci.
	PrepareForStudent(content json.RawMessage, seed int32) (json.RawMessage, error)
	// ValidateAnswer dipanggil sebelum jawaban disimpan. Jawaban kosong (null) selalu sah.
	ValidateAnswer(content, answer json.RawMessage) error
	// Grade dipanggil oleh worker penilaian di server.
	Grade(in GradeInput) (GradeResult, error)
}

type GradeInput struct {
	Content, Key, Scoring, Answer json.RawMessage
}

type GradeResult struct {
	// Ratio 0..1 (boleh negatif bila ada penalti). Skor = Ratio × bobot.
	Ratio float64
	// Detail disimpan di answers.grading_detail.
	Detail json.RawMessage
	// NeedsReview: jenis hibrida, jawaban tidak cocok dengan kunci sehingga perlu diperiksa guru.
	NeedsReview bool
	// Manual: jenis yang dinilai guru (rubrik); status tetap pending.
	Manual bool
}

// Error adalah kesalahan validasi pada field tertentu (dipetakan service ke apperror.Validation).
type Error struct {
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Field + ": " + e.Message }

func errorf(field, format string, args ...any) error {
	return &Error{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Scoring adalah isi kolom question_versions.scoring.
type Scoring struct {
	Mode         string  `json:"mode"`
	WrongPenalty float64 `json:"wrong_penalty,omitempty"`
}

var registry = map[string]Grader{}

func register(g Grader) { registry[g.Type()] = g }

// Get mengembalikan grader untuk jenis soal, bila ada.
func Get(typeCode string) (Grader, bool) {
	g, ok := registry[typeCode]
	return g, ok
}

// Types mengembalikan semua jenis soal yang punya grader (terurut).
func Types() []string {
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func init() {
	for _, g := range []Grader{
		singleChoice{}, multipleChoice{}, trueFalse{}, shortAnswer{}, essay{},
		trueFalseGroup{}, matching{}, ordering{}, categorize{}, numeric{}, fillBlank{},
	} {
		register(g)
	}
}
