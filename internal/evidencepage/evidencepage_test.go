package evidencepage

import (
	"bytes"
	"strings"
	"testing"

	"pspdata/internal/quote"
)

var v = Vote{IDHlasovani: 81435, Cislo: 146, Schuze: 74, Date: "2023-09-12", Time: "11:42", Title: "Vl.n.z. o státním rozpočtu ČR na rok 2024",
	Result: "A", For: 101, Against: 82, Abstained: 0, NotVoted: 3, Present: 186, Quorum: 94,
	Clubs: []ClubTally{{"ODS", 33, 0, 0, 1, 0}}, Names: []NamedVote{{"Stanislav Blaha", "ODS", "A"}}, SourceURL: "https://www.psp.cz/sqw/hlasy.sqw?g=81435"}

func TestVoteWording(t *testing.T) {
	want := "Hlasování č. 146 na 74. schůzi dne 12. 9. 2023 v 11:42: Vl.n.z. o státním rozpočtu ČR na rok 2024. Výsledek: přijato. Pro 101, proti 82, zdrželo se 0, nehlasovalo 3, přihlášeno 186, kvórum 94."
	if got := VoteSentence(v); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	if got := ClubSentence(v.Clubs[0]); got != "Klub ODS: pro 33, proti 0, zdrželo se 0, nehlasovalo 1, nepřítomno 0." {
		t.Fatal(got)
	}
	if got := PersonSentence(v.Names[0]); got != "Stanislav Blaha (ODS): pro." {
		t.Fatal(got)
	}
}

// every sentence must pass Pravdoměr's quote gate against the rendered page text
func TestSentencesPassQuoteGate(t *testing.T) {
	var b bytes.Buffer
	if err := RenderVote(&b, v, "7. 12. 2026"); err != nil {
		t.Fatal(err)
	}
	page := quote.Normalize(htmlText(b.String()))
	for _, s := range []string{VoteSentence(v), ClubSentence(v.Clubs[0]), PersonSentence(v.Names[0]), Attribution("7. 12. 2026")} {
		if _, ok := quote.Find(page, s, 0); !ok {
			t.Errorf("sentence not on page: %s", s)
		}
	}
	p := Print{CT: 12, Obdobi: "2025ps", Title: "Novela zákona o daních z příjmů", Author: "Vláda", Submitted: "2025-12-01",
		Steps: []PrintStep{{"2025-12-01", "předložen"}}, SourceURL: "https://www.psp.cz/"}
	b.Reset()
	RenderPrint(&b, p, "7. 12. 2026")
	page = quote.Normalize(htmlText(b.String()))
	for _, s := range []string{PrintSentence(p), StepSentence(p.Steps[0])} {
		if _, ok := quote.Find(page, s, 0); !ok {
			t.Errorf("sentence not on page: %s", s)
		}
	}
	if PrintSentence(p) != "Sněmovní tisk 12 (2025ps): Novela zákona o daních z příjmů. Navrhovatel: Vláda. Předloženo 1. 12. 2025." {
		t.Fatal(PrintSentence(p))
	}
}

// htmlText is a minimal tag stripper for the test (the page has no scripts).
func htmlText(h string) string {
	var b strings.Builder
	in := false
	for _, r := range h {
		switch {
		case r == '<':
			in = true
			b.WriteByte(' ')
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	s := strings.NewReplacer("&#34;", "\"", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&#39;", "'").Replace(b.String())
	return s
}
