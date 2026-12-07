package czstem

import "testing"

func TestStemGroupsForms(t *testing.T) {
	groups := [][]string{
		{"rozpocet", "rozpoctu", "rozpoctem"},
		{"zakon", "zakona", "zakonu", "zakonem", "zakony", "zakonech"},
		{"vlada", "vlady", "vlade", "vladou"},
		{"poslanec", "poslance"},
	}
	for _, g := range groups {
		base := Stem(g[1])
		for _, w := range g[1:] {
			if Stem(w) != base {
				t.Errorf("%s → %s, %s → %s", g[1], base, w, Stem(w))
			}
		}
	}
	if Stem("2026") != "2026" || Stem("dan") != "dan" {
		t.Error("short or numeric token changed")
	}
}
