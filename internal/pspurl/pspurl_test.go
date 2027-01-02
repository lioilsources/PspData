package pspurl

import "testing"

func TestURLs(t *testing.T) {
	f, ok := PartFile(65, 170)
	if !ok || f != "s065170.htm" {
		t.Fatal(f)
	}
	if _, ok := PartFile(1, 1000); ok {
		t.Fatal("turn > 999 must be rejected")
	}
	if u := Part("2021ps", 65, f, 3); u != "https://www.psp.cz/eknih/2021ps/stenprot/065schuz/s065170.htm#r3" {
		t.Fatal(u)
	}
	if w := AudioWindow("2025-11-03", 840); w != "202511031358"+"1412" {
		t.Fatal(w)
	}
	if u := Print("2025ps", 12, 0); u != "https://www.psp.cz/sqw/text/tiskt.sqw?O=10&CT=12&CT1=0" {
		t.Fatal(u)
	}
	if u := AudioDay("2021ps", "2022-03-01"); u != "https://www.psp.cz/eknih/2021ps/audio/2022/03/01/index.htm" {
		t.Fatal(u)
	}
}
