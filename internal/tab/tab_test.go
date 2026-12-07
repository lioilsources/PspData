package tab

import "testing"

func TestDateMatches(t *testing.T) {
	cases := []struct {
		claim, actual string
		match, comp   bool
	}{
		{"2023", "2023-09-12", true, true}, {"2023-09", "2023-09-12", true, true}, {"2023-09-13", "2023-09-12", false, true},
		{"v září", "2023-09-12", false, false},
	}
	for _, c := range cases {
		m, ok := dateMatches(c.claim, c.actual)
		if m != c.match || ok != c.comp {
			t.Errorf("%q vs %q: %v %v", c.claim, c.actual, m, ok)
		}
	}
}

func TestLetters(t *testing.T) {
	for l, want := range map[string]string{"A": "for", "B": "against", "N": "against", "C": "abstained", "K": "abstained", "F": "not_voted", "@": "absent", "M": "absent"} {
		if got := letterValue(l); got != want {
			t.Errorf("%s = %s", l, got)
		}
	}
	if len(aliases["STAN"]) == 0 {
		t.Fatal("aliases not embedded")
	}
}

func TestNegationFlipsEvidence(t *testing.T) {
	if flip("supports") != "refutes" || flip("context") != "context" {
		t.Fatal("flip")
	}
}
