package product

import "testing"

func TestValid(t *testing.T) {
	for _, c := range All {
		if !Valid(c) {
			t.Errorf("Valid(%q) = false", c)
		}
	}
	for _, c := range []string{"", "Core", "billing", " exam"} {
		if Valid(c) {
			t.Errorf("Valid(%q) = true", c)
		}
	}
}

func TestIsPaid(t *testing.T) {
	cases := map[string]bool{Core: false, Admin: true, Learning: true, Exam: true, "x": false}
	for c, want := range cases {
		if got := IsPaid(c); got != want {
			t.Errorf("IsPaid(%q) = %v, want %v", c, got, want)
		}
	}
}
