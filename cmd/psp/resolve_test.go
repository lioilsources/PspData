package main

import (
	"reflect"
	"testing"
)

func TestAlignSeq(t *testing.T) {
	// speeches: chair, MP, chair, minister; rec has an extra row the HTML lacks
	a := []int{6105, 6533, 6105, 6479}
	b := []int{6105, 6533, 7000, 6105, 6479}
	if got := alignSeq(a, b); !reflect.DeepEqual(got, []int{0, 1, 3, 4}) {
		t.Fatal(got)
	}
	// a speech missing in rec stays unaligned
	if got := alignSeq([]int{1, 2, 3}, []int{1, 3}); !reflect.DeepEqual(got, []int{0, -1, 1}) {
		t.Fatal(got)
	}
}

func TestLabelHasSurname(t *testing.T) {
	if !labelHasSurname("pokračuje Marek Novák", "novak") {
		t.Fatal("surname not found")
	}
	if labelHasSurname("pokračuje Marek Novák", "nova") {
		t.Fatal("partial word matched")
	}
}

func TestRole(t *testing.T) {
	cases := map[string]string{
		"Předsedající Věra Kovářová":      "chair",
		"Ministr financí Zbyněk Stanjura": "government",
		"Poslankyně Olga Richterová":      "mp",
		"Senátor Pavel Fischer":           "other",
	}
	for l, want := range cases {
		if got := role(l, 0); got != want {
			t.Errorf("%s: %s", l, got)
		}
	}
	if role("Předseda PSP Tomio Okamura", 5) != "mp" || role("Poslanec X", 4) != "chair" {
		t.Error("druh not applied")
	}
}

func TestVoteLabel(t *testing.T) {
	cases := []struct{ stance, vote, want string }{
		{"for", "A", "match"}, {"against", "B", "match"}, {"against", "N", "match"},
		{"for", "N", "differ"}, {"against", "A", "differ"},
		{"for", "C", "abstained"}, {"against", "K", "abstained"},
		{"for", "@", "not_voted"}, {"for", "M", "not_voted"}, {"for", "F", "not_voted"},
		{"conditional", "A", "unclear"},
	}
	for _, c := range cases {
		if got := voteLabel(c.stance, c.vote); got != c.want {
			t.Errorf("%s/%s = %s", c.stance, c.vote, got)
		}
	}
	if isoWeek("2026-01-01") != "2026-W01" || isoWeek("2025-12-29") != "2026-W01" {
		t.Error(isoWeek("2025-12-29"))
	}
}
