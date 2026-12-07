package retrieval

import (
	"strings"
	"testing"
)

func TestPassages(t *testing.T) {
	long := strings.Repeat("Věta má přesně třicet znaků. ", 40) // 1160 chars
	text := "Krátký odstavec.\nDruhý krátký.\n" + strings.TrimSpace(long)
	ps := Passages(text)
	if len(ps) < 2 {
		t.Fatalf("%v", ps)
	}
	rs := []rune(text)
	for _, p := range ps {
		if p.End-p.Start > MaxPassage {
			t.Fatalf("too long %v", p)
		}
		if rs[p.Start] == ' ' {
			t.Fatalf("starts with space %v", p)
		}
	}
	if ps[0].Start != 0 || ps[len(ps)-1].End != len(rs) {
		t.Fatalf("not covering %v", ps)
	}
}

func TestMatchQuery(t *testing.T) {
	if q := MatchQuery("Rozpočet na rok 2026", "OR"); q != `"rozpocet" OR "na" OR "rok" OR "2026" OR "2026"` {
		t.Fatal(q)
	}
	if SliceRunes("žluťoučký kůň", 10, 13) != "kůň" {
		t.Fatal(SliceRunes("žluťoučký kůň", 10, 13))
	}
}
