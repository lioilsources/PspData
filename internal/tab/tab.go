// Package tab is the deterministic class A checker tab-v1 (plan 1, §9.4): it turns a
// structured statement about the Chamber into a verdict backed by mirror rows and by a
// sentence of one of our evidence pages.
package tab

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pspdata/internal/czstem"
	"pspdata/internal/evidencepage"
	"pspdata/internal/norm"
	"pspdata/internal/pspurl"
	"pspdata/internal/quote"
)

const Method = "tab-v1"

// Structure is the struct-v1 output, plus resolved IDs (filled by the QA generator for
// gold structures; the checker resolves texts when IDs are zero).
type Structure struct {
	Predicate  string  `json:"predicate"`
	Subject    Subject `json:"subject"`
	Object     Object  `json:"object"`
	Value      string  `json:"value"`
	Count      *int    `json:"count,omitempty"`
	Quantifier string  `json:"quantifier,omitempty"`
	Negated    bool    `json:"negated,omitempty"`
	Time       Time    `json:"time"`
}

type Subject struct {
	Type    string `json:"type"`
	Text    string `json:"text,omitempty"`
	IDOsoba int64  `json:"id_osoba,omitempty"`
	IDKlub  int64  `json:"id_klub,omitempty"`
}

type Object struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	Number      *int   `json:"number"`
	This        bool   `json:"this,omitempty"`
	IDHlasovani int64  `json:"id_hlasovani,omitempty"`
	IDTisk      int64  `json:"id_tisk,omitempty"`
	IDOrgan     int64  `json:"id_organ,omitempty"`
	IDBod       int64  `json:"id_bod,omitempty"`
	IDOrg       int    `json:"id_org,omitempty"` // period organ, for meetings
	Schuze      int    `json:"schuze,omitempty"` // meeting number (struct-v2: also for votes)
	Obdobi      string `json:"obdobi,omitempty"` // period label such as "2010ps" when the statement names it
}

type Time struct {
	Text string  `json:"text,omitempty"`
	From *string `json:"from"`
	To   *string `json:"to"`
}

// Context is what the checker knows about the speech the statement comes from.
type Context struct {
	IDOsoba int64  // speaker
	Date    string // YYYY-MM-DD of the speech
	IDTisk  int64  // print of the agenda item
	Obdobi  string // '2021ps'
}

// Evidence follows Pravdoměr's evidence shape with an extra "psp" object.
type Evidence struct {
	URL         string         `json:"url"`
	Site        string         `json:"site"`
	SourceType  string         `json:"source_type"`
	Stance      string         `json:"stance"` // supports | refutes | context
	Quote       string         `json:"quote"`
	Confidence  float64        `json:"confidence"`
	PublishedAt string         `json:"published_at,omitempty"`
	RetrievedAt string         `json:"retrieved_at"`
	PSP         map[string]any `json:"psp"`
}

// Verdict is the result.
type Verdict struct {
	Label    string     `json:"label"` // supported | refuted | unverifiable | not_checked
	Reason   string     `json:"reason,omitempty"`
	Method   string     `json:"method"`
	Evidence []Evidence `json:"evidence"`
}

// Checker holds the connection (app.sqlite with the mirror attached as psp).
type Checker struct {
	DB        *sql.DB
	BaseURL   string // public URL of the service, prefix of /d/... links
	Retrieved string // processing date, injected (no time.Now in the checker)
	Site      string // host name of BaseURL

	printIdx map[int][]printDoc
}

func (c *Checker) unv(reason string) Verdict {
	return Verdict{Label: "unverifiable", Reason: reason, Method: Method, Evidence: []Evidence{}}
}

// Check evaluates one structure.
func (c *Checker) Check(s Structure, ctx Context) Verdict {
	v := c.check(s, ctx)
	if s.Negated && (v.Label == "supported" || v.Label == "refuted") {
		if v.Label == "supported" {
			v.Label = "refuted"
		} else {
			v.Label = "supported"
		}
		for i := range v.Evidence {
			v.Evidence[i].Stance = flip(v.Evidence[i].Stance)
		}
	}
	if v.Evidence == nil {
		v.Evidence = []Evidence{}
	}
	v.Method = Method
	return v
}

func flip(s string) string {
	switch s {
	case "supports":
		return "refutes"
	case "refutes":
		return "supports"
	}
	return s
}

func (c *Checker) check(s Structure, ctx Context) Verdict {
	switch s.Predicate {
	case "person_vote":
		return c.personVote(s, ctx)
	case "club_vote":
		return c.clubVote(s, ctx)
	case "vote_result":
		return c.voteResult(s, ctx)
	case "print_submitted":
		return c.printSubmitted(s, ctx)
	case "print_status":
		return c.printStatus(s, ctx)
	case "law_number":
		return c.lawNumber(s, ctx)
	case "function":
		return c.function(s, ctx)
	case "club_membership":
		return c.clubMembership(s, ctx)
	case "mp_region":
		return c.mpRegion(s, ctx)
	case "attendance":
		return c.attendance(s, ctx)
	case "spoke":
		return c.spoke(s, ctx)
	case "meeting_start":
		return c.meetingStart(s, ctx)
	}
	return c.unv("unsupported_predicate")
}

// ---- resolution ---------------------------------------------------------------------

func orgOf(ctx Context) int { return pspurl.OrgByPeriod[ctx.Obdobi] }

// orgFor prefers a period named in the statement over the context's period.
func orgFor(s Structure, ctx Context) int {
	if o, ok := pspurl.OrgByPeriod[strings.ToLower(strings.TrimSpace(s.Object.Obdobi))]; ok {
		return o
	}
	return orgOf(ctx)
}

func (c *Checker) person(s Structure, ctx Context) (int64, string) {
	if s.Subject.IDOsoba != 0 {
		return s.Subject.IDOsoba, ""
	}
	switch s.Subject.Type {
	case "self":
		if ctx.IDOsoba != 0 {
			return ctx.IDOsoba, ""
		}
		if strings.TrimSpace(s.Subject.Text) == "" {
			return 0, "unknown_speaker"
		}
		// no speaker known but the subject is named: resolve the name like a person
	case "person":
	default:
		return 0, "unsupported_subject"
	}
	words := norm.Words(s.Subject.Text)
	if len(words) == 0 {
		return 0, "ambiguous_person"
	}
	rows, err := c.DB.Query(`SELECT p.id_osoba, o.jmeno, o.prijmeni FROM psp.poslanec p JOIN psp.osoby o USING(id_osoba) WHERE p.id_obdobi = ?`, orgFor(s, ctx))
	if err != nil {
		return 0, "db_error"
	}
	defer rows.Close()
	var hits []int64
	for rows.Next() {
		var id int64
		var j, p string
		rows.Scan(&id, &j, &p)
		pw := norm.Words(p)
		if len(pw) == 0 {
			continue
		}
		okSurname := false
		for _, w := range words {
			// inflected surnames: compare stems ("Blahy" ~ "Blaha")
			if w == pw[len(pw)-1] || czstem.Stem(w) == czstem.Stem(pw[len(pw)-1]) {
				okSurname = true
			}
		}
		if !okSurname {
			continue
		}
		// a first name in the text must match too
		jw := norm.Words(j)
		firstOK := true
		for _, w := range words {
			if len(jw) > 0 && w != pw[len(pw)-1] && czstem.Stem(w) != czstem.Stem(pw[len(pw)-1]) && len([]rune(w)) > 2 {
				firstOK = czstem.Stem(w) == czstem.Stem(jw[0])
			}
		}
		if firstOK {
			hits = append(hits, id)
		}
	}
	if len(hits) != 1 {
		return 0, "ambiguous_person"
	}
	return hits[0], ""
}

//go:embed aliases.json
var aliasesJSON []byte

var aliases = func() map[string][]string {
	m := map[string][]string{}
	json.Unmarshal(aliasesJSON, &m)
	return m
}()

func (c *Checker) clubAt(idOsoba int64, org int, date string) int64 {
	var k sql.NullInt64
	c.DB.QueryRow(`SELECT id_klub FROM psp.x_klub WHERE id_osoba = ? AND id_obdobi = ? AND ? BETWEEN od AND do ORDER BY od DESC LIMIT 1`, idOsoba, org, date).Scan(&k)
	return k.Int64
}

func (c *Checker) club(s Structure, ctx Context, date string) (int64, string) {
	if s.Subject.IDKlub != 0 {
		return s.Subject.IDKlub, ""
	}
	switch s.Subject.Type {
	case "own_club":
		if ctx.IDOsoba == 0 {
			return 0, "unknown_speaker"
		}
		if k := c.clubAt(ctx.IDOsoba, orgOf(ctx), date); k != 0 {
			return k, ""
		}
		return 0, "unknown_club"
	case "club":
		return c.clubByText(s.Subject.Text, orgOf(ctx))
	}
	return 0, "unsupported_subject"
}

func (c *Checker) clubByText(text string, org int) (int64, string) {
	key := norm.Key(text)
	rows, err := c.DB.Query(`SELECT DISTINCT o.id_organ, o.zkratka, o.nazev_organu_cz FROM psp.x_klub k JOIN psp.organy o ON o.id_organ = k.id_klub WHERE k.id_obdobi = ?`, org)
	if err != nil {
		return 0, "db_error"
	}
	defer rows.Close()
	var hits []int64
	for rows.Next() {
		var id int64
		var z, n string
		rows.Scan(&id, &z, &n)
		names := append([]string{z, n}, aliases[z]...)
		for _, a := range names {
			ak := norm.Key(a)
			if ak != "" && (strings.Contains(" "+key+" ", " "+ak+" ") || key == ak) {
				hits = append(hits, id)
				break
			}
		}
	}
	if len(hits) != 1 {
		return 0, "ambiguous_club"
	}
	return hits[0], ""
}

type printDoc struct {
	id    int64
	stems map[string]bool
}

// printByText finds a print of the period by its name (unique, or 1.5× better than the next).
func (c *Checker) printByText(text string, org int) (int64, string) {
	if c.printIdx == nil {
		c.printIdx = map[int][]printDoc{}
	}
	docs, ok := c.printIdx[org]
	if !ok {
		rows, err := c.DB.Query(`SELECT id_tisk, coalesce(nazev_tisku,'') || ' ' || coalesce(uplny_nazev_tisku,'') FROM psp.tisky WHERE id_org_obd = ? ORDER BY id_tisk`, org)
		if err != nil {
			return 0, "db_error"
		}
		for rows.Next() {
			var d printDoc
			var t string
			rows.Scan(&d.id, &t)
			d.stems = map[string]bool{}
			for _, w := range norm.Words(t) {
				if st := czstem.Stem(w); len([]rune(st)) >= 3 {
					d.stems[st] = true
				}
			}
			docs = append(docs, d)
		}
		rows.Close()
		c.printIdx[org] = docs
	}
	var q []string
	for _, w := range norm.Words(text) {
		if st := czstem.Stem(w); len([]rune(st)) >= 3 && !stop[st] {
			q = append(q, st)
		}
	}
	if len(q) == 0 {
		return 0, "ambiguous_reference"
	}
	type sc struct {
		id int64
		s  float64
	}
	var best []sc
	for _, d := range docs {
		n := 0
		for _, st := range q {
			if d.stems[st] {
				n++
			}
		}
		if n > 0 {
			best = append(best, sc{d.id, float64(n) / float64(len(q))})
		}
	}
	sort.Slice(best, func(i, j int) bool {
		return best[i].s > best[j].s || (best[i].s == best[j].s && best[i].id < best[j].id)
	})
	if len(best) == 0 || best[0].s < 0.5 {
		return 0, "ambiguous_reference"
	}
	if len(best) > 1 && best[0].s < 1.5*best[1].s {
		return 0, "ambiguous_reference"
	}
	return best[0].id, ""
}

var stop = map[string]bool{"zakon": true, "navrh": true, "novel": true, "zmen": true, "ktery": true, "tisk": true, "snemovn": true, "vladn": true}

func (c *Checker) print(s Structure, ctx Context) (int64, string) {
	o := s.Object
	if o.IDTisk != 0 {
		return o.IDTisk, ""
	}
	org := orgFor(s, ctx)
	if o.Number != nil && (o.Type == "print" || o.Type == "") {
		var id sql.NullInt64
		c.DB.QueryRow(`SELECT id_tisk FROM psp.tisky WHERE id_org_obd = ? AND ct = ? AND coalesce(cislo_za,0) = 0`, org, *o.Number).Scan(&id)
		if id.Valid {
			return id.Int64, ""
		}
		return 0, "ambiguous_reference"
	}
	if o.This {
		if ctx.IDTisk != 0 {
			return ctx.IDTisk, ""
		}
		return 0, "ambiguous_reference"
	}
	if o.Type == "print" || o.Type == "law" {
		return c.printByText(o.Text, org)
	}
	return 0, "ambiguous_reference"
}

// finalVote returns the final vote of the statement's object.
func (c *Checker) finalVote(s Structure, ctx Context) (int64, string) {
	if s.Object.IDHlasovani != 0 {
		return s.Object.IDHlasovani, ""
	}
	if s.Object.Type == "vote" && s.Object.Number != nil {
		return c.voteByNumber(s, ctx)
	}
	t, why := c.print(s, ctx)
	if t == 0 {
		return 0, why
	}
	var id sql.NullInt64
	c.DB.QueryRow(`SELECT id_hlasovani FROM psp.x_final_vote WHERE id_tisk = ?`, t).Scan(&id)
	if !id.Valid {
		return 0, "no_final_vote"
	}
	if why := c.timeFits(s, ctx, t); why != "" {
		return 0, why
	}
	return id.Int64, ""
}

// voteByNumber resolves "vote no. N at meeting M" in the statement's period; without a
// meeting number the vote date must pick a single vote.
func (c *Checker) voteByNumber(s Structure, ctx Context) (int64, string) {
	org := orgFor(s, ctx)
	day := ""
	if s.Time.From != nil {
		day = *s.Time.From
	}
	q := `SELECT id_hlasovani, datum FROM psp.hl_hlasovani WHERE id_organ = ? AND cislo = ?`
	args := []any{org, *s.Object.Number}
	switch {
	case s.Object.Schuze != 0:
		q += ` AND schuze = ?`
		args = append(args, s.Object.Schuze)
	case len(day) == 10:
		q += ` AND datum = ?`
		args = append(args, day[8:10]+"."+day[5:7]+"."+day[0:4])
	default:
		return 0, "ambiguous_reference"
	}
	rows, err := c.DB.Query(q, args...)
	if err != nil {
		return 0, "db_error"
	}
	defer rows.Close()
	var ids []int64
	var dates []string
	for rows.Next() {
		var id int64
		var d string
		rows.Scan(&id, &d)
		ids = append(ids, id)
		dates = append(dates, d)
	}
	if len(ids) == 0 {
		return 0, "no_record"
	}
	if len(ids) > 1 {
		return 0, "ambiguous_reference"
	}
	if len(day) == 10 && czDate(dates[0]) != day {
		return 0, "ambiguous_time" // the date does not fit the numbered vote: never a refutation
	}
	return ids[0], ""
}

var czDateRe = regexp.MustCompile(`^\s*(\d{1,2})\.\s*(\d{1,2})\.\s*(\d{4})\s*$`)

// czDate turns "16.02.2022" or "16. 2. 2022" into "2022-02-16"; other text is returned as is.
func czDate(t string) string {
	m := czDateRe.FindStringSubmatch(t)
	if m == nil {
		return strings.TrimSpace(t)
	}
	d, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	return fmt.Sprintf("%s-%02d-%02d", m[3], mo, d)
}

var yearRe = regexp.MustCompile(`\b(19|20)\d\d\b`)

// timeFits checks an explicit year against the period of the print.
func (c *Checker) timeFits(s Structure, ctx Context, idTisk int64) string {
	t := strings.ToLower(s.Time.Text)
	if t == "" && s.Time.From == nil {
		return ""
	}
	for _, rel := range []string{"loni", "minule", "tehdy", "předloni", "nedávno"} {
		if strings.Contains(t, rel) && s.Time.From == nil {
			return "ambiguous_time"
		}
	}
	years := yearRe.FindAllString(t, -1)
	if s.Time.From != nil && len(*s.Time.From) >= 4 {
		years = append(years, (*s.Time.From)[:4])
	}
	if len(years) == 0 {
		return ""
	}
	var od, do sql.NullString
	c.DB.QueryRow(`SELECT o.od_organ, o.do_organ FROM psp.tisky t JOIN psp.organy o ON o.id_organ = t.id_org_obd WHERE t.id_tisk = ?`, idTisk).Scan(&od, &do)
	from, to := evidencepage.ISODate(od.String), evidencepage.ISODate(do.String)
	if to == "" {
		to = "9999"
	}
	for _, y := range years {
		if from != "" && (y < from[:4] || y > to[:4]) {
			return "ambiguous_time"
		}
	}
	return ""
}

// ---- evidence -----------------------------------------------------------------------

func (c *Checker) ev(path, stance, sentence, page, published string, psp map[string]any) Evidence {
	// the quoted sentence must pass the quote gate against the page text
	if _, ok := quote.Find(quote.Normalize(page), sentence, 0); !ok {
		stance = "invalid"
	}
	return Evidence{URL: strings.TrimRight(c.BaseURL, "/") + path, Site: c.Site, SourceType: "primary", Stance: stance, Quote: sentence,
		Confidence: 1.0, PublishedAt: published, RetrievedAt: c.Retrieved, PSP: psp}
}

func stanceOf(label string) string {
	if label == "refuted" {
		return "refutes"
	}
	return "supports"
}

func (c *Checker) verdict(label, reason string, e Evidence) Verdict {
	if e.Stance == "invalid" {
		return c.unv("invalid_evidence")
	}
	return Verdict{Label: label, Reason: reason, Evidence: []Evidence{e}}
}

func votePageText(v evidencepage.Vote) string {
	var b strings.Builder
	b.WriteString(evidencepage.VoteSentence(v))
	for _, cl := range v.Clubs {
		b.WriteString(" " + evidencepage.ClubSentence(cl))
	}
	for _, n := range v.Names {
		b.WriteString(" " + evidencepage.PersonSentence(n))
	}
	return b.String()
}

// ---- predicates ---------------------------------------------------------------------

var voteLetters = map[string][]string{"for": {"A"}, "against": {"B", "N"}, "abstained": {"C", "K"}, "not_voted": {"F"}, "absent": {"@", "M", "W"}}

func letterValue(l string) string {
	for v, ls := range voteLetters {
		for _, x := range ls {
			if x == l {
				return v
			}
		}
	}
	return ""
}

func cast(v string) bool { return v == "for" || v == "against" || v == "abstained" }

func (c *Checker) personVote(s Structure, ctx Context) Verdict {
	if _, ok := voteLetters[s.Value]; !ok {
		return c.unv("unsupported_value")
	}
	osoba, why := c.person(s, ctx)
	if osoba == 0 {
		return c.unv(why)
	}
	hlas, why := c.finalVote(s, ctx)
	if hlas == 0 {
		return c.unv(why)
	}
	var letter sql.NullString
	var idPoslanec int64
	c.DB.QueryRow(`SELECT hp.vysledek, hp.id_poslanec FROM psp.hl_poslanec hp JOIN psp.poslanec p ON p.id_poslanec = hp.id_poslanec
		WHERE hp.id_hlasovani = ? AND p.id_osoba = ?`, hlas, osoba).Scan(&letter, &idPoslanec)
	if !letter.Valid {
		return c.unv("not_mp_in_vote")
	}
	v, err := evidencepage.LoadVote(c.DB, hlas)
	if err != nil {
		return c.unv("db_error")
	}
	actual := letterValue(letter.String)
	label := ""
	switch {
	case actual == s.Value:
		label = "supported"
	case cast(actual) && (cast(s.Value) || s.Value == "not_voted" || s.Value == "absent"):
		label = "refuted"
	default:
		return c.unv("did_not_vote")
	}
	sentence := ""
	for _, n := range v.Names {
		if n.Name == evidencepage.PersonName(c.DB, osoba) && n.Vote == letter.String {
			sentence = evidencepage.PersonSentence(n)
			break
		}
	}
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/vote/%d", hlas), stanceOf(label), sentence, votePageText(v), v.Date,
		map[string]any{"source_url": v.SourceURL, "table": "hl_poslanec", "id_hlasovani": hlas, "id_poslanec": idPoslanec}))
}

func (c *Checker) clubVote(s Structure, ctx Context) Verdict {
	if !cast(s.Value) {
		return c.unv("unsupported_value")
	}
	hlas, why := c.finalVote(s, ctx)
	if hlas == 0 {
		return c.unv(why)
	}
	v, err := evidencepage.LoadVote(c.DB, hlas)
	if err != nil {
		return c.unv("db_error")
	}
	klub, why := c.club(s, ctx, v.Date)
	if klub == 0 {
		return c.unv(why)
	}
	abbr := evidencepage.ClubAbbr(c.DB, klub)
	var t *evidencepage.ClubTally
	for i := range v.Clubs {
		if v.Clubs[i].Club == abbr {
			t = &v.Clubs[i]
		}
	}
	if t == nil {
		return c.unv("club_not_in_vote")
	}
	present := t.For + t.Against + t.Abstained + t.NotVoted
	count := map[string]int{"for": t.For, "against": t.Against, "abstained": t.Abstained}
	opposite := map[string]string{"for": "against", "against": "for", "abstained": ""}[s.Value]
	n := count[s.Value]
	label := ""
	switch s.Quantifier {
	case "all":
		if present > 0 && n == present {
			label = "supported"
		} else if n == 0 {
			label = "refuted"
		}
	case "none":
		if n == 0 {
			label = "supported"
		} else if 2*n > present {
			label = "refuted"
		}
	default: // majority, unspecified, some
		if 2*n > present {
			label = "supported"
		} else if n == 0 || (opposite != "" && 2*count[opposite] > present) {
			label = "refuted"
		}
	}
	if label == "" {
		return c.unv("mixed_vote")
	}
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/vote/%d", hlas), stanceOf(label), evidencepage.ClubSentence(*t), votePageText(v), v.Date,
		map[string]any{"source_url": v.SourceURL, "table": "hl_poslanec", "id_hlasovani": hlas, "id_klub": klub}))
}

func (c *Checker) voteResult(s Structure, ctx Context) Verdict {
	if s.Value != "passed" && s.Value != "rejected" {
		return c.unv("unsupported_value")
	}
	hlas, why := c.finalVote(s, ctx)
	if hlas == 0 {
		return c.unv(why)
	}
	v, err := evidencepage.LoadVote(c.DB, hlas)
	if err != nil {
		return c.unv("db_error")
	}
	if v.Result != "A" && v.Result != "R" {
		return c.unv("void_vote")
	}
	ok := (v.Result == "A") == (s.Value == "passed")
	if ok && s.Count != nil && *s.Count != v.For {
		ok = false
	}
	label := map[bool]string{true: "supported", false: "refuted"}[ok]
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/vote/%d", hlas), stanceOf(label), evidencepage.VoteSentence(v), votePageText(v), v.Date,
		map[string]any{"source_url": v.SourceURL, "table": "hl_hlasovani", "id_hlasovani": hlas}))
}

func printPageText(p evidencepage.Print) string {
	var b strings.Builder
	b.WriteString(evidencepage.PrintSentence(p))
	if p.FinalVoteSentence != "" {
		b.WriteString(" Závěrečné hlasování: " + p.FinalVoteSentence)
	}
	for _, s := range p.Steps {
		b.WriteString(" " + evidencepage.StepSentence(s))
	}
	return b.String()
}

// datePrecision compares a claimed date "2025", "2025-12" or "2025-12-01" with an actual date.
func dateMatches(claim, actual string) (match, comparable bool) {
	claim = czDate(claim)
	switch len(claim) {
	case 4, 7, 10:
		if len(actual) < len(claim) {
			return false, false
		}
		return actual[:len(claim)] == claim, true
	}
	return false, false
}

func (c *Checker) printSubmitted(s Structure, ctx Context) Verdict {
	t, why := c.print(s, ctx)
	if t == 0 {
		return c.unv(why)
	}
	p, err := evidencepage.LoadPrint(c.DB, t)
	if err != nil {
		return c.unv("db_error")
	}
	claim := s.Value
	if claim == "" && s.Time.From != nil {
		claim = *s.Time.From
	}
	label := ""
	if m, ok := dateMatches(claim, p.Submitted); ok {
		label = map[bool]string{true: "supported", false: "refuted"}[m]
	} else if claim != "" && p.Author != "" && strings.Contains(norm.Key(p.Author), norm.Key(claim)) {
		label = "supported"
	}
	if label == "" {
		return c.unv("unsupported_value")
	}
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/print/%d", t), stanceOf(label), evidencepage.PrintSentence(p), printPageText(p), p.Submitted,
		map[string]any{"source_url": p.SourceURL, "table": "tisky", "id_tisk": t}))
}

func (c *Checker) printStatus(s Structure, ctx Context) Verdict {
	t, why := c.print(s, ctx)
	if t == 0 {
		return c.unv(why)
	}
	p, err := evidencepage.LoadPrint(c.DB, t)
	if err != nil {
		return c.unv("db_error")
	}
	at := ctx.Date
	if s.Time.From != nil && len(*s.Time.From) == 10 {
		at = *s.Time.From
	}
	var fv evidencepage.Vote
	var hasFV bool
	var fvID sql.NullInt64
	c.DB.QueryRow(`SELECT id_hlasovani FROM psp.x_final_vote WHERE id_tisk = ?`, t).Scan(&fvID)
	if fvID.Valid {
		if v, err := evidencepage.LoadVote(c.DB, fvID.Int64); err == nil && v.Date <= at {
			fv, hasFV = v, true
		}
	}
	label, sentence, page, path, pub := "", "", printPageText(p), fmt.Sprintf("/d/print/%d", t), p.Submitted
	switch s.Value {
	case "submitted":
		if p.Submitted != "" && p.Submitted <= at {
			label, sentence = "supported", evidencepage.PrintSentence(p)
		}
	case "passed", "rejected":
		if hasFV {
			ok := (fv.Result == "A") == (s.Value == "passed")
			label = map[bool]string{true: "supported", false: "refuted"}[ok]
			sentence, page, path, pub = evidencepage.VoteSentence(fv), votePageText(fv), fmt.Sprintf("/d/vote/%d", fvID.Int64), fv.Date
		}
	case "published":
		if n, d := evidencepage.LawNumber(c.DB, t); n != "" && (d == "" || d <= at) {
			label, sentence = "supported", evidencepage.PrintSentence(p)
		}
	default:
		return c.unv("unsupported_value")
	}
	if label == "" {
		return c.unv("status_unknown")
	}
	return c.verdict(label, "", c.ev(path, stanceOf(label), sentence, page, pub, map[string]any{"source_url": p.SourceURL, "table": "hist", "id_tisk": t}))
}

var lawRe = regexp.MustCompile(`(\d+)\s*(?:/\s*(\d{4}))?`)

func (c *Checker) lawNumber(s Structure, ctx Context) Verdict {
	t, why := c.print(s, ctx)
	if t == 0 {
		return c.unv(why)
	}
	n, pub := evidencepage.LawNumber(c.DB, t)
	if n == "" {
		return c.unv("not_published")
	}
	m := lawRe.FindStringSubmatch(s.Value)
	if m == nil {
		return c.unv("unsupported_value")
	}
	a := lawRe.FindStringSubmatch(n)
	ok := m[1] == a[1] && (m[2] == "" || a[2] == "" || m[2] == a[2])
	p, err := evidencepage.LoadPrint(c.DB, t)
	if err != nil {
		return c.unv("db_error")
	}
	label := map[bool]string{true: "supported", false: "refuted"}[ok]
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/print/%d", t), stanceOf(label), evidencepage.PrintSentence(p), printPageText(p), pub,
		map[string]any{"source_url": p.SourceURL, "table": "hist", "id_tisk": t}))
}

func personPageText(p evidencepage.Person) string {
	var b strings.Builder
	for _, m := range p.Regions {
		b.WriteString(evidencepage.RegionSentence(p.Name, m) + " ")
	}
	for _, m := range p.Clubs {
		b.WriteString(evidencepage.ClubMemberSentence(p.Name, m) + " ")
	}
	for _, m := range p.Functions {
		b.WriteString(evidencepage.FunctionSentence(p.Name, m) + " ")
	}
	return b.String()
}

func dateOf(s Structure, ctx Context) string {
	if s.Time.From != nil && len(*s.Time.From) == 10 {
		return *s.Time.From
	}
	return ctx.Date
}

func covers(m evidencepage.Membership, d string) bool {
	to := m.To
	if to == "" {
		to = "9999-12-31"
	}
	return m.From <= d && d <= to
}

func (c *Checker) function(s Structure, ctx Context) Verdict {
	osoba, why := c.person(s, ctx)
	if osoba == 0 {
		return c.unv(why)
	}
	p, err := evidencepage.LoadPerson(c.DB, osoba)
	if err != nil {
		return c.unv("db_error")
	}
	d := dateOf(s, ctx)
	organ := ""
	if s.Object.IDOrgan != 0 {
		c.DB.QueryRow(`SELECT nazev_organu_cz FROM psp.organy WHERE id_organ = ?`, s.Object.IDOrgan).Scan(&organ)
		organ = norm.Clean(organ)
	} else {
		organ = s.Object.Text
	}
	if organ == "" {
		return c.unv("ambiguous_reference")
	}
	if norm.Key(s.Value) == "" {
		return c.unv("unsupported_value") // a missing value never refutes
	}
	var match, other *evidencepage.Membership
	for i := range p.Functions {
		m := &p.Functions[i]
		if !covers(*m, d) || norm.Key(m.Organ) != norm.Key(organ) {
			continue
		}
		if functionMatches(s.Value, m.What) {
			match = m
		} else {
			other = m
		}
	}
	label, m := "", match
	switch {
	case match != nil:
		label = "supported"
	case other != nil:
		label, m = "refuted", other
	default:
		return c.unv("no_record")
	}
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/person/%d", osoba), stanceOf(label), evidencepage.FunctionSentence(p.Name, *m), personPageText(p), m.From,
		map[string]any{"source_url": p.SourceURL, "table": "zarazeni", "id_osoba": osoba}))
}

// functionMatches accepts the full function name or its leading words ("předseda" for
// "Předseda komise SKBA"); "místopředseda" never matches "předseda".
func functionMatches(claim, actual string) bool {
	cw, aw := norm.Words(claim), norm.Words(actual)
	if len(cw) == 0 || len(cw) > len(aw) {
		return false
	}
	for i := range cw {
		if functionWord(cw[i]) != functionWord(aw[i]) {
			return false
		}
	}
	return true
}

// functionWord folds gender and case of a function title word: "předsedkyní", "předsedou"
// and "předseda" give one key, "členkou" and "člen" another.
func functionWord(w string) string {
	for _, suf := range []string{"kyně", "kyní", "kyni", "kyňe"} {
		if strings.HasSuffix(w, suf) {
			w = strings.TrimSuffix(w, suf) + "a"
			break
		}
	}
	if strings.HasPrefix(w, "člen") {
		return "člen"
	}
	return czstem.Stem(w)
}

func (c *Checker) clubMembership(s Structure, ctx Context) Verdict {
	osoba, why := c.person(s, ctx)
	if osoba == 0 {
		return c.unv(why)
	}
	p, err := evidencepage.LoadPerson(c.DB, osoba)
	if err != nil {
		return c.unv("db_error")
	}
	d := dateOf(s, ctx)
	abbr := ""
	if s.Object.IDOrgan != 0 {
		abbr = evidencepage.ClubAbbr(c.DB, s.Object.IDOrgan)
	} else {
		org := orgFor(s, ctx)
		k, why := c.clubByText(s.Object.Text, org)
		if k == 0 {
			return c.unv(why)
		}
		abbr = evidencepage.ClubAbbr(c.DB, k)
	}
	var match, other *evidencepage.Membership
	for i := range p.Clubs {
		m := &p.Clubs[i]
		if !covers(*m, d) {
			continue
		}
		if m.What == abbr {
			match = m
		} else {
			other = m
		}
	}
	label, m := "", match
	switch {
	case match != nil:
		label = "supported"
	case other != nil:
		label, m = "refuted", other
	default:
		return c.unv("no_record")
	}
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/person/%d", osoba), stanceOf(label), evidencepage.ClubMemberSentence(p.Name, *m), personPageText(p), m.From,
		map[string]any{"source_url": p.SourceURL, "table": "zarazeni", "id_osoba": osoba}))
}

func (c *Checker) mpRegion(s Structure, ctx Context) Verdict {
	osoba, why := c.person(s, ctx)
	if osoba == 0 {
		return c.unv(why)
	}
	p, err := evidencepage.LoadPerson(c.DB, osoba)
	if err != nil {
		return c.unv("db_error")
	}
	obdobi := ctx.Obdobi
	if o := orgFor(s, ctx); o != 0 {
		obdobi = pspurl.PeriodByOrg[o]
	}
	if s.Object.IDOrg != 0 {
		obdobi = pspurl.PeriodByOrg[s.Object.IDOrg]
	}
	region := s.Value
	if norm.Key(region) == "" {
		region = s.Object.Text // struct outputs sometimes put the region into the object
	}
	if norm.Key(region) == "" {
		return c.unv("unsupported_value") // a missing value never refutes
	}
	for _, m := range p.Regions {
		if m.Organ != obdobi {
			continue
		}
		label := map[bool]string{true: "supported", false: "refuted"}[norm.Key(m.What) == norm.Key(region)]
		return c.verdict(label, "", c.ev(fmt.Sprintf("/d/person/%d", osoba), stanceOf(label), evidencepage.RegionSentence(p.Name, m), personPageText(p), "",
			map[string]any{"source_url": p.SourceURL, "table": "poslanec", "id_osoba": osoba}))
	}
	return c.unv("no_record")
}

func (c *Checker) attendance(s Structure, ctx Context) Verdict {
	// omluvy has no evidence page yet; the vote record decides only the refutation side
	return c.unv("unsupported_predicate")
}

func (c *Checker) spoke(s Structure, ctx Context) Verdict {
	osoba, why := c.person(s, ctx)
	if osoba == 0 {
		return c.unv(why)
	}
	q := `SELECT id FROM speech WHERE id_osoba = ? AND id_bod = ? ORDER BY id LIMIT 1`
	arg := s.Object.IDBod
	if arg == 0 && s.Object.Type == "agenda_item" && strings.TrimSpace(s.Object.Text) != "" {
		b, why := c.bodByText(s, ctx, osoba)
		if b == 0 {
			return c.unv(why)
		}
		arg = b
	}
	if arg == 0 {
		t, why := c.print(s, ctx)
		if t == 0 {
			return c.unv(why)
		}
		q, arg = `SELECT id FROM speech WHERE id_osoba = ? AND id_tisk = ? ORDER BY id LIMIT 1`, t
	}
	var id sql.NullInt64
	c.DB.QueryRow(q, osoba, arg).Scan(&id)
	if !id.Valid {
		return c.unv("no_record") // absence never refutes (plan 1, §9.4)
	}
	sp, err := evidencepage.LoadSpeech(c.DB, id.Int64)
	if err != nil {
		return c.unv("db_error")
	}
	label := "supported" // Check flips it for "did not speak"
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/speech/%d", id.Int64), stanceOf(label), evidencepage.SpeechHeader(sp),
		evidencepage.SpeechHeader(sp), sp.Date, map[string]any{"source_url": sp.SourceURL, "table": "speech", "speech_id": id.Int64}))
}

// bodByText finds an agenda item the person spoke to by its name, within the statement's
// period and meeting. The name may be cut short.
func (c *Checker) bodByText(s Structure, ctx Context, osoba int64) (int64, string) {
	want := norm.Key(s.Object.Text)
	if want == "" {
		return 0, "ambiguous_reference"
	}
	rows, err := c.DB.Query(`SELECT DISTINCT b.id_bod, coalesce(b.uplny_naz, ''), sc."schůze" FROM speech sp
		JOIN psp.bod_schuze b ON b.id_bod = sp.id_bod JOIN psp.schuze sc ON sc.id_schuze = b.id_schuze
		WHERE sp.id_osoba = ? AND sc.id_org = ?`, osoba, orgFor(s, ctx))
	if err != nil {
		return 0, "db_error"
	}
	defer rows.Close()
	hits := map[int64]bool{}
	for rows.Next() {
		var id int64
		var name string
		var schuze int
		rows.Scan(&id, &name, &schuze)
		if s.Object.Schuze != 0 && schuze != s.Object.Schuze {
			continue
		}
		have := norm.Key(name)
		if have == "" {
			continue
		}
		if have == want || strings.HasPrefix(have, want) || strings.HasPrefix(want, have) {
			hits[id] = true
		}
	}
	// items of one meeting may share a name (readings); a speech to any of them counts, and
	// spoke only ever supports
	var best int64
	for id := range hits {
		if best == 0 || id < best {
			best = id
		}
	}
	if best == 0 {
		return 0, "no_record" // absence never refutes
	}
	return best, ""
}

func (c *Checker) meetingStart(s Structure, ctx Context) Verdict {
	org, schuze := s.Object.IDOrg, s.Object.Schuze
	if org == 0 {
		org = orgFor(s, ctx)
	}
	if schuze == 0 && s.Object.Number != nil {
		schuze = *s.Object.Number
	}
	if schuze == 0 {
		return c.unv("ambiguous_reference")
	}
	m, err := evidencepage.LoadMeeting(c.DB, org, schuze)
	if err != nil {
		return c.unv("no_record")
	}
	claim := s.Value
	if strings.TrimSpace(claim) == "" && s.Time.From != nil {
		claim = *s.Time.From
	}
	ok, comparable := dateMatches(claim, m.Start)
	if f, t := s.Time.From, s.Time.To; f != nil && t != nil && *f != *t && (claim == *f || strings.TrimSpace(s.Value) == "") {
		// a period ("in September 2008"): the start must fall inside it
		ok, comparable = len(m.Start) >= 10 && m.Start[:10] >= *f && m.Start[:10] <= *t, true
	}
	if !comparable {
		return c.unv("unsupported_value")
	}
	label := map[bool]string{true: "supported", false: "refuted"}[ok]
	sentence := evidencepage.MeetingSentence(m)
	return c.verdict(label, "", c.ev(fmt.Sprintf("/d/meeting/%d/%d", org, schuze), stanceOf(label), sentence, sentence, m.Start,
		map[string]any{"source_url": m.SourceURL, "table": "schuze", "id_org": org, "schuze": schuze}))
}

// Atoi is a small helper for callers building structures.
func Atoi(s string) *int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	return &n
}
