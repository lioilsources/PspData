package main

import (
	"bufio"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pspdata/internal/evidencepage"
	"pspdata/internal/norm"
	"pspdata/internal/pspurl"
	"pspdata/internal/tab"
)

func init() {
	register("qa", "qa gen [--seed 38 --out DIR --n 500] | qa eval [--split test]: PSP-QA set and tab-v1 on gold structures (plan 1, §9)", runQA)
}

// QAItem is one line of statements.jsonl.
type QAItem struct {
	ID        string        `json:"id"`
	Type      string        `json:"type"`
	Split     string        `json:"split"`
	Truth     bool          `json:"truth"`
	Text      string        `json:"text"`
	Structure tab.Structure `json:"structure"`
	Context   qaContext     `json:"context"`
	Gold      qaGold        `json:"gold"`
}

type qaContext struct {
	Obdobi string `json:"obdobi"`
	Date   string `json:"date"`
}

type qaGold struct {
	Label string           `json:"label"`
	Rows  []map[string]any `json:"rows"`
	URL   string           `json:"url"`
}

func publicURL() string {
	return strings.TrimRight(envOr("PSP_PUBLIC_URL", "https://psp.example"), "/")
}

func runQA(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp qa gen|eval")
	}
	switch args[0] {
	case "gen":
		return qaGen(args[1:])
	case "eval":
		return qaEval(args[1:])
	case "natural":
		return qaNatural()
	case "bench":
		return qaBench(args[1:])
	}
	return fmt.Errorf("unknown qa subcommand %q", args[0])
}

func split(id string) string {
	h := sha256.Sum256([]byte(id))
	if h[0] < 51 { // 20 %
		return "dev"
	}
	return "test"
}

type gen struct {
	db    *sql.DB
	rng   *rand.Rand
	n     int
	items []QAItem
}

func (g *gen) add(typ string, truth bool, text string, s tab.Structure, ctx qaContext, rows []map[string]any, path string) {
	id := fmt.Sprintf("qa1-%s-%06d", typ, 1+countType(g.items, typ))
	label := "supported"
	if !truth {
		label = "refuted"
	}
	g.items = append(g.items, QAItem{ID: id, Type: typ, Split: split(id), Truth: truth, Text: text, Structure: s, Context: ctx,
		Gold: qaGold{Label: label, Rows: rows, URL: publicURL() + path}})
}

func countType(items []QAItem, typ string) int {
	n := 0
	for _, it := range items {
		if it.Type == typ {
			n++
		}
	}
	return n
}

// person returns the name and the Czech verb suffix ("" or "a").
func (g *gen) person(id int64) (string, string) {
	var p sql.NullString
	g.db.QueryRow(`SELECT pohlavi FROM psp.osoby WHERE id_osoba = ?`, id).Scan(&p)
	sfx := ""
	if p.String == "Ž" || p.String == "Z" {
		sfx = "a"
	}
	return evidencepage.PersonName(g.db, id), sfx
}

// periodAt returns the period label of a date (” before 1993).
func (g *gen) periodAt(d string) string {
	var org sql.NullInt64
	g.db.QueryRow(`SELECT id_organ FROM psp.organy WHERE id_organ BETWEEN 165 AND 174 AND substr(od_organ,7,4)||'-'||substr(od_organ,4,2)||'-'||substr(od_organ,1,2) <= ?
		ORDER BY id_organ DESC LIMIT 1`, d).Scan(&org)
	return pspurl.PeriodByOrg[int(org.Int64)]
}

func strp(s string) *string { return &s }
func intp(n int) *int       { return &n }

func shiftDate(d string, days int) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}

func (g *gen) shift() int {
	k := 3 + g.rng.Intn(58)
	if g.rng.Intn(2) == 0 {
		return -k
	}
	return k
}

func (g *gen) perm(n int) []int { return g.rng.Perm(n) }

// T1: individual votes, periods 173 and 174, the same count per club.
func (g *gen) t1() error {
	var clubs []int64
	rows, err := g.db.Query(`SELECT DISTINCT id_klub FROM psp.x_klub WHERE id_obdobi IN (173,174) ORDER BY id_klub`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k int64
		rows.Scan(&k)
		clubs = append(clubs, k)
	}
	rows.Close()
	type cand struct {
		hlas, poslanec, osoba, klub int64
		letter                      string
	}
	var pool []cand
	per := (2*g.n + len(clubs) - 1) / len(clubs)
	seed := g.rng.Int63n(1 << 30)
	for _, k := range clubs {
		rows, err := g.db.Query(`SELECT hp.id_hlasovani, hp.id_poslanec, p.id_osoba, hp.vysledek FROM psp.hl_poslanec hp
			JOIN psp.x_vote v ON v.id_hlasovani = hp.id_hlasovani JOIN psp.poslanec p ON p.id_poslanec = hp.id_poslanec
			JOIN psp.x_klub kl ON kl.id_osoba = p.id_osoba AND kl.id_klub = ? AND v.date BETWEEN kl.od AND kl.do
			WHERE v.id_organ IN (173,174) AND hp.vysledek IN ('A','B','N','C')
			ORDER BY (hp.id_hlasovani * 1000003 + hp.id_poslanec * 7919 + ?) % 1000000007 LIMIT ?`, k, seed, per)
		if err != nil {
			return err
		}
		for rows.Next() {
			c := cand{klub: k}
			rows.Scan(&c.hlas, &c.poslanec, &c.osoba, &c.letter)
			pool = append(pool, c)
		}
		rows.Close()
	}
	// interleave clubs, so truncation keeps the per-club balance
	byClub := map[int64][]cand{}
	for _, c := range pool {
		byClub[c.klub] = append(byClub[c.klub], c)
	}
	var mixed []cand
	for i := 0; len(mixed) < 2*g.n; i++ {
		added := false
		for _, k := range clubs {
			if i < len(byClub[k]) && len(mixed) < 2*g.n {
				mixed = append(mixed, byClub[k][i])
				added = true
			}
		}
		if !added {
			break
		}
	}
	word := map[string]string{"for": "pro", "against": "proti", "abstained": "zdržel%s se"}
	for i, c := range mixed {
		v, err := evidencepage.LoadVote(g.db, c.hlas)
		if err != nil {
			return err
		}
		val := map[string]string{"A": "for", "B": "against", "N": "against", "C": "abstained"}[c.letter]
		truth := i%2 == 0
		if !truth {
			switch val {
			case "for":
				val = []string{"against", "abstained"}[g.rng.Intn(2)]
			default:
				val = "for"
			}
		}
		name, sfx := g.person(c.osoba)
		w := word[val]
		if val == "abstained" {
			w = fmt.Sprintf(w, sfx)
		}
		noun := "Poslanec"
		if sfx == "a" {
			noun = "Poslankyně"
		}
		text := fmt.Sprintf("%s %s hlasoval%s %s v hlasování č. %d na %d. schůzi %s.", noun, name, sfx, evidencepage.CzDate(v.Date), v.Cislo, v.Schuze, w)
		if val == "abstained" {
			text = fmt.Sprintf("%s %s se %s v hlasování č. %d na %d. schůzi zdržel%s hlasování.", noun, name, evidencepage.CzDate(v.Date), v.Cislo, v.Schuze, sfx)
		}
		s := tab.Structure{Predicate: "person_vote", Subject: tab.Subject{Type: "person", Text: name, IDOsoba: c.osoba},
			Object: tab.Object{Type: "vote", IDHlasovani: c.hlas}, Value: val, Time: tab.Time{From: strp(v.Date)}}
		g.add("T1", truth, text, s, qaContext{pspurl.PeriodByOrg[orgOfVote(g.db, c.hlas)], v.Date},
			[]map[string]any{{"table": "hl_poslanec", "id_poslanec": c.poslanec, "id_hlasovani": c.hlas}}, fmt.Sprintf("/d/vote/%d", c.hlas))
	}
	return nil
}

func orgOfVote(db *sql.DB, id int64) int {
	var o int
	db.QueryRow(`SELECT id_organ FROM psp.x_vote WHERE id_hlasovani = ?`, id).Scan(&o)
	return o
}

// T2: vote results, periods 173 and 174.
func (g *gen) t2() error {
	seed := g.rng.Int63n(1 << 30)
	rows, err := g.db.Query(`SELECT id_hlasovani FROM psp.x_vote WHERE id_organ IN (173,174) AND vysledek IN ('A','R')
		ORDER BY (id_hlasovani * 1000003 + ?) % 1000000007 LIMIT ?`, seed, 2*g.n)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for i, id := range ids {
		v, err := evidencepage.LoadVote(g.db, id)
		if err != nil {
			return err
		}
		passed, count := v.Result == "A", v.For
		truth := i%2 == 0
		if !truth {
			if g.rng.Intn(2) == 0 {
				passed = !passed
			} else {
				d := 1 + g.rng.Intn(15)
				if count-d < 0 || g.rng.Intn(2) == 0 {
					count += d
				} else {
					count -= d
				}
			}
		}
		res, val := "zamítnut", "rejected"
		if passed {
			res, val = "přijat", "passed"
		}
		text := fmt.Sprintf("V hlasování č. %d na %d. schůzi dne %s byl návrh „%s“ %s; pro hlasovalo %d poslanců.",
			v.Cislo, v.Schuze, evidencepage.CzDate(v.Date), strings.TrimRight(v.Title, ". "), res, count)
		s := tab.Structure{Predicate: "vote_result", Subject: tab.Subject{Type: "chamber"}, Object: tab.Object{Type: "vote", IDHlasovani: id},
			Value: val, Count: intp(count), Time: tab.Time{From: strp(v.Date)}}
		g.add("T2", truth, text, s, qaContext{pspurl.PeriodByOrg[orgOfVote(g.db, id)], v.Date},
			[]map[string]any{{"table": "hl_hlasovani", "id_hlasovani": id}}, fmt.Sprintf("/d/vote/%d", id))
	}
	return nil
}

func mid(from, to string) string {
	a, err1 := time.Parse("2006-01-02", from)
	if err1 != nil {
		return from
	}
	b, err2 := time.Parse("2006-01-02", to)
	if err2 != nil || to >= "9999" {
		return a.AddDate(0, 0, 30).Format("2006-01-02")
	}
	return a.Add(b.Sub(a) / 2).Format("2006-01-02")
}

// T3: function holders; false = another function in the same organ held at that date.
func (g *gen) t3() error {
	type row struct {
		osoba, organ   int64
		funkce, organN string
		from, to       string
	}
	rows, err := g.db.Query(`SELECT z.id_osoba, f.id_organ, f.nazev_funkce_cz, o.nazev_organu_cz, substr(z.od_o,1,10), coalesce(substr(z.do_o,1,10),'9999-12-31')
		FROM psp.zarazeni z JOIN psp.funkce f ON f.id_funkce = z.id_of JOIN psp.typ_funkce t ON t.id_typ_funkce = f.id_typ_funkce
		JOIN psp.organy o ON o.id_organ = f.id_organ
		WHERE z.cl_funkce = 1 AND t.typ_funkce_obecny IN (1,2) AND z.od_o IS NOT NULL ORDER BY z.id_osoba, f.id_funkce, z.od_o`)
	if err != nil {
		return err
	}
	var all []row
	for rows.Next() {
		var r row
		rows.Scan(&r.osoba, &r.organ, &r.funkce, &r.organN, &r.from, &r.to)
		r.funkce, r.organN = norm.Clean(r.funkce), norm.Clean(r.organN)
		all = append(all, r)
	}
	rows.Close()
	// other function names per organ
	names := map[int64]map[string]bool{}
	for _, r := range all {
		if names[r.organ] == nil {
			names[r.organ] = map[string]bool{}
		}
		names[r.organ][r.funkce] = true
	}
	nT, nF := 0, 0
	for _, i := range g.perm(len(all)) {
		r := all[i]
		d := mid(r.from, r.to)
		name, sfx := g.person(r.osoba)
		truth := nT <= nF
		claim := r.funkce
		if !truth {
			var others []string
			for n := range names[r.organ] {
				if norm.Key(n) != norm.Key(r.funkce) {
					others = append(others, n)
				}
			}
			if len(others) == 0 {
				continue
			}
			sort.Strings(others)
			claim = others[g.rng.Intn(len(others))]
		}
		if (truth && nT >= g.n) || (!truth && nF >= g.n) {
			if nT >= g.n && nF >= g.n {
				break
			}
			continue
		}
		// skip people with two functions in the organ at that date (the claim could be true)
		p, err := evidencepage.LoadPerson(g.db, r.osoba)
		if err != nil {
			continue
		}
		amb := false
		for _, m := range p.Functions {
			if m.Organ == r.organN && m.From <= d && (m.To == "" || d <= m.To) && m.What != r.funkce {
				amb = true
			}
		}
		if amb {
			continue
		}
		text := fmt.Sprintf("%s byl%s ke dni %s ve funkci %s v orgánu %s.", name, sfx, evidencepage.CzDate(d), strings.ToLower(claim), r.organN)
		s := tab.Structure{Predicate: "function", Subject: tab.Subject{Type: "person", Text: name, IDOsoba: r.osoba},
			Object: tab.Object{Type: "body", Text: r.organN, IDOrgan: r.organ}, Value: claim, Time: tab.Time{From: strp(d)}}
		g.add("T3", truth, text, s, qaContext{g.periodAt(d), d}, []map[string]any{{"table": "zarazeni", "id_osoba": r.osoba, "id_organ": r.organ}}, fmt.Sprintf("/d/person/%d", r.osoba))
		if truth {
			nT++
		} else {
			nF++
		}
	}
	return nil
}

// T4: club membership; false = another club of the same period.
func (g *gen) t4() error {
	type row struct {
		osoba, klub, obd int64
		from, to         string
	}
	rows, err := g.db.Query(`SELECT id_osoba, id_klub, id_obdobi, od, do FROM psp.x_klub ORDER BY id_osoba, od, id_klub`)
	if err != nil {
		return err
	}
	var all []row
	clubs := map[int64][]int64{}
	seen := map[[2]int64]bool{}
	for rows.Next() {
		var r row
		rows.Scan(&r.osoba, &r.klub, &r.obd, &r.from, &r.to)
		all = append(all, r)
		if !seen[[2]int64{r.obd, r.klub}] {
			seen[[2]int64{r.obd, r.klub}] = true
			clubs[r.obd] = append(clubs[r.obd], r.klub)
		}
	}
	rows.Close()
	order := g.perm(len(all))
	for k, i := range order {
		if k >= 2*g.n {
			break
		}
		r := all[i]
		d := mid(r.from, r.to)
		truth := k%2 == 0
		claim := r.klub
		if !truth {
			var others []int64
			for _, c := range clubs[r.obd] {
				if evidencepage.ClubAbbr(g.db, c) != evidencepage.ClubAbbr(g.db, r.klub) {
					others = append(others, c)
				}
			}
			claim = others[g.rng.Intn(len(others))]
		}
		name, sfx := g.person(r.osoba)
		abbr := evidencepage.ClubAbbr(g.db, claim)
		text := fmt.Sprintf("%s byl%s ke dni %s členem poslaneckého klubu %s.", name, sfx, evidencepage.CzDate(d), abbr)
		if sfx == "a" {
			text = fmt.Sprintf("%s byla ke dni %s členkou poslaneckého klubu %s.", name, evidencepage.CzDate(d), abbr)
		}
		s := tab.Structure{Predicate: "club_membership", Subject: tab.Subject{Type: "person", Text: name, IDOsoba: r.osoba},
			Object: tab.Object{Type: "body", Text: abbr, IDOrgan: claim}, Value: "member", Time: tab.Time{From: strp(d)}}
		g.add("T4", truth, text, s, qaContext{pspurl.PeriodByOrg[int(r.obd)], d}, []map[string]any{{"table": "zarazeni", "id_osoba": r.osoba, "id_organ": r.klub}}, fmt.Sprintf("/d/person/%d", r.osoba))
	}
	return nil
}

// T5: print submitted on a date; false = shifted date.
func (g *gen) t5() error {
	rows, err := g.db.Query(`SELECT id_tisk FROM psp.tisky WHERE predlozeno IS NOT NULL AND predlozeno <> '' ORDER BY id_tisk`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	k := 0
	for _, i := range g.perm(len(ids)) {
		if k >= 2*g.n {
			break
		}
		p, err := evidencepage.LoadPrint(g.db, ids[i])
		if err != nil || p.Submitted == "" || p.Obdobi == "" {
			continue
		}
		truth := k%2 == 0
		d := p.Submitted
		if !truth {
			d = shiftDate(d, g.shift())
		}
		text := fmt.Sprintf("Sněmovní tisk č. %d (%s) „%s“ byl předložen %s.", p.CT, p.Obdobi, strings.TrimRight(p.Title, ". "), evidencepage.CzDate(d))
		if p.Author != "" {
			text = fmt.Sprintf("Sněmovní tisk č. %d (%s) „%s“ předložil navrhovatel %s dne %s.", p.CT, p.Obdobi, strings.TrimRight(p.Title, ". "), p.Author, evidencepage.CzDate(d))
		}
		s := tab.Structure{Predicate: "print_submitted", Subject: tab.Subject{Type: "other", Text: p.Author},
			Object: tab.Object{Type: "print", IDTisk: ids[i], Number: intp(p.CT)}, Value: d, Time: tab.Time{From: strp(d)}}
		g.add("T5", truth, text, s, qaContext{p.Obdobi, d}, []map[string]any{{"table": "tisky", "id_tisk": ids[i]}}, fmt.Sprintf("/d/print/%d", ids[i]))
		k++
	}
	return nil
}

// T6: law number; false = another number.
func (g *gen) t6() error {
	rows, err := g.db.Query(`SELECT DISTINCT id_tisk FROM psp.hist WHERE zaver_sb_cislo IS NOT NULL AND zaver_sb_cislo <> 0 AND zaver_publik IS NOT NULL ORDER BY id_tisk`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	k := 0
	for _, i := range g.perm(len(ids)) {
		if k >= 2*g.n {
			break
		}
		num, _ := evidencepage.LawNumber(g.db, ids[i])
		p, err := evidencepage.LoadPrint(g.db, ids[i])
		if num == "" || err != nil || !strings.Contains(num, "/") {
			continue
		}
		var n, y int
		fmt.Sscanf(num, "%d/%d", &n, &y)
		truth := k%2 == 0
		if !truth {
			d := 1 + g.rng.Intn(50)
			if n-d < 1 || g.rng.Intn(2) == 0 {
				n += d
			} else {
				n -= d
			}
		}
		val := fmt.Sprintf("%d/%d", n, y)
		text := fmt.Sprintf("Zákon ze sněmovního tisku č. %d (%s) byl vyhlášen ve Sbírce zákonů pod číslem %s Sb.", p.CT, p.Obdobi, val)
		s := tab.Structure{Predicate: "law_number", Subject: tab.Subject{Type: "other"}, Object: tab.Object{Type: "print", IDTisk: ids[i], Number: intp(p.CT)}, Value: val}
		g.add("T6", truth, text, s, qaContext{p.Obdobi, ""}, []map[string]any{{"table": "hist", "id_tisk": ids[i]}}, fmt.Sprintf("/d/print/%d", ids[i]))
		k++
	}
	return nil
}

// T7: electoral region; false = another region of the same period.
func (g *gen) t7() error {
	type row struct {
		osoba int64
		obd   int
		kraj  string
	}
	rows, err := g.db.Query(`SELECT p.id_osoba, p.id_obdobi, o.nazev_organu_cz FROM psp.poslanec p JOIN psp.organy o ON o.id_organ = p.id_kraj ORDER BY p.id_poslanec`)
	if err != nil {
		return err
	}
	var all []row
	regions := map[int][]string{}
	seen := map[string]bool{}
	for rows.Next() {
		var r row
		rows.Scan(&r.osoba, &r.obd, &r.kraj)
		r.kraj = norm.Clean(r.kraj)
		all = append(all, r)
		if k := fmt.Sprint(r.obd, r.kraj); !seen[k] {
			seen[k] = true
			regions[r.obd] = append(regions[r.obd], r.kraj)
		}
	}
	rows.Close()
	k := 0
	for _, i := range g.perm(len(all)) {
		if k >= 2*g.n {
			break
		}
		r := all[i]
		if pspurl.PeriodByOrg[r.obd] == "" || len(regions[r.obd]) < 2 {
			continue
		}
		// skip people elected twice in one period (other region rows)
		var n int
		g.db.QueryRow(`SELECT count(*) FROM psp.poslanec WHERE id_osoba = ? AND id_obdobi = ?`, r.osoba, r.obd).Scan(&n)
		if n != 1 {
			continue
		}
		truth := k%2 == 0
		claim := r.kraj
		if !truth {
			for claim == r.kraj {
				claim = regions[r.obd][g.rng.Intn(len(regions[r.obd]))]
			}
		}
		name, sfx := g.person(r.osoba)
		obd := pspurl.PeriodByOrg[r.obd]
		text := fmt.Sprintf("%s byl%s ve volebním období %s zvolen%s ve volebním kraji %s.", name, sfx, obd, sfx, claim)
		s := tab.Structure{Predicate: "mp_region", Subject: tab.Subject{Type: "person", Text: name, IDOsoba: r.osoba},
			Object: tab.Object{Type: "body", IDOrg: r.obd}, Value: claim}
		g.add("T7", truth, text, s, qaContext{obd, ""}, []map[string]any{{"table": "poslanec", "id_osoba": r.osoba, "id_obdobi": r.obd}}, fmt.Sprintf("/d/person/%d", r.osoba))
		k++
	}
	return nil
}

// T8: spoke on an agenda item (true only), from parsed speeches.
func (g *gen) t8() error {
	rows, err := g.db.Query(`SELECT DISTINCT id_osoba, id_bod FROM speech WHERE id_osoba IS NOT NULL AND id_bod IS NOT NULL AND role <> 'chair' ORDER BY id_osoba, id_bod`)
	if err != nil {
		return err
	}
	var all [][2]int64
	for rows.Next() {
		var a [2]int64
		rows.Scan(&a[0], &a[1])
		all = append(all, a)
	}
	rows.Close()
	k := 0
	for _, i := range g.perm(len(all)) {
		if k >= g.n {
			break
		}
		osoba, bod := all[i][0], all[i][1]
		var naz sql.NullString
		var schuze, org int
		g.db.QueryRow(`SELECT b.uplny_naz, x.schuze, x.id_org FROM psp.bod_schuze b JOIN psp.x_bod x USING(id_bod) WHERE b.id_bod = ? AND b.pozvanka IS NULL`, bod).Scan(&naz, &schuze, &org)
		if !naz.Valid || naz.String == "" {
			continue
		}
		var sid int64
		g.db.QueryRow(`SELECT id FROM speech WHERE id_osoba = ? AND id_bod = ? ORDER BY id LIMIT 1`, osoba, bod).Scan(&sid)
		name, sfx := g.person(osoba)
		text := fmt.Sprintf("%s vystoupil%s na %d. schůzi (%s) k bodu „%s“.", name, sfx, schuze, pspurl.PeriodByOrg[org], strings.TrimRight(norm.Clean(naz.String), ". "))
		s := tab.Structure{Predicate: "spoke", Subject: tab.Subject{Type: "person", Text: name, IDOsoba: osoba}, Object: tab.Object{Type: "agenda_item", IDBod: bod}, Value: "yes"}
		g.add("T8", true, text, s, qaContext{pspurl.PeriodByOrg[org], ""}, []map[string]any{{"table": "speech", "speech_id": sid}}, fmt.Sprintf("/d/speech/%d", sid))
		k++
	}
	return nil
}

// T9: meeting start; false = shifted date.
func (g *gen) t9() error {
	rows, err := g.db.Query(`SELECT id_org, "schůze" FROM psp.schuze WHERE pozvanka IS NULL AND od_schuze IS NOT NULL AND id_org BETWEEN 165 AND 174 ORDER BY id_org, "schůze"`)
	if err != nil {
		return err
	}
	var all [][2]int
	for rows.Next() {
		var a [2]int
		rows.Scan(&a[0], &a[1])
		all = append(all, a)
	}
	rows.Close()
	k := 0
	for _, i := range g.perm(len(all)) {
		if k >= 2*g.n {
			break
		}
		m, err := evidencepage.LoadMeeting(g.db, all[i][0], all[i][1])
		if err != nil || m.Start == "" {
			continue
		}
		truth := k%2 == 0
		d := m.Start
		if !truth {
			d = shiftDate(d, g.shift())
		}
		text := fmt.Sprintf("%d. schůze Poslanecké sněmovny (%s) začala %s.", m.Schuze, m.Obdobi, evidencepage.CzDate(d))
		s := tab.Structure{Predicate: "meeting_start", Subject: tab.Subject{Type: "chamber"}, Object: tab.Object{Type: "agenda_item", IDOrg: all[i][0], Schuze: all[i][1]}, Value: d}
		g.add("T9", truth, text, s, qaContext{m.Obdobi, d}, []map[string]any{{"table": "schuze", "id_org": all[i][0], "schuze": all[i][1]}},
			fmt.Sprintf("/d/meeting/%d/%d", all[i][0], all[i][1]))
		k++
	}
	return nil
}

func qaGen(args []string) error {
	fs := flag.NewFlagSet("qa gen", flag.ContinueOnError)
	seed := fs.Int64("seed", 38, "seed")
	out := fs.String("out", "", "output directory (default $PSP_DATA/qa/psp-qa-v1)")
	n := fs.Int("n", 500, "items per type and truth value")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		*out = P("qa", "psp-qa-v1")
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	g := &gen{db: db, rng: rand.New(rand.NewSource(*seed)), n: *n}
	steps := []struct {
		name string
		f    func() error
	}{{"T1", g.t1}, {"T2", g.t2}, {"T3", g.t3}, {"T4", g.t4}, {"T5", g.t5}, {"T6", g.t6}, {"T7", g.t7}, {"T8", g.t8}, {"T9", g.t9}}
	for _, s := range steps {
		before := len(g.items)
		if err := s.f(); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		slog.Info("qa gen", "type", s.name, "items", len(g.items)-before)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, it := range g.items {
		j, _ := json.Marshal(it)
		b.Write(j)
		b.WriteByte('\n')
	}
	files := map[string]string{"statements.jsonl": b.String(), "README.md": qaReadme(len(g.items), *seed)}
	var sums []string
	for _, name := range []string{"README.md", "statements.jsonl"} {
		if err := os.WriteFile(filepath.Join(*out, name), []byte(files[name]), 0o644); err != nil {
			return err
		}
		h := sha256.Sum256([]byte(files[name]))
		sums = append(sums, hex.EncodeToString(h[:])+"  "+name)
	}
	if err := os.WriteFile(filepath.Join(*out, "SHA256SUMS"), []byte(strings.Join(sums, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("%d items → %s\n%s\n", len(g.items), *out, strings.Join(sums, "\n"))
	return nil
}

func qaReadme(n int, seed int64) string {
	return fmt.Sprintf(`# PSP-QA v1

Sada %d výroků o dění v Poslanecké sněmovně PČR, pravdivých a záměrně pozměněných, každý se zlatým
důkazem (řádky otevřených dat PSP a odkaz na stránku důkazu). Slouží k ověření ověřovačů faktů.

- Typy T1–T9: hlas poslance, výsledek hlasování, funkce, členství v klubu, předložení tisku,
  číslo ve Sbírce, volební kraj, vystoupení k bodu (jen pravdivé), začátek schůze.
- Pole: id, type, split (dev 20 %% / test 80 %% podle hashe ID), truth, text, structure (pro tab-v1),
  context, gold (label, rows, url).
- Generováno příkazem psp qa gen --seed %d; stejný seed nad stejnými daty dá bajtově stejné soubory.

Zdroj: Poslanecká sněmovna PČR, otevřená data psp.cz. Data jsou volně užitelná s uvedením zdroje.
Sada sama je pod licencí CC BY 4.0.
`, n, seed)
}

// qaEval runs tab-v1 on the gold structures (no LLM) → recon/uc38_eval.json.
func qaEval(args []string) error {
	fs := flag.NewFlagSet("qa eval", flag.ContinueOnError)
	in := fs.String("in", "", "statements.jsonl (default $PSP_DATA/qa/psp-qa-v1/statements.jsonl)")
	splitName := fs.String("split", "test", "dev|test|all")
	useLLM := fs.Bool("llm", false, "use LLM structures (qa/psp-qa-v1/struct_*llm.json) instead of gold ones: the full chain")
	promptFlag := fs.String("prompt", structPrompt, "with --llm: struct prompt version whose outputs are evaluated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" {
		*in = P("qa", "psp-qa-v1", "statements.jsonl")
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()
	u, _ := url.Parse(publicURL())
	c := &tab.Checker{DB: db, BaseURL: publicURL(), Site: u.Host, Retrieved: envOr("PSP_PROCESSED", "")}
	var llmS map[string]tab.Structure
	if *useLLM {
		set := ""
		if strings.Contains(filepath.Base(*in), "natural") {
			set = "natural"
		}
		if llmS, err = qaLLMStructures(set, *promptFlag); err != nil {
			return err
		}
	}
	type acc struct{ N, OK, FalseRefuted, Flipped, Unverifiable, InvalidEvidence int }
	per := map[string]*acc{}
	reasons := map[string]int{}
	var fails []map[string]any
	failsPer := map[string]int{} // a few failures of every type
	total := &acc{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	t0 := time.Now()
	for sc.Scan() {
		var it QAItem
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			return err
		}
		if *splitName != "all" && it.Split != *splitName {
			continue
		}
		s := it.Structure
		if *useLLM {
			ls, ok := llmS[it.ID]
			if !ok {
				continue
			}
			s = ls
		}
		v := c.Check(s, tab.Context{Obdobi: it.Context.Obdobi, Date: it.Context.Date})
		a := per[it.Type]
		if a == nil {
			a = &acc{}
			per[it.Type] = a
		}
		for _, x := range []*acc{a, total} {
			x.N++
			switch {
			case v.Label == it.Gold.Label:
				x.OK++
			case v.Label == "refuted" && it.Truth:
				x.FalseRefuted++
			case v.Label == "supported" && !it.Truth:
				x.Flipped++
			default:
				x.Unverifiable++
			}
		}
		if v.Label == "unverifiable" {
			reasons[it.Type+":"+v.Reason]++
			if v.Reason == "invalid_evidence" {
				total.InvalidEvidence++
			}
		}
		if v.Label != it.Gold.Label && failsPer[it.Type] < 6 {
			failsPer[it.Type]++
			fails = append(fails, map[string]any{"id": it.ID, "text": it.Text, "gold": it.Gold.Label, "got": v.Label, "reason": v.Reason})
		}
	}
	out := map[string]any{"split": *splitName, "llm": *useLLM, "prompt": map[bool]string{true: *promptFlag, false: ""}[*useLLM], "total": total, "accuracy": round2(float64(total.OK) / float64(max(1, total.N))),
		"by_type": per, "unverifiable_reasons": reasons, "failures": fails, "seconds": round2(time.Since(t0).Seconds()),
		"gates": map[string]any{"accuracy_ge_0.99": float64(total.OK)/float64(max(1, total.N)) >= 0.99, "false_refuted_0": total.FalseRefuted == 0,
			"invalid_evidence_0": total.InvalidEvidence == 0}}
	name := "uc38_eval.json"
	if *useLLM {
		name = "uc38_eval_chain.json"
		g := out["gates"].(map[string]any)
		acc := float64(total.OK) / float64(max(1, total.N))
		g["chain_accuracy_ge_0.90"] = acc >= 0.90
		g["chain_false_refuted_le_0.5pct"] = float64(total.FalseRefuted) <= 0.005*float64(total.N)
		name = "uc38_eval_chain"
		if strings.Contains(filepath.Base(*in), "natural") {
			name += "_natural"
		}
		if v := strings.TrimPrefix(*promptFlag, "struct-"); v != "v1" {
			name += "_" + v
		}
		name += ".json"
	}
	if err := writeJSON(P("recon", name), out); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(map[string]any{"total": total, "accuracy": out["accuracy"], "by_type": per, "reasons": reasons, "gates": out["gates"]}, "", " ")
	fmt.Println(string(b))
	return nil
}

// qaNatural writes statements_natural.jsonl from paraphrase-v1 outputs (same IDs and gold).
func qaNatural() error {
	dir := P("qa", "psp-qa-v1")
	var raw map[string]json.RawMessage
	if err := readJSON(filepath.Join(dir, "paraphrase_llm.json"), &raw); err != nil {
		return err
	}
	items, err := readQA(filepath.Join(dir, "statements.jsonl"))
	if err != nil {
		return err
	}
	var b strings.Builder
	n, missing := 0, 0
	for _, it := range items {
		var p struct {
			Text string `json:"text"`
		}
		if r, ok := raw[it.ID]; !ok || json.Unmarshal(r, &p) != nil || strings.TrimSpace(p.Text) == "" {
			missing++
			continue
		}
		it.Text = strings.TrimSpace(p.Text)
		j, _ := json.Marshal(it)
		b.Write(j)
		b.WriteByte('\n')
		n++
	}
	fmt.Printf("%d natural items, %d without a paraphrase\n", n, missing)
	return os.WriteFile(filepath.Join(dir, "statements_natural.jsonl"), []byte(b.String()), 0o644)
}
