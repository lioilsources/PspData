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

func TestCzDate(t *testing.T) {
	for in, want := range map[string]string{
		"16.02.2022":  "2022-02-16",
		"27. 5. 2013": "2013-05-27",
		"2013-05-27":  "2013-05-27",
		"květen 2013": "květen 2013",
	} {
		if got := czDate(in); got != want {
			t.Errorf("czDate(%q) = %q, want %q", in, got, want)
		}
	}
	if m, ok := dateMatches("27. 5. 2013", "2013-05-27"); !ok || !m {
		t.Errorf("Czech date should match ISO date")
	}
}

func TestOrgFor(t *testing.T) {
	if orgFor(Structure{Object: Object{Obdobi: "2010PS"}}, Context{Obdobi: "2021ps"}) != 170 {
		t.Errorf("period named in the statement should win")
	}
	if orgFor(Structure{}, Context{Obdobi: "2021ps"}) != 173 {
		t.Errorf("context period should be the fallback")
	}
}

func TestFunctionMatches(t *testing.T) {
	for _, c := range []struct {
		claim, actual string
		want          bool
	}{
		{"předseda", "Předseda komise SKBA", true},
		{"Předseda komise SKBA", "Předseda komise SKBA", true},
		{"místopředseda", "Předseda", false},
		{"předseda", "Místopředseda", false},
		{"", "Předseda", false},
		{"předsedkyní", "Předseda", true},
		{"předsedkyně", "Předseda komise", true},
		{"místopředsedkyní", "Předseda", false},
		{"členkou", "Člen", true},
	} {
		if got := functionMatches(c.claim, c.actual); got != c.want {
			t.Errorf("functionMatches(%q, %q) = %v", c.claim, c.actual, got)
		}
	}
}
