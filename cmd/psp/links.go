package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func init() {
	register("links", "referential integrity + coverage (Q29.1, Q29.2) over psp.sqlite → recon/links.json", runLinks)
	register("counts", "per-period volumes + PSP-QA question types (Q31.1, Q31.3) → recon/counts.json", runCounts)
}

// PS periods: organy.id_organ → label
var periods = []struct {
	ID    int
	Label string
	No    int
}{{165, "1993ps", 1}, {166, "1996ps", 2}, {167, "1998ps", 3}, {168, "2002ps", 4}, {169, "2006ps", 5},
	{170, "2010ps", 6}, {171, "2013ps", 7}, {172, "2017ps", 8}, {173, "2021ps", 9}, {174, "2025ps", 10}}

// ISO date from DD.MM.YYYY
const isoDate = `(substr(%[1]s,7,4)||'-'||substr(%[1]s,4,2)||'-'||substr(%[1]s,1,2))`

func iso(col string) string { return fmt.Sprintf(isoDate, col) }

// aliases for references written differently in the documentation
var refTableAlias = map[string]string{"osoba": "osoby", "org": "organy", "organ": "organy", "i_bod_schuze": "bod_schuze", "i_schuze": "schuze"}
var refColAlias = map[string]string{"organy.id_org": "id_organ", "typ_organu.id_typ_organu": "id_typ_org", "sd_dokument.id_dokument": "id_dokument"}

func queryRows(db *sql.DB, q string, args ...any) ([]map[string]any, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("%w\n%s", err, q)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func one(db *sql.DB, q string, args ...any) float64 {
	var v sql.NullFloat64
	if err := db.QueryRow(q, args...).Scan(&v); err != nil {
		fmt.Println("ERR", err, "\n", q)
		return -1
	}
	return v.Float64
}

func tableCols(db *sql.DB, t string) map[string]bool {
	m := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(" + sqlIdent(t) + ")")
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var nn int
		var dv any
		var pk int
		rows.Scan(&cid, &name, &typ, &nn, &dv, &pk)
		m[name] = true
	}
	return m
}

func pct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return round2(100 * a / b)
}

func runLinks(args []string) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	var sc schemaFile
	if err := readJSON(P("recon", "schema.json"), &sc); err != nil {
		return err
	}
	t0 := time.Now()
	// 1) generic referential integrity of every documented reference
	var integ []map[string]any
	for _, t := range sc.Tables {
		tname := t.Name
		cols := tableCols(db, tname)
		if len(cols) == 0 {
			continue
		}
		for _, r := range t.Refs {
			if r.Table == tname && r.RefCol == r.Column {
				continue // self-description ("Identifikátor X, viz X:X")
			}
			if !strings.HasPrefix(r.RefCol, "id") || (r.Table == tname && r.Column != "organ_id_organ" && r.Column != "typ_id_typ_org") {
				continue // not a key reference (e.g. "hist:datum" mentioned in prose)
			}
			rt := r.Table
			if a, ok := refTableAlias[rt]; ok {
				rt = a
			}
			rc := r.RefCol
			if a, ok := refColAlias[rt+"."+rc]; ok {
				rc = a
			}
			rcols := tableCols(db, rt)
			if !cols[r.Column] || !rcols[rc] {
				integ = append(integ, map[string]any{"from": tname + "." + r.Column, "to": r.Table + ":" + r.RefCol, "status": "not checkable (table/column not in data)"})
				continue
			}
			db.Exec(fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s(%s)`, sqlIdent("ri_"+rt+"_"+rc), sqlIdent(rt), sqlIdent(rc)))
			q := fmt.Sprintf(`SELECT count(*), sum(NOT EXISTS (SELECT 1 FROM %s r WHERE r.%s = t.%s)) FROM %s t WHERE t.%s IS NOT NULL AND t.%s <> 0`,
				sqlIdent(rt), sqlIdent(rc), sqlIdent(r.Column), sqlIdent(tname), sqlIdent(r.Column), sqlIdent(r.Column))
			var n, orphan sql.NullInt64
			tq := time.Now()
			err := db.QueryRow(q).Scan(&n, &orphan)
			fmt.Printf("ref %s.%s -> %s.%s %s\n", tname, r.Column, rt, rc, time.Since(tq).Round(time.Millisecond))
			if err != nil {
				integ = append(integ, map[string]any{"from": tname + "." + r.Column, "to": rt + "." + rc, "error": err.Error()})
				continue
			}
			integ = append(integ, map[string]any{"from": tname + "." + r.Column, "to": rt + "." + rc, "rows_with_value": n.Int64,
				"orphans": orphan.Int64, "orphan_pct": pct(float64(orphan.Int64), float64(n.Int64))})
		}
	}
	fmt.Println("integrity done", time.Since(t0))
	// helper tables
	setup := []string{
		`CREATE INDEX IF NOT EXISTS i_hist_hlas ON hist(id_hlas)`,
		`CREATE INDEX IF NOT EXISTS i_bod_sch ON bod_schuze(id_schuze)`,
		`CREATE INDEX IF NOT EXISTS i_po_os ON poslanec(id_osoba, id_obdobi)`,
		`DROP TABLE IF EXISTS x_schuze`,
		`CREATE TABLE x_schuze AS SELECT id_schuze, id_org, "schůze" AS schuze FROM schuze WHERE pozvanka IS NULL`,
		`CREATE INDEX x_s1 ON x_schuze(id_org, schuze)`,
		`DROP TABLE IF EXISTS x_bod`,
		`CREATE TABLE x_bod AS SELECT b.id_bod, b.id_schuze, b.bod, b.id_tisk, b.id_sd, b.id_typ, s.id_org, s.schuze FROM bod_schuze b JOIN x_schuze s USING(id_schuze) WHERE b.pozvanka IS NULL`,
		`CREATE INDEX x_b1 ON x_bod(id_org, schuze, bod)`, `CREATE INDEX x_b2 ON x_bod(id_bod)`,
		// vote → bod → tisk (via number of bod within the same meeting)
		`DROP TABLE IF EXISTS x_vote_tisk`,
		`CREATE TABLE x_vote_tisk AS SELECT h.id_hlasovani, h.id_organ, h.bod AS bod_no, b.id_bod, b.id_tisk, (SELECT max(hi.id_tisk) FROM hist hi WHERE hi.id_hlas = h.id_hlasovani) AS hist_tisk
		 FROM hl_hlasovani h LEFT JOIN x_bod b ON b.id_org = h.id_organ AND b.schuze = h.schuze AND b.bod = h.bod AND h.bod > 0`,
		`CREATE INDEX x_vt ON x_vote_tisk(id_hlasovani)`,
		// speech → bod → tisk
		`DROP TABLE IF EXISTS x_speech`,
		`CREATE TABLE x_speech AS SELECT r.rowid AS rid, r.id_steno, r.id_osoba, r.aname, r.id_bod, r.druh, s.id_org, s.schuze, s.turn, s.od_steno, b.id_tisk
		 FROM rec r JOIN steno s USING(id_steno) LEFT JOIN (SELECT DISTINCT id_bod, id_tisk FROM x_bod) b ON b.id_bod = r.id_bod AND r.id_bod > 0`,
		`CREATE INDEX x_sp1 ON x_speech(id_org)`, `CREATE INDEX x_sp2 ON x_speech(id_osoba)`,
		// club memberships with ISO dates
		`DROP TABLE IF EXISTS x_klub`,
		`CREATE TABLE x_klub AS SELECT z.id_osoba, z.id_of AS id_klub, o.organ_id_organ AS id_obdobi, substr(z.od_o,1,10) AS od, coalesce(substr(z.do_o,1,10),'9999-12-31') AS do
		 FROM zarazeni z JOIN organy o ON o.id_organ = z.id_of WHERE z.cl_funkce = 0 AND o.id_typ_organu = 1`,
		`CREATE INDEX x_k1 ON x_klub(id_osoba, od, do)`,
	}
	for _, q := range setup {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("%w\n%s", err, q)
		}
	}
	fmt.Println("setup done", time.Since(t0))
	var cov []map[string]any
	for _, p := range periods {
		row := map[string]any{"period": p.Label, "id_organ": p.ID}
		nv := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=?`, p.ID)
		nvb := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=? AND bod_no>0`, p.ID)
		nvbod := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=? AND id_bod IS NOT NULL`, p.ID)
		nvt := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=? AND id_tisk IS NOT NULL`, p.ID)
		nvh := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=? AND hist_tisk IS NOT NULL`, p.ID)
		nvany := one(db, `SELECT count(*) FROM x_vote_tisk WHERE id_organ=? AND (id_tisk IS NOT NULL OR hist_tisk IS NOT NULL)`, p.ID)
		row["votes"] = nv
		row["vote_bod_gt0_pct"] = pct(nvb, nv)
		row["vote_to_bod_pct"] = pct(nvbod, nv)
		row["vote_to_bod_pct_of_bod_gt0"] = pct(nvbod, nvb)
		row["vote_to_tisk_via_bod_pct"] = pct(nvt, nv)
		row["vote_to_tisk_via_hist_pct"] = pct(nvh, nv)
		row["vote_to_tisk_any_pct"] = pct(nvany, nv)
		ns := one(db, `SELECT count(*) FROM x_speech WHERE id_org=?`, p.ID)
		nsb := one(db, `SELECT count(*) FROM x_speech WHERE id_org=? AND id_bod>0`, p.ID)
		nsbok := one(db, `SELECT count(*) FROM x_speech s WHERE id_org=? AND id_bod>0 AND EXISTS (SELECT 1 FROM x_bod b WHERE b.id_bod=s.id_bod)`, p.ID)
		nst := one(db, `SELECT count(*) FROM x_speech WHERE id_org=? AND id_tisk IS NOT NULL`, p.ID)
		nso := one(db, `SELECT count(*) FROM x_speech WHERE id_org=? AND id_osoba>0`, p.ID)
		nsp := one(db, `SELECT count(*) FROM x_speech s WHERE id_org=? AND EXISTS (SELECT 1 FROM poslanec po WHERE po.id_osoba=s.id_osoba AND po.id_obdobi=s.id_org)`, p.ID)
		nsk := one(db, `SELECT count(*) FROM x_speech s WHERE id_org=? AND EXISTS (SELECT 1 FROM poslanec po WHERE po.id_osoba=s.id_osoba AND po.id_obdobi=s.id_org)
			AND EXISTS (SELECT 1 FROM x_klub k WHERE k.id_osoba=s.id_osoba AND k.od <= s.od_steno AND k.do >= s.od_steno)`, p.ID)
		row["speeches"] = ns
		row["speech_id_bod_gt0_pct"] = pct(nsb, ns)
		row["speech_to_bod_pct"] = pct(nsbok, ns)
		row["speech_to_tisk_pct"] = pct(nst, ns)
		row["speech_with_id_osoba_pct"] = pct(nso, ns)
		row["speech_by_mp_of_period_pct"] = pct(nsp, ns)
		row["speech_by_mp_with_club_on_day_pct"] = pct(nsk, ns)
		row["speech_by_mp_with_club_on_day_pct_of_mp_speeches"] = pct(nsk, nsp)
		cov = append(cov, row)
		fmt.Println(p.Label, "coverage", time.Since(t0))
	}
	// Q29.2 pairs (MP × tisk) with ≥1 speech and ≥1 cast vote
	if _, err := db.Exec(`DROP TABLE IF EXISTS x_vote_pairs`); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE TABLE x_vote_pairs AS SELECT DISTINCT po.id_osoba, coalesce(v.id_tisk, v.hist_tisk) AS id_tisk, v.id_organ
		FROM x_vote_tisk v JOIN hl_poslanec hp ON hp.id_hlasovani = v.id_hlasovani JOIN poslanec po ON po.id_poslanec = hp.id_poslanec
		WHERE coalesce(v.id_tisk, v.hist_tisk) IS NOT NULL AND hp.vysledek IN ('A','B','N','C')`); err != nil {
		return err
	}
	db.Exec(`CREATE INDEX x_vp ON x_vote_pairs(id_osoba, id_tisk)`)
	fmt.Println("vote pairs", time.Since(t0))
	var pairs []map[string]any
	for _, p := range periods {
		sp := one(db, `SELECT count(*) FROM (SELECT DISTINCT s.id_osoba, s.id_tisk FROM x_speech s JOIN poslanec po ON po.id_osoba=s.id_osoba AND po.id_obdobi=s.id_org WHERE s.id_org=? AND s.id_tisk IS NOT NULL)`, p.ID)
		vp := one(db, `SELECT count(*) FROM x_vote_pairs WHERE id_organ=?`, p.ID)
		both := one(db, `SELECT count(*) FROM (SELECT DISTINCT s.id_osoba, s.id_tisk FROM x_speech s JOIN poslanec po ON po.id_osoba=s.id_osoba AND po.id_obdobi=s.id_org WHERE s.id_org=? AND s.id_tisk IS NOT NULL) a
			WHERE EXISTS (SELECT 1 FROM x_vote_pairs v WHERE v.id_osoba=a.id_osoba AND v.id_tisk=a.id_tisk)`, p.ID)
		tisky := one(db, `SELECT count(DISTINCT id_tisk) FROM (SELECT DISTINCT s.id_osoba, s.id_tisk FROM x_speech s JOIN poslanec po ON po.id_osoba=s.id_osoba AND po.id_obdobi=s.id_org WHERE s.id_org=? AND s.id_tisk IS NOT NULL) a
			WHERE EXISTS (SELECT 1 FROM x_vote_pairs v WHERE v.id_osoba=a.id_osoba AND v.id_tisk=a.id_tisk)`, p.ID)
		pairs = append(pairs, map[string]any{"period": p.Label, "pairs_mp_tisk_with_speech": sp, "pairs_mp_tisk_with_cast_vote": vp, "pairs_with_both": both, "distinct_tisky_in_both": tisky})
	}
	fmt.Println("pairs done", time.Since(t0))
	return writeJSON(P("recon", "links.json"), map[string]any{
		"integrity": integ, "coverage_q29_1": cov, "pairs_q29_2": pairs,
		"method": map[string]string{
			"vote_to_bod":           "hl_hlasovani(id_organ, schuze, bod>0) = schuze(id_org, schůze, pozvanka NULL) → bod_schuze(id_schuze, bod, pozvanka NULL)",
			"vote_to_tisk_via_hist": "hist.id_hlas = hl_hlasovani.id_hlasovani → hist.id_tisk",
			"speech":                "rec JOIN steno; speech_to_bod = rec.id_bod>0 found in bod_schuze (schválený pořad); speech_to_tisk = bod_schuze.id_tisk not null",
			"club_on_day":           "zarazeni cl_funkce=0 into organy.id_typ_organu=1 (Klub) with od_o <= steno.od_steno <= do_o (NULL do_o = still valid)",
			"cast_vote":             "hl_poslanec.vysledek in A,B,N,C",
		},
		"elapsed": time.Since(t0).String(),
	})
}

func runCounts(args []string) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	db.Exec(`CREATE INDEX IF NOT EXISTS i_hlp_period ON hl_poslanec(_period)`)
	var per []map[string]any
	for _, p := range periods {
		fmt.Println("counts", p.Label)
		r := map[string]any{"period": p.Label, "no": p.No, "id_organ": p.ID}
		r["poslanci"] = one(db, `SELECT count(DISTINCT id_osoba) FROM poslanec WHERE id_obdobi=?`, p.ID)
		r["kluby"] = one(db, `SELECT count(*) FROM organy WHERE id_typ_organu=1 AND organ_id_organ=?`, p.ID)
		r["schuze"] = one(db, `SELECT count(*) FROM x_schuze WHERE id_org=?`, p.ID)
		r["body"] = one(db, `SELECT count(*) FROM x_bod WHERE id_org=?`, p.ID)
		r["hlasovani"] = one(db, `SELECT count(*) FROM hl_hlasovani WHERE id_organ=?`, p.ID)
		r["hlasy"] = one(db, `SELECT count(*) FROM hl_poslanec WHERE _period=?`, p.Label[:4])
		r["tisky"] = one(db, `SELECT count(*) FROM tisky WHERE id_org_obd=?`, p.ID)
		r["steno_casti"] = one(db, `SELECT count(*) FROM steno WHERE id_org=?`, p.ID)
		r["steno_schuze"] = one(db, `SELECT count(DISTINCT schuze) FROM steno WHERE id_org=?`, p.ID)
		r["steno_dny"] = one(db, `SELECT count(DISTINCT od_steno) FROM steno WHERE id_org=?`, p.ID)
		r["steno_min_den"] = oneS(db, `SELECT min(od_steno) FROM steno WHERE id_org=?`, p.ID)
		r["steno_max_den"] = oneS(db, `SELECT max(od_steno) FROM steno WHERE id_org=?`, p.ID)
		r["recnicka_vystoupeni"] = one(db, `SELECT count(*) FROM x_speech WHERE id_org=?`, p.ID)
		r["hlasovani_min_den"] = oneS(db, `SELECT min(`+iso("datum")+`) FROM hl_hlasovani WHERE id_organ=?`, p.ID)
		r["hlasovani_max_den"] = oneS(db, `SELECT max(`+iso("datum")+`) FROM hl_hlasovani WHERE id_organ=?`, p.ID)
		per = append(per, r)
	}
	global := map[string]any{
		"osoby":          one(db, `SELECT count(*) FROM osoby`),
		"osoby_poslanci": one(db, `SELECT count(DISTINCT id_osoba) FROM poslanec`),
		"rec_rows":       one(db, `SELECT count(*) FROM rec`),
		"steno_rows":     one(db, `SELECT count(*) FROM steno`),
		"steno_non_ps":   one(db, `SELECT count(*) FROM steno WHERE id_org NOT BETWEEN 165 AND 174`),
		"se_tisk":        one(db, `SELECT count(*) FROM se_tisk`),
		"psp2senat":      one(db, `SELECT count(*) FROM psp2senat`),
	}
	qa, err := qaTypes(db)
	if err != nil {
		return err
	}
	return writeJSON(P("recon", "counts.json"), map[string]any{"per_period": per, "global": global, "qa_types_q31": qa})
}

func oneS(db *sql.DB, q string, args ...any) string {
	var v sql.NullString
	db.QueryRow(q, args...).Scan(&v)
	return v.String
}

// deterministic pseudo-random order (seeded sample, A8)
const seedOrder = `((%s * 2654435761) %% 1000003)`

type qaType struct {
	ID           string `json:"id"`
	Question     string `json:"question_template"`
	CountSQL     string `json:"count_sql"`
	ExampleSQL   string `json:"example_sql"`
	FalseVariant string `json:"false_variant"`
	FalsePerFact int    `json:"false_variants_per_fact"`
}

func qaTypes(db *sql.DB) ([]map[string]any, error) {
	ord := func(col string) string { return fmt.Sprintf(seedOrder, col) }
	types := []qaType{
		{ID: "T1_vote_individual", Question: "Jak hlasoval(a) {poslanec} v hlasování č. {cislo} na {schuze}. schůzi ({datum}, „{nazev}“)?",
			CountSQL: `SELECT count(*) FROM hl_poslanec WHERE vysledek IN ('A','B','N','C','F','@','M','W','K')`,
			ExampleSQL: `SELECT o.jmeno||' '||o.prijmeni AS poslanec, h.cislo, h.schuze, h.datum, h.nazev_dlouhy AS nazev, hp.vysledek AS odpoved, hp.id_hlasovani, hp.id_poslanec
				FROM hl_poslanec hp JOIN hl_hlasovani h USING(id_hlasovani) JOIN poslanec po USING(id_poslanec) JOIN osoby o ON o.id_osoba=po.id_osoba
				WHERE hp._period='2021' ORDER BY ` + ord("hp.id_hlasovani+hp.id_poslanec") + ` LIMIT 3`,
			FalseVariant: "záměna výsledku (A↔B/N, A↔C); vyvrácení = týž řádek hl_poslanec", FalsePerFact: 2},
		{ID: "T2_vote_result", Question: "Byl návrh v hlasování č. {cislo} na {schuze}. schůzi ({datum}) přijat? Kolik poslanců hlasovalo pro?",
			CountSQL:     `SELECT count(*) FROM hl_hlasovani WHERE vysledek IN ('A','R')`,
			ExampleSQL:   `SELECT h.id_hlasovani, h.schuze, h.cislo, h.datum, h.nazev_dlouhy, h.vysledek AS odpoved, h.pro, h.proti, h.kvorum FROM hl_hlasovani h WHERE h.id_organ=173 ORDER BY ` + ord("h.id_hlasovani") + ` LIMIT 3`,
			FalseVariant: "opačný výsledek; posunutý počet hlasů pro (±k, mimo skutečnost); vyvrácení = týž řádek hl_hlasovani", FalsePerFact: 2},
		{ID: "T3_function_holder", Question: "Kdo byl {funkce} orgánu {organ} ke dni {datum}?",
			CountSQL:     `SELECT count(*) FROM zarazeni z JOIN funkce f ON f.id_funkce=z.id_of JOIN typ_funkce t ON t.id_typ_funkce=f.id_typ_funkce WHERE z.cl_funkce=1 AND t.typ_funkce_obecny IN (1,2)`,
			ExampleSQL:   `SELECT o.jmeno||' '||o.prijmeni AS odpoved, t.typ_funkce_cz AS funkce, g.nazev_organu_cz AS organ, z.od_o, z.do_o, z.id_osoba, z.id_of AS id_funkce FROM zarazeni z JOIN funkce f ON f.id_funkce=z.id_of JOIN typ_funkce t ON t.id_typ_funkce=f.id_typ_funkce JOIN organy g ON g.id_organ=f.id_organ JOIN osoby o ON o.id_osoba=z.id_osoba WHERE z.cl_funkce=1 AND t.typ_funkce_obecny=1 ORDER BY ` + ord("z.rowid") + ` LIMIT 3`,
			FalseVariant: "jiná osoba ve stejné funkci jiného období / datum mimo interval; vyvrácení = řádek zarazeni s intervalem", FalsePerFact: 1},
		{ID: "T4_club_membership", Question: "Byl(a) {poslanec} ke dni {datum} členem poslaneckého klubu {klub}?",
			CountSQL:     `SELECT count(*) FROM x_klub`,
			ExampleSQL:   `SELECT o.jmeno||' '||o.prijmeni AS poslanec, g.zkratka AS klub, k.od, k.do, 'ano' AS odpoved, k.id_osoba, k.id_klub FROM x_klub k JOIN osoby o USING(id_osoba) JOIN organy g ON g.id_organ=k.id_klub ORDER BY ` + ord("k.rowid") + ` LIMIT 3`,
			FalseVariant: "jiný klub téhož období; vyvrácení = intervaly zarazeni dané osoby", FalsePerFact: 1},
		{ID: "T5_tisk_meta", Question: "Kdy byl předložen sněmovní tisk č. {ct} ({obdobi}. volební období) a kdo je navrhovatel?",
			CountSQL:     `SELECT count(*) FROM tisky WHERE predlozeno IS NOT NULL`,
			ExampleSQL:   `SELECT t.id_tisk, t.ct, t.id_org_obd, t.nazev_tisku, t.predlozeno AS odpoved, t.navrhovatel FROM tisky t WHERE t.predlozeno IS NOT NULL ORDER BY ` + ord("t.id_tisk") + ` LIMIT 3`,
			FalseVariant: "posunuté datum předložení; vyvrácení = řádek tisky", FalsePerFact: 1},
		{ID: "T6_law_in_collection", Question: "Pod jakým číslem Sbírky zákonů byl vyhlášen zákon ze sněmovního tisku č. {ct} ({obdobi}. VO)?",
			CountSQL:     `SELECT count(*) FROM hist WHERE zaver_sb_cislo IS NOT NULL AND zaver_sb_cislo<>0`,
			ExampleSQL:   `SELECT t.ct, t.id_org_obd, t.nazev_tisku, h.zaver_sb_cislo||'/'||substr(h.datum,1,4) AS odpoved, h.zaver_publik, h.id_hist, h.id_tisk FROM hist h JOIN tisky t USING(id_tisk) WHERE h.zaver_sb_cislo IS NOT NULL AND h.zaver_sb_cislo<>0 ORDER BY ` + ord("h.id_hist") + ` LIMIT 3`,
			FalseVariant: "jiné číslo Sbírky; vyvrácení = řádek hist", FalsePerFact: 1},
		{ID: "T7_mp_region", Question: "Za který volební kraj byl(a) {poslanec} zvolen(a) v {obdobi}. volebním období?",
			CountSQL:     `SELECT count(*) FROM poslanec WHERE id_kraj IS NOT NULL`,
			ExampleSQL:   `SELECT o.jmeno||' '||o.prijmeni AS poslanec, p.id_obdobi, g.nazev_organu_cz AS odpoved, p.id_poslanec, p.id_kraj FROM poslanec p JOIN osoby o USING(id_osoba) JOIN organy g ON g.id_organ=p.id_kraj ORDER BY ` + ord("p.id_poslanec") + ` LIMIT 3`,
			FalseVariant: "jiný kraj; vyvrácení = řádek poslanec", FalsePerFact: 1},
		{ID: "T8_spoke_on_point", Question: "Vystoupil(a) {osoba} k bodu „{bod}“ na {schuze}. schůzi ({obdobi}. VO)? (ano/ne s odkazem na stenozáznam)",
			CountSQL:     `SELECT count(*) FROM (SELECT DISTINCT id_osoba, id_bod FROM x_speech WHERE id_bod>0 AND id_osoba>0)`,
			ExampleSQL:   `SELECT o.jmeno||' '||o.prijmeni AS osoba, b.uplny_naz AS bod, s.schuze, s.id_org, 'ano' AS odpoved, s.id_steno, s.aname, s.turn FROM x_speech s JOIN osoby o USING(id_osoba) JOIN bod_schuze b ON b.id_bod=s.id_bod AND b.pozvanka IS NULL WHERE s.id_bod>0 ORDER BY ` + ord("s.rid") + ` LIMIT 3`,
			FalseVariant: "Nevhodné pro vyvrácení: absence v rec ≠ „nevystoupil“ (neveřejné části, chybějící id_bod) → jen pozitivní otázky", FalsePerFact: 0},
		{ID: "T9_meeting_dates", Question: "Kdy začala {schuze}. schůze Poslanecké sněmovny ({obdobi}. VO)?",
			CountSQL:     `SELECT count(*) FROM x_schuze`,
			ExampleSQL:   `SELECT s.id_schuze, s.id_org, s."schůze" AS schuze, s.od_schuze AS odpoved FROM schuze s WHERE s.pozvanka IS NULL AND s.id_org BETWEEN 165 AND 174 ORDER BY ` + ord("s.id_schuze") + ` LIMIT 3`,
			FalseVariant: "posunuté datum; vyvrácení = řádek schuze", FalsePerFact: 1},
	}
	var out []map[string]any
	for _, t := range types {
		fmt.Println("qa", t.ID)
		n := one(db, t.CountSQL)
		ex, err := queryRows(db, t.ExampleSQL)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": t.ID, "question_template": t.Question, "count": n, "count_sql": strings.Join(strings.Fields(t.CountSQL), " "),
			"examples": ex, "example_sql": strings.Join(strings.Fields(t.ExampleSQL), " "), "false_variant_q31_3": t.FalseVariant,
			"false_variants_per_fact": t.FalsePerFact, "false_variants_total": n * float64(t.FalsePerFact)})
	}
	return out, nil
}
