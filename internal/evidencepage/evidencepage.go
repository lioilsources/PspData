// Package evidencepage renders the plain evidence pages /d/vote, /d/print and /d/speech
// (plan 1, §10.3). Their sentences are fixed templates because the class A checker and
// Pravdoměr quote them verbatim; tests pin the exact wording.
package evidencepage

import (
	"fmt"
	"html/template"
	"io"
	"strings"
	"time"
)

// Attribution is required by the PSP terms of use (plan 1, §0.4).
func Attribution(processed string) string {
	return fmt.Sprintf("Zdroj: Poslanecká sněmovna PČR, psp.cz. Zpracováno %s.", processed)
}

// CzDate formats YYYY-MM-DD as "12. 9. 2023".
func CzDate(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return fmt.Sprintf("%d. %d. %d", t.Day(), int(t.Month()), t.Year())
}

// ClubTally is one club's result in a vote.
type ClubTally struct {
	Club                                      string
	For, Against, Abstained, NotVoted, Absent int
}

// NamedVote is one MP's vote.
type NamedVote struct {
	Name, Club, Vote string // Vote: letter from hl_poslanec
}

// Vote holds what /d/vote shows.
type Vote struct {
	IDHlasovani, Cislo, Schuze                         int
	Date, Time, Title, Result                          string // Result: A, R or other
	For, Against, Abstained, NotVoted, Present, Quorum int
	Clubs                                              []ClubTally
	Names                                              []NamedVote
	SourceURL                                          string
}

// ResultText maps hl_hlasovani.vysledek to Czech.
func ResultText(v string) string {
	switch v {
	case "A":
		return "přijato"
	case "R":
		return "zamítnuto"
	case "K":
		return "nedosaženo kvóra"
	}
	return "výsledek neznámý"
}

// VoteLetter maps a vote letter to the Czech word used on the page.
func VoteLetter(l string) string {
	switch l {
	case "A":
		return "pro"
	case "B", "N":
		return "proti"
	case "C", "K":
		return "zdržel se"
	case "F":
		return "nehlasoval"
	case "@", "W":
		return "nepřihlášen"
	case "M":
		return "omluven"
	}
	return "neznámo"
}

// VoteSentence is the main sentence of a vote page.
func VoteSentence(v Vote) string {
	return fmt.Sprintf("Hlasování č. %d na %d. schůzi dne %s v %s: %s. Výsledek: %s. Pro %d, proti %d, zdrželo se %d, nehlasovalo %d, přihlášeno %d, kvórum %d.",
		v.Cislo, v.Schuze, CzDate(v.Date), v.Time, strings.TrimRight(v.Title, ". "), ResultText(v.Result), v.For, v.Against, v.Abstained, v.NotVoted, v.Present, v.Quorum)
}

// ClubSentence is one club line of a vote page.
func ClubSentence(c ClubTally) string {
	return fmt.Sprintf("Klub %s: pro %d, proti %d, zdrželo se %d, nehlasovalo %d, nepřítomno %d.", c.Club, c.For, c.Against, c.Abstained, c.NotVoted, c.Absent)
}

// PersonSentence is one line of the named list.
func PersonSentence(n NamedVote) string {
	if n.Club == "" {
		return fmt.Sprintf("%s: %s.", n.Name, VoteLetter(n.Vote))
	}
	return fmt.Sprintf("%s (%s): %s.", n.Name, n.Club, VoteLetter(n.Vote))
}

// PrintStep is one step of a print's history.
type PrintStep struct{ Date, Text string }

// Print holds what /d/print shows.
type Print struct {
	IDTisk, CT            int
	Obdobi, Title, Author string
	Submitted             string // YYYY-MM-DD or ""
	Steps                 []PrintStep
	LawNumber             string // "123/2024 Sb." or ""
	FinalVoteURL          string
	FinalVoteSentence     string
	SourceURL             string
}

// PrintSentence is the main sentence of a print page.
func PrintSentence(p Print) string {
	s := fmt.Sprintf("Sněmovní tisk %d (%s): %s.", p.CT, p.Obdobi, strings.TrimRight(p.Title, ". "))
	if p.Author != "" {
		s += fmt.Sprintf(" Navrhovatel: %s.", strings.TrimRight(p.Author, ". "))
	}
	if p.Submitted != "" {
		s += fmt.Sprintf(" Předloženo %s.", CzDate(p.Submitted))
	}
	if p.LawNumber != "" {
		s += fmt.Sprintf(" Vyhlášeno ve Sbírce zákonů pod číslem %s.", p.LawNumber)
	}
	return s
}

// StepSentence is one history line.
func StepSentence(st PrintStep) string {
	if st.Date == "" {
		return st.Text + "."
	}
	return fmt.Sprintf("%s: %s.", CzDate(st.Date), strings.TrimRight(st.Text, ". "))
}

// Speech holds what /d/speech shows.
type Speech struct {
	SpeechID                  int64
	Date, Speaker, Role, Club string
	Schuze                    int
	Agenda, Print             string
	Paragraphs                []string
	SourceURL, AudioIndexURL  string
	AudioWindow               string
}

// SpeechHeader is the header sentence of a speech page.
func SpeechHeader(s Speech) string {
	h := fmt.Sprintf("Projev ze dne %s na %d. schůzi Poslanecké sněmovny. Řečník: %s", CzDate(s.Date), s.Schuze, s.Speaker)
	if s.Club != "" {
		h += " (" + s.Club + ")"
	}
	h += "."
	if s.Agenda != "" {
		h += " Bod: " + strings.TrimRight(s.Agenda, ". ") + "."
	}
	if s.Print != "" {
		h += " " + strings.TrimRight(s.Print, ". ") + "."
	}
	return h
}

var page = template.Must(template.New("p").Parse(`<!DOCTYPE html>
<html lang="cs"><head><meta charset="utf-8"><title>{{.Title}}</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem;color:#1a1a1a}footer{margin-top:2rem;font-size:.9em;color:#555}</style>
</head><body>
<h1>{{.Title}}</h1>
{{range .Lines}}<p>{{.}}</p>
{{end}}{{if .List}}<ul>
{{range .List}}<li>{{.}}</li>
{{end}}</ul>{{end}}
<p><a href="{{.SourceURL}}">Originál na psp.cz</a>{{if .Extra}} · {{.Extra}}{{end}}</p>
<footer>{{.Footer}}</footer>
</body></html>
`))

type pageData struct {
	Title     string
	Lines     []string
	List      []string
	SourceURL string
	Extra     string
	Footer    string
}

// RenderVote writes /d/vote.
func RenderVote(w io.Writer, v Vote, processed string) error {
	d := pageData{Title: fmt.Sprintf("Hlasování č. %d, %d. schůze, %s", v.Cislo, v.Schuze, CzDate(v.Date)),
		Lines: []string{VoteSentence(v)}, SourceURL: v.SourceURL, Footer: Attribution(processed)}
	for _, c := range v.Clubs {
		d.Lines = append(d.Lines, ClubSentence(c))
	}
	for _, n := range v.Names {
		d.List = append(d.List, PersonSentence(n))
	}
	return page.Execute(w, d)
}

// RenderPrint writes /d/print.
func RenderPrint(w io.Writer, p Print, processed string) error {
	d := pageData{Title: fmt.Sprintf("Sněmovní tisk %d (%s)", p.CT, p.Obdobi), Lines: []string{PrintSentence(p)},
		SourceURL: p.SourceURL, Footer: Attribution(processed)}
	if p.FinalVoteSentence != "" {
		d.Lines = append(d.Lines, "Závěrečné hlasování: "+p.FinalVoteSentence)
	}
	for _, s := range p.Steps {
		d.List = append(d.List, StepSentence(s))
	}
	return page.Execute(w, d)
}

// RenderSpeech writes /d/speech.
func RenderSpeech(w io.Writer, s Speech, processed string) error {
	d := pageData{Title: fmt.Sprintf("Projev %s, %s", s.Speaker, CzDate(s.Date)), Lines: append([]string{SpeechHeader(s)}, s.Paragraphs...),
		SourceURL: s.SourceURL, Footer: Attribution(processed)}
	if s.AudioIndexURL != "" && s.AudioWindow != "" {
		d.Extra = fmt.Sprintf("zvukový záznam: okno %s na stránce %s, část začíná ve 2:00", s.AudioWindow, s.AudioIndexURL)
	}
	return page.Execute(w, d)
}

// Membership is one interval of club membership or of a function.
type Membership struct {
	What, Organ string // club abbreviation or function name; organ name for functions
	From, To    string // YYYY-MM-DD; To "" = until now
}

// Person holds what /d/person shows.
type Person struct {
	IDOsoba   int64
	Name      string
	Regions   []Membership // What = region name, Organ = period label
	Clubs     []Membership
	Functions []Membership
	SourceURL string
}

func interval(m Membership) string {
	if m.To == "" || m.To >= "9999" {
		return fmt.Sprintf("od %s", CzDate(m.From))
	}
	return fmt.Sprintf("od %s do %s", CzDate(m.From), CzDate(m.To))
}

// RegionSentence: "Volební období 2021ps: zvolen(a) ve volebním kraji Jihomoravský."
func RegionSentence(name string, m Membership) string {
	return fmt.Sprintf("%s, volební období %s: volební kraj %s.", name, m.Organ, m.What)
}

// ClubMemberSentence: "Jan Novák: člen klubu ANO od 12. 10. 2021 do 8. 10. 2025."
func ClubMemberSentence(name string, m Membership) string {
	return fmt.Sprintf("%s: člen klubu %s %s.", name, m.What, interval(m))
}

// FunctionSentence: "Jan Novák: Předseda, Volební výbor, od 17. 7. 2002 do 12. 5. 2004."
func FunctionSentence(name string, m Membership) string {
	return fmt.Sprintf("%s: %s, %s, %s.", name, m.What, m.Organ, interval(m))
}

// RenderPerson writes /d/person.
func RenderPerson(w io.Writer, p Person, processed string) error {
	d := pageData{Title: p.Name, SourceURL: p.SourceURL, Footer: Attribution(processed)}
	for _, m := range p.Regions {
		d.List = append(d.List, RegionSentence(p.Name, m))
	}
	for _, m := range p.Clubs {
		d.List = append(d.List, ClubMemberSentence(p.Name, m))
	}
	for _, m := range p.Functions {
		d.List = append(d.List, FunctionSentence(p.Name, m))
	}
	return page.Execute(w, d)
}

// Meeting holds what /d/meeting shows.
type Meeting struct {
	Obdobi    string
	Schuze    int
	Start     string // YYYY-MM-DD
	StartHour string // "14"
	End       string
	SourceURL string
}

// MeetingSentence: "74. schůze Poslanecké sněmovny (2021ps) začala 5. 9. 2023 ve 14 hodin."
func MeetingSentence(m Meeting) string {
	s := fmt.Sprintf("%d. schůze Poslanecké sněmovny (%s) začala %s", m.Schuze, m.Obdobi, CzDate(m.Start))
	if m.StartHour != "" {
		s += fmt.Sprintf(" v %s hodin", strings.TrimLeft(m.StartHour, "0"))
	}
	s += "."
	if m.End != "" {
		s += fmt.Sprintf(" Skončila %s.", CzDate(m.End))
	}
	return s
}

// RenderMeeting writes /d/meeting.
func RenderMeeting(w io.Writer, m Meeting, processed string) error {
	return page.Execute(w, pageData{Title: fmt.Sprintf("%d. schůze (%s)", m.Schuze, m.Obdobi), Lines: []string{MeetingSentence(m)},
		SourceURL: m.SourceURL, Footer: Attribution(processed)})
}
