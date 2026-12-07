// Package pspurl builds links to psp.cz (plan 1, §5.4). Vote and print-history pages
// are links for people only; robots.txt forbids fetching them.
package pspurl

import (
	"fmt"
	"strings"
)

const base = "https://www.psp.cz"

// PeriodNo maps a period label to the number used by tiskt.sqw and historie.sqw.
var PeriodNo = map[string]int{"1993ps": 1, "1996ps": 2, "1998ps": 3, "2002ps": 4, "2006ps": 5,
	"2010ps": 6, "2013ps": 7, "2017ps": 8, "2021ps": 9, "2025ps": 10}

// PeriodByOrg maps organy.id_organ of a Chamber period to its label.
var PeriodByOrg = map[int]string{165: "1993ps", 166: "1996ps", 167: "1998ps", 168: "2002ps", 169: "2006ps",
	170: "2010ps", 171: "2013ps", 172: "2017ps", 173: "2021ps", 174: "2025ps"}

// OrgByPeriod is the inverse of PeriodByOrg.
var OrgByPeriod = func() map[string]int {
	m := map[string]int{}
	for k, v := range PeriodByOrg {
		m[v] = k
	}
	return m
}()

// PartFile is the file name of a steno part. Names are published as sNNNMMM.htm; for a
// turn above 999 the pattern is unknown (O12) and ok is false.
func PartFile(schuze, turn int) (name string, ok bool) {
	if schuze > 999 || turn > 999 || schuze < 1 || turn < 1 {
		return "", false
	}
	return fmt.Sprintf("s%03d%03d.htm", schuze, turn), true
}

// Part links to a steno part file; aname > 0 adds the #rN anchor.
func Part(obdobi string, schuze int, file string, aname int) string {
	u := fmt.Sprintf("%s/eknih/%s/stenprot/%03dschuz/%s", base, obdobi, schuze, file)
	if aname > 0 {
		u += fmt.Sprintf("#r%d", aname)
	}
	return u
}

// MeetingZip is the ZIP with all parts of a finished meeting.
func MeetingZip(obdobi string, schuze int) string {
	return fmt.Sprintf("%s/eknih/%s/stenprot/zip/%03dschuz.zip", base, obdobi, schuze)
}

// ZipIndex lists meeting ZIPs of a period.
func ZipIndex(obdobi string) string {
	return fmt.Sprintf("%s/eknih/%s/stenprot/zip/index.htm", base, obdobi)
}

// AudioDay is the (allowed) audio index page of a day; date is YYYY-MM-DD.
func AudioDay(obdobi, date string) string {
	p := strings.Split(date, "-")
	if len(p) != 3 {
		return ""
	}
	return fmt.Sprintf("%s/eknih/%s/audio/%s/%s/%s/index.htm", base, obdobi, p[0], p[1], p[2])
}

// AudioWindow is the 14-minute audio window that contains a part starting at fromMin
// (minutes after midnight): it starts two minutes earlier, the part begins at 120 s.
func AudioWindow(date string, fromMin int) string {
	if fromMin < 0 || len(date) != 10 {
		return ""
	}
	s := fromMin - 2
	e := s + 14
	if s < 0 {
		return ""
	}
	return fmt.Sprintf("%s%02d%02d%02d%02d", strings.ReplaceAll(date, "-", ""), s/60, s%60, (e/60)%24, e%60)
}

// Print links to the print text page.
func Print(obdobi string, ct, cisloZa int) string {
	return fmt.Sprintf("%s/sqw/text/tiskt.sqw?O=%d&CT=%d&CT1=%d", base, PeriodNo[obdobi], ct, cisloZa)
}

// PrintHistory links to the history of a print.
func PrintHistory(obdobi string, ct int) string {
	return fmt.Sprintf("%s/sqw/historie.sqw?o=%d&t=%d", base, PeriodNo[obdobi], ct)
}

// Vote links to a vote record (for people; not fetched by robots).
func Vote(idHlasovani int) string { return fmt.Sprintf("%s/sqw/hlasy.sqw?g=%d", base, idHlasovani) }

// Person links to a person's page.
func Person(idOsoba int) string { return fmt.Sprintf("%s/sqw/detail.sqw?id=%d", base, idOsoba) }
