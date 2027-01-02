package evidencepage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"pspdata/internal/norm"
	"pspdata/internal/pspurl"
)

// The loaders read an app.sqlite connection with the mirror attached as "psp".

// ISODate turns "12.09.2023" or "2023-09-12 14" into "2023-09-12"; "" when unknown.
func ISODate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' {
		return s[:10]
	}
	if t, err := time.Parse("02.01.2006", firstN(s, 10)); err == nil {
		return t.Format("2006-01-02")
	}
	return ""
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// PersonName returns "Jméno Příjmení" from osoby.
func PersonName(db *sql.DB, idOsoba int64) string {
	var j, p sql.NullString
	db.QueryRow(`SELECT jmeno, prijmeni FROM psp.osoby WHERE id_osoba = ?`, idOsoba).Scan(&j, &p)
	return strings.TrimSpace(j.String + " " + p.String)
}

// ClubAbbr returns the club abbreviation; "nezařazení" for 0.
func ClubAbbr(db *sql.DB, idKlub int64) string {
	if idKlub == 0 {
		return "nezařazení"
	}
	var z sql.NullString
	db.QueryRow(`SELECT zkratka FROM psp.organy WHERE id_organ = ?`, idKlub).Scan(&z)
	return z.String
}

// LoadVote reads one vote with club tallies and the named list.
func LoadVote(db *sql.DB, id int64) (Vote, error) {
	v := Vote{IDHlasovani: int(id), SourceURL: pspurl.Vote(int(id))}
	var org int
	if err := db.QueryRow(`SELECT id_organ, schuze, cislo, date, time, vysledek, pro, proti, zdrzel, nehlasoval, prihlaseno, kvorum, coalesce(nazev_dlouhy,'')
		FROM psp.x_vote WHERE id_hlasovani = ?`, id).Scan(&org, &v.Schuze, &v.Cislo, &v.Date, &v.Time, &v.Result, &v.For, &v.Against, &v.Abstained,
		&v.NotVoted, &v.Present, &v.Quorum, &v.Title); err != nil {
		return v, fmt.Errorf("vote %d: %w", id, err)
	}
	v.Title = norm.Clean(v.Title)
	rows, err := db.Query(`SELECT id_klub, for_n, against_n, abstained_n, not_voted_n, absent_n FROM psp.x_club_vote WHERE id_hlasovani = ? ORDER BY id_klub`, id)
	if err != nil {
		return v, err
	}
	var klubs []int64 // resolved after the cursor closes: app.sqlite has one connection
	for rows.Next() {
		var k int64
		var c ClubTally
		rows.Scan(&k, &c.For, &c.Against, &c.Abstained, &c.NotVoted, &c.Absent)
		klubs = append(klubs, k)
		v.Clubs = append(v.Clubs, c)
	}
	rows.Close()
	for i, k := range klubs {
		v.Clubs[i].Club = ClubAbbr(db, k)
	}
	rows, err = db.Query(`SELECT p.id_osoba, hp.vysledek, coalesce(k.id_klub, 0) FROM psp.hl_poslanec hp JOIN psp.poslanec p ON p.id_poslanec = hp.id_poslanec
		LEFT JOIN psp.x_klub k ON k.id_osoba = p.id_osoba AND k.id_obdobi = ? AND ? BETWEEN k.od AND k.do
		JOIN psp.osoby o ON o.id_osoba = p.id_osoba
		WHERE hp.id_hlasovani = ? ORDER BY o.prijmeni, o.jmeno, p.id_osoba`, org, v.Date, id)
	if err != nil {
		return v, err
	}
	type nv struct {
		osoba, klub int64
		vote        string
	}
	var list []nv
	for rows.Next() {
		var n nv
		rows.Scan(&n.osoba, &n.vote, &n.klub)
		list = append(list, n)
	}
	rows.Close()
	for _, n := range list {
		v.Names = append(v.Names, NamedVote{Name: PersonName(db, n.osoba), Club: ClubAbbr(db, n.klub), Vote: n.vote})
	}
	return v, nil
}

// LawNumber returns "242/2022 Sb." for a print, "" when not published.
func LawNumber(db *sql.DB, idTisk int64) (number string, published string) {
	var c sql.NullInt64
	var pub sql.NullString
	db.QueryRow(`SELECT zaver_sb_cislo, zaver_publik FROM psp.hist WHERE id_tisk = ? AND zaver_sb_cislo IS NOT NULL AND zaver_sb_cislo <> 0
		ORDER BY datum DESC LIMIT 1`, idTisk).Scan(&c, &pub)
	if !c.Valid {
		return "", ""
	}
	d := ISODate(pub.String)
	if d == "" {
		return fmt.Sprintf("%d Sb.", c.Int64), ""
	}
	return fmt.Sprintf("%d/%s Sb.", c.Int64, d[:4]), d
}

// LoadPrint reads a print with its history.
func LoadPrint(db *sql.DB, idTisk int64) (Print, error) {
	p := Print{IDTisk: int(idTisk)}
	var org int
	var cisloZa sql.NullInt64
	var autor, nazev, predl sql.NullString
	if err := db.QueryRow(`SELECT id_org_obd, ct, cislo_za, navrhovatel, nazev_tisku, predlozeno FROM psp.tisky WHERE id_tisk = ?`, idTisk).
		Scan(&org, &p.CT, &cisloZa, &autor, &nazev, &predl); err != nil {
		return p, fmt.Errorf("print %d: %w", idTisk, err)
	}
	p.Obdobi = pspurl.PeriodByOrg[org]
	p.Title, p.Author, p.Submitted = norm.Clean(nazev.String), norm.Clean(autor.String), ISODate(predl.String)
	p.SourceURL = pspurl.Print(p.Obdobi, p.CT, int(cisloZa.Int64))
	p.LawNumber, _ = LawNumber(db, idTisk)
	rows, err := db.Query(`SELECT substr(h.datum,1,10), coalesce(a.popis_akce, '') FROM psp.hist h LEFT JOIN psp.prechody pr ON pr.id_prechod = h.id_prechod
		LEFT JOIN psp.typ_akce a ON a.id_akce = pr.id_akce WHERE h.id_tisk = ? AND h.datum IS NOT NULL AND h.datum NOT LIKE '3021%' ORDER BY h.datum, h.id_hist`, idTisk)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var s PrintStep
		rows.Scan(&s.Date, &s.Text)
		s.Text = norm.Clean(s.Text)
		if s.Text != "" {
			p.Steps = append(p.Steps, s)
		}
	}
	rows.Close()
	var fv sql.NullInt64
	db.QueryRow(`SELECT id_hlasovani FROM psp.x_final_vote WHERE id_tisk = ?`, idTisk).Scan(&fv)
	if fv.Valid {
		if v, err := LoadVote(db, fv.Int64); err == nil {
			p.FinalVoteSentence = VoteSentence(v)
			p.FinalVoteURL = fmt.Sprintf("/d/vote/%d", fv.Int64)
		}
	}
	return p, nil
}

// LoadPerson reads regions, clubs and functions of a person.
func LoadPerson(db *sql.DB, idOsoba int64) (Person, error) {
	p := Person{IDOsoba: idOsoba, Name: PersonName(db, idOsoba), SourceURL: pspurl.Person(int(idOsoba))}
	if p.Name == "" {
		return p, fmt.Errorf("person %d: %w", idOsoba, sql.ErrNoRows)
	}
	rows, err := db.Query(`SELECT p.id_obdobi, coalesce(o.nazev_organu_cz,'') FROM psp.poslanec p LEFT JOIN psp.organy o ON o.id_organ = p.id_kraj
		WHERE p.id_osoba = ? ORDER BY p.id_obdobi`, idOsoba)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var org int
		var kraj string
		rows.Scan(&org, &kraj)
		if kraj != "" {
			p.Regions = append(p.Regions, Membership{What: kraj, Organ: pspurl.PeriodByOrg[org]})
		}
	}
	rows.Close()
	rows, err = db.Query(`SELECT o.zkratka, k.od, k.do FROM psp.x_klub k JOIN psp.organy o ON o.id_organ = k.id_klub WHERE k.id_osoba = ? ORDER BY k.od`, idOsoba)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var m Membership
		rows.Scan(&m.What, &m.From, &m.To)
		p.Clubs = append(p.Clubs, m)
	}
	rows.Close()
	rows, err = db.Query(`SELECT f.nazev_funkce_cz, o.nazev_organu_cz, substr(z.od_o,1,10), coalesce(substr(z.do_o,1,10),'')
		FROM psp.zarazeni z JOIN psp.funkce f ON f.id_funkce = z.id_of JOIN psp.organy o ON o.id_organ = f.id_organ
		WHERE z.id_osoba = ? AND z.cl_funkce = 1 ORDER BY z.od_o, f.id_funkce`, idOsoba)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var m Membership
		rows.Scan(&m.What, &m.Organ, &m.From, &m.To)
		m.What, m.Organ = norm.Clean(m.What), norm.Clean(m.Organ)
		p.Functions = append(p.Functions, m)
	}
	rows.Close()
	return p, nil
}

// LoadMeeting reads the start and end of a meeting.
func LoadMeeting(db *sql.DB, org, schuze int) (Meeting, error) {
	m := Meeting{Obdobi: pspurl.PeriodByOrg[org], Schuze: schuze}
	var od, do sql.NullString
	if err := db.QueryRow(`SELECT od_schuze, do_schuze FROM psp.schuze WHERE id_org = ? AND "schůze" = ? AND pozvanka IS NULL`, org, schuze).Scan(&od, &do); err != nil {
		return m, fmt.Errorf("meeting %d/%d: %w", org, schuze, err)
	}
	m.Start, m.End = ISODate(od.String), ISODate(do.String)
	if len(od.String) >= 13 {
		m.StartHour = od.String[11:13]
	}
	m.SourceURL = fmt.Sprintf("https://www.psp.cz/eknih/%s/stenprot/%03dschuz/index.htm", m.Obdobi, schuze)
	return m, nil
}

// LoadSpeech reads one speech from app.sqlite.
func LoadSpeech(db *sql.DB, id int64) (Speech, error) {
	s := Speech{SpeechID: id}
	var osoba, klub, bod, tisk sql.NullInt64
	var label, text, window sql.NullString
	var obdobi string
	if err := db.QueryRow(`SELECT p.date, p.schuze, p.obdobi, p.url, coalesce(p.audio_window,''), s.id_osoba, s.label, s.role, s.id_klub, s.id_bod, s.id_tisk, s.text
		FROM speech s JOIN part p USING(id_steno) WHERE s.id = ?`, id).Scan(&s.Date, &s.Schuze, &obdobi, &s.SourceURL, &window, &osoba, &label, &s.Role, &klub, &bod, &tisk, &text); err != nil {
		return s, fmt.Errorf("speech %d: %w", id, err)
	}
	s.Speaker = label.String
	if osoba.Valid {
		if n := PersonName(db, osoba.Int64); n != "" {
			s.Speaker = n
		}
	}
	if klub.Valid {
		s.Club = ClubAbbr(db, klub.Int64)
	}
	if bod.Valid {
		var n sql.NullString
		db.QueryRow(`SELECT uplny_naz FROM psp.bod_schuze WHERE id_bod = ? AND pozvanka IS NULL LIMIT 1`, bod.Int64).Scan(&n)
		s.Agenda = norm.Clean(n.String)
	}
	if tisk.Valid {
		if pr, err := LoadPrint(db, tisk.Int64); err == nil {
			s.Print = fmt.Sprintf("Sněmovní tisk %d", pr.CT)
		}
	}
	s.Paragraphs = strings.Split(text.String, "\n")
	if window.String != "" {
		s.AudioWindow = window.String
		s.AudioIndexURL = pspurl.AudioDay(obdobi, s.Date)
	}
	return s, nil
}
