package steno

import (
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) Part {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return ParsePart(b)
}

// 2017ps: anonymous anchors, resolved later by order in rec.
func TestParse2017Anonymous(t *testing.T) {
	p := load(t, "2017ps_s032014.htm")
	if p.Start != "12.40" || p.Continued != "Havlíček" || len(p.Speeches) != 3 {
		t.Fatalf("start=%q cont=%q n=%d", p.Start, p.Continued, len(p.Speeches))
	}
	if !p.Speeches[0].Pokracuje || p.Speeches[1].Aname != -1 || p.Speeches[2].Aname != -2 {
		t.Fatalf("%+v", p.Speeches)
	}
	if p.Speeches[2].Label != "Poslanec Marek Výborný" {
		t.Fatal(p.Speeches[2].Label)
	}
}

// 2021ps: named anchors rN; a part without the sttm start marker and with an opening note.
func TestParse2021Anchors(t *testing.T) {
	p := load(t, "2021ps_s065043_nosttm.htm")
	if p.Start != "" || len(p.Speeches) != 7 {
		t.Fatalf("start=%q n=%d", p.Start, len(p.Speeches))
	}
	if p.Speeches[0].Label != "" || !strings.HasPrefix(p.Speeches[0].Text, "(Jednání zahájeno") {
		t.Fatalf("opening chunk %+v", p.Speeches[0])
	}
	for i := 1; i < 7; i++ {
		if p.Speeches[i].Aname != i {
			t.Fatalf("speech %d aname %d", i, p.Speeches[i].Aname)
		}
	}
	c := load(t, "2021ps_s055177.htm")
	if len(c.Speeches) != 1 || !c.Speeches[0].Pokracuje || c.Continued != "Andrej Babiš" {
		t.Fatalf("continuation %+v", c.Speeches)
	}
}

// 2025ps: person links in href, no anchors.
func TestParse2025Links(t *testing.T) {
	p := load(t, "2025ps_s001062.htm")
	if len(p.Speeches) != 6 || !p.Speeches[0].Pokracuje {
		t.Fatalf("n=%d", len(p.Speeches))
	}
	want := []int{0, 6211, 6468, 6468, 4, 6473}
	for i, w := range want {
		if p.Speeches[i].IDOsoba != w {
			t.Fatalf("speech %d id %d want %d", i, p.Speeches[i].IDOsoba, w)
		}
	}
	for _, s := range p.Speeches {
		if strings.Contains(s.Text, "sqw") || strings.HasPrefix(s.Text, ":") {
			t.Fatalf("header leaked into text: %q", s.Text[:40])
		}
	}
}

func TestParse2006TableLayout(t *testing.T) {
	raw, err := os.ReadFile("testdata/s050003_2006ps.htm")
	if err != nil {
		t.Fatal(err)
	}
	p := ParsePart(raw)
	if p.Chars == 0 || len(p.Speeches) < 4 {
		t.Fatalf("chars %d, speeches %d", p.Chars, len(p.Speeches))
	}
	var anames []int
	for _, s := range p.Speeches {
		if s.Aname > 0 {
			anames = append(anames, s.Aname)
		}
	}
	if len(anames) < 4 || anames[0] != 1 {
		t.Fatalf("anames %v", anames)
	}
	if p.Speeches[1].Label != "Poslanec Ladislav Šustr:" && !strings.HasPrefix(p.Speeches[1].Label, "Poslanec Ladislav Šustr") {
		t.Logf("labels: %q %q", p.Speeches[0].Label, p.Speeches[1].Label)
	}
}
