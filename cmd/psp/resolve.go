package main

import (
	"database/sql"
	"fmt"
	"strings"

	"pspdata/internal/norm"
)

type klubSpan struct {
	idKlub int
	od, do string
}

type bodInfo struct {
	idTisk, typ sql.NullInt64
}

type speechRow struct {
	id, seq   int
	aname     sql.NullInt64
	idOsoba   sql.NullInt64
	source    string
	label     string
	idBod     sql.NullInt64
	druh      int
	continues sql.NullInt64
	utterance int
}

// resolvePeriod fills speaker, continuation, bod, tisk, reading, role and club for every
// speech of the period (plan 1, §7.4). It runs over all parts on every parse because
// psp.rec lags behind the steno index by at least a day.
func resolvePeriod(db *sql.DB, obdobi string, org int, st map[string]int) error {
	surname := map[int]string{}
	rows, err := db.Query(`SELECT id_osoba, coalesce(prijmeni,'') FROM psp.osoby`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int
		var p string
		rows.Scan(&id, &p)
		surname[id] = norm.Fold(strings.ToLower(p))
	}
	rows.Close()
	kluby := map[int][]klubSpan{}
	rows, err = db.Query(`SELECT id_osoba, id_klub, od, do FROM psp.x_klub WHERE id_obdobi = ?`, org)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int
		var k klubSpan
		rows.Scan(&id, &k.idKlub, &k.od, &k.do)
		kluby[id] = append(kluby[id], k)
	}
	rows.Close()
	bods := map[int64]bodInfo{}
	rows, err = db.Query(`SELECT id_bod, max(id_tisk), max(id_typ) FROM psp.x_bod WHERE id_org = ? GROUP BY id_bod`, org)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var b bodInfo
		rows.Scan(&id, &b.idTisk, &b.typ)
		bods[id] = b
	}
	rows.Close()

	type partKey struct {
		idSteno, schuze int
		date            string
	}
	var parts []partKey
	rows, err = db.Query(`SELECT id_steno, schuze, date FROM part WHERE obdobi = ? ORDER BY schuze, turn`, obdobi)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p partKey
		rows.Scan(&p.idSteno, &p.schuze, &p.date)
		parts = append(parts, p)
	}
	rows.Close()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	upd, err := tx.Prepare(`UPDATE speech SET aname=?, id_osoba=?, role=?, id_klub=?, id_bod=?, id_tisk=?, reading=?, continues=?, utterance=? WHERE id=?`)
	if err != nil {
		return err
	}
	var prevLast *speechRow
	prevSchuze := -1
	for _, p := range parts {
		if p.schuze != prevSchuze {
			prevLast, prevSchuze = nil, p.schuze
		}
		recs, err := loadRec(tx, p.idSteno)
		if err != nil {
			return err
		}
		sp, err := loadSpeeches(tx, p.idSteno)
		if err != nil {
			return err
		}
		byAname := map[int]recRow{}
		usedRec := map[int]bool{}
		for _, r := range recs {
			byAname[r.aname] = r
		}
		// 1. speaker and rec row
		var hrefIdx []int
		for i := range sp {
			s := &sp[i]
			s.idBod, s.druh, s.continues, s.utterance = sql.NullInt64{}, 0, sql.NullInt64{}, s.id
			switch s.source {
			case "aname":
				if r, ok := byAname[int(s.aname.Int64)]; ok {
					if r.idOsoba > 0 && !labelHasSurname(s.label, surname[r.idOsoba]) {
						// anchor numbering of the HTML and rec disagree: repair by surname within the part
						s.idOsoba, s.idBod, s.druh = sql.NullInt64{}, sql.NullInt64{}, 0
						pos := 0
						for k, x := range recs {
							if x.aname == r.aname {
								pos = k
							}
						}
						if k := pickBySurname(recs, usedRec, s.label, surname, pos); k >= 0 {
							r = recs[k]
							s.aname = sql.NullInt64{Int64: int64(r.aname), Valid: true}
							st["aname_repaired_by_surname"]++
						} else {
							st["aname_surname_mismatch_unresolved"]++
							break
						}
					}
					s.idOsoba = sql.NullInt64{Int64: int64(r.idOsoba), Valid: r.idOsoba > 0}
					s.idBod = nz(r.idBod)
					s.druh = r.druh
				} else if len(recs) > 0 {
					// the anchor number is not in rec (2006ps numbers anchors differently): pick
					// the rec row by surname, the anchor number only breaks ties
					pos := min(max(int(s.aname.Int64)-1, 0), len(recs)-1)
					if k := pickBySurname(recs, usedRec, s.label, surname, pos); k >= 0 {
						r := recs[k]
						s.aname = sql.NullInt64{Int64: int64(r.aname), Valid: true}
						s.idOsoba = sql.NullInt64{Int64: int64(r.idOsoba), Valid: r.idOsoba > 0}
						s.idBod, s.druh = nz(r.idBod), r.druh
						st["aname_missing_matched_by_surname"]++
					} else {
						st["aname_missing_unmatched"]++
					}
				}
			case "order":
				// 2017ps anonymous anchors (plan 2, §5.3): the rec row of this part whose surname
				// appears in the header; order decides only between several matches; no match → NULL.
				if s.aname.Int64 < 0 {
					k := pickBySurname(recs, usedRec, s.label, surname, int(-s.aname.Int64)-1)
					s.aname, s.idOsoba, s.idBod, s.druh = sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, 0
					if k >= 0 {
						r := recs[k]
						usedRec[k] = true
						s.aname = sql.NullInt64{Int64: int64(r.aname), Valid: true}
						s.idOsoba = sql.NullInt64{Int64: int64(r.idOsoba), Valid: r.idOsoba > 0}
						s.idBod, s.druh = nz(r.idBod), r.druh
						st["order_surname_matched"]++
					} else {
						st["order_surname_unmatched"]++
					}
				}
			case "href":
				hrefIdx = append(hrefIdx, i)
			}
		}
		// 2025ps markup has no anchors: align the sequence of persons with rec rows
		if len(hrefIdx) > 0 && len(recs) > 0 {
			a := make([]int, len(hrefIdx))
			for j, i := range hrefIdx {
				a[j] = int(sp[i].idOsoba.Int64)
			}
			b := make([]int, len(recs))
			for j, r := range recs {
				b[j] = r.idOsoba
			}
			for j, k := range alignSeq(a, b) {
				if k >= 0 {
					s := &sp[hrefIdx[j]]
					s.aname = sql.NullInt64{Int64: int64(recs[k].aname), Valid: true}
					s.idBod, s.druh = nz(recs[k].idBod), recs[k].druh
				}
			}
		}
		// 2. continuation from the previous part of the same meeting
		for i := range sp {
			s := &sp[i]
			if s.source != "continuation" {
				continue
			}
			if prevLast != nil && prevLast.idOsoba.Valid && labelHasSurname(s.label, surname[int(prevLast.idOsoba.Int64)]) {
				s.continues = sql.NullInt64{Int64: int64(prevLast.id), Valid: true}
				s.idOsoba, s.utterance = prevLast.idOsoba, prevLast.utterance
				s.idBod, s.druh = prevLast.idBod, prevLast.druh
				s.label = prevLast.label
				st["continuation_linked"]++
			} else {
				st["continuation_unlinked"]++
				s.idOsoba = sql.NullInt64{}
			}
		}
		// 3. derived columns and write-back
		for i := range sp {
			s := &sp[i]
			var klub, tisk, reading sql.NullInt64
			if s.idOsoba.Valid {
				for _, k := range kluby[int(s.idOsoba.Int64)] {
					if p.date >= k.od && p.date <= k.do {
						klub = sql.NullInt64{Int64: int64(k.idKlub), Valid: true}
						break
					}
				}
			}
			if s.idBod.Valid {
				if b, ok := bods[s.idBod.Int64]; ok {
					tisk, reading = b.idTisk, b.typ
				}
			}
			r := role(s.label, s.druh)
			if s.source == "none" {
				r = "other"
			}
			if _, err := upd.Exec(s.aname, s.idOsoba, r, klub, s.idBod, tisk, reading, s.continues, s.utterance, s.id); err != nil {
				return fmt.Errorf("resolve speech %d: %w", s.id, err)
			}
		}
		if len(sp) > 0 {
			last := sp[len(sp)-1]
			if last.source != "none" {
				prevLast = &last
			}
		}
	}
	if err := upd.Close(); err != nil {
		return err
	}
	return tx.Commit()
}

func nz(v int) sql.NullInt64 { return sql.NullInt64{Int64: int64(v), Valid: v > 0} }

func loadRec(tx *sql.Tx, idSteno int) ([]recRow, error) {
	rows, err := tx.Query(`SELECT coalesce(aname,0), coalesce(id_osoba,0), coalesce(id_bod,0), coalesce(druh,0) FROM psp.rec WHERE id_steno = ? ORDER BY aname`, idSteno)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recRow
	for rows.Next() {
		var r recRow
		if err := rows.Scan(&r.aname, &r.idOsoba, &r.idBod, &r.druh); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadSpeeches(tx *sql.Tx, idSteno int) ([]speechRow, error) {
	rows, err := tx.Query(`SELECT id, seq, aname, id_osoba, id_source, label FROM speech WHERE id_steno = ? ORDER BY seq`, idSteno)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []speechRow
	for rows.Next() {
		var s speechRow
		if err := rows.Scan(&s.id, &s.seq, &s.aname, &s.idOsoba, &s.source, &s.label); err != nil {
			return nil, err
		}
		// a previous resolution may have replaced the anonymous position; recompute it
		if s.source == "order" {
			s.aname = sql.NullInt64{Int64: -int64(countOrder(out) + 1), Valid: true}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func countOrder(ss []speechRow) int {
	n := 0
	for _, s := range ss {
		if s.source == "order" {
			n++
		}
	}
	return n
}

// labelHasSurname reports whether a header such as "pokračuje Marek Novák" contains the
// folded surname as a word.
// pickBySurname returns the index of the rec row whose surname is in the label: the unused
// match closest to the anchor's position `pos` (order breaks ties); -1 when none matches.
func pickBySurname(recs []recRow, used map[int]bool, label string, surname map[int]string, pos int) int {
	best, bestDist := -1, 1<<30
	for k, r := range recs {
		if used[k] || !labelHasSurname(label, surname[r.idOsoba]) {
			continue
		}
		d := k - pos
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			best, bestDist = k, d
		}
	}
	return best
}

func labelHasSurname(label, folded string) bool {
	if folded == "" {
		return false
	}
	for _, w := range norm.Words(label) {
		if norm.Fold(w) == folded {
			return true
		}
	}
	// multi-word surnames
	lab := " " + strings.Join(norm.Words(norm.Fold(strings.ToLower(label))), " ") + " "
	if strings.Contains(lab, " "+folded+" ") {
		return true
	}
	// a double surname in osoby ("pokorna jermanova") vs. one part of it in older headers
	if parts := strings.Fields(folded); len(parts) > 1 {
		for _, w := range parts {
			if len([]rune(w)) >= 4 && strings.Contains(lab, " "+w+" ") {
				return true
			}
		}
	}
	return false
}

// alignSeq aligns a (speeches) to b (rec rows) by Needleman–Wunsch with matches only on
// equal values (+2), gaps −1. It returns for each a[i] the index into b, or −1.
func alignSeq(a, b []int) []int {
	n, m := len(a), len(b)
	const neg = -1 << 30
	score := make([][]int, n+1)
	for i := range score {
		score[i] = make([]int, m+1)
		score[i][0] = -i
	}
	for j := 0; j <= m; j++ {
		score[0][j] = -j
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			best := score[i-1][j] - 1
			if v := score[i][j-1] - 1; v > best {
				best = v
			}
			if a[i-1] == b[j-1] && a[i-1] != 0 {
				if v := score[i-1][j-1] + 2; v > best {
					best = v
				}
			} else if v := neg; v > best {
				best = v
			}
			score[i][j] = best
		}
	}
	out := make([]int, n)
	for i := range out {
		out[i] = -1
	}
	i, j := n, m
	for i > 0 && j > 0 {
		switch {
		case a[i-1] == b[j-1] && a[i-1] != 0 && score[i][j] == score[i-1][j-1]+2:
			out[i-1] = j - 1
			i, j = i-1, j-1
		case score[i][j] == score[i-1][j]-1:
			i--
		default:
			j--
		}
	}
	return out
}
