package cite

import "testing"

const speech = "Vážený pane předsedající, dámy a pánové, schodek státního rozpočtu na příští rok je 286 miliard korun. " +
	"To je nejvíc v historii a vláda to tají. (Potlesk.) Proto navrhuji zamítnutí v prvním čtení."

func TestExactIgnoresPunctuationAndNotes(t *testing.T) {
	r := MatchText("schodek státního rozpočtu na příští rok je 286 miliard", speech)
	if r.Match != "exact" || r.Text != "schodek státního rozpočtu na příští rok je 286 miliard" {
		t.Fatalf("%+v", r)
	}
	r = MatchText("vláda to tají. Proto navrhuji", speech) // note (Potlesk.) in between
	if r.Match != "exact" {
		t.Fatalf("%+v", r)
	}
}

func TestApproximate(t *testing.T) {
	r := MatchText("schodek státního rozpočtu na příští rok je teda 286 miliardy korun a to je nejvíc v historii", speech)
	if r.Match != "found" {
		t.Fatalf("%+v", r)
	}
	r = MatchText("ministr zdravotnictví slíbil nové nemocnice v každém kraji do konce roku", speech)
	if r.Match != "not_found" {
		t.Fatalf("%+v", r)
	}
}
