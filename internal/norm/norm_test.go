package norm

import (
	"reflect"
	"testing"
)

func TestClean(t *testing.T) {
	in := "Dobrý" + string(rune(0xa0)) + "den,  vážení" + string(rune(0x2060)) + " kolegové.\n\n  (Potlesk.)  \n"
	want := "Dobrý den, vážení kolegové.\n(Potlesk.)"
	if got := Clean(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestTokens(t *testing.T) {
	text := "Zákon „o rozpočtu“ – schodek 286,5 miliardy. (Potlesk z lavic ANO.) (a to je fakt)"
	got := Words(text)
	want := []string{"zákon", "o", "rozpočtu", "schodek", "286,5", "miliardy", "a", "to", "je", "fakt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	ts := Tokens(text)
	rs := []rune(text)
	if s := string(rs[ts[2].Start:ts[2].End]); s != "rozpočtu" {
		t.Fatalf("span %q", s)
	}
}

func TestFoldKey(t *testing.T) {
	if Fold("příliš žluťoučký") != "prilis zlutoucky" {
		t.Fatal(Fold("příliš žluťoučký"))
	}
	if Key("Ano, PŘIJATO!") != "ano přijato" {
		t.Fatal(Key("Ano, PŘIJATO!"))
	}
}
