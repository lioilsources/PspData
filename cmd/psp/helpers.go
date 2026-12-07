package main

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"
)

// helperSQL builds the x_* tables inside psp.sqlite. They are derived only from the
// mirrored PSP tables, so they are rebuilt with every load.
var helperSQL = []string{
	`CREATE INDEX IF NOT EXISTS i_hist_hlas ON hist(id_hlas)`,
	`CREATE INDEX IF NOT EXISTS i_bod_sch ON bod_schuze(id_schuze)`,
	`CREATE INDEX IF NOT EXISTS i_po_os ON poslanec(id_osoba, id_obdobi)`,
	`CREATE INDEX IF NOT EXISTS i_steno_org ON steno(id_org, schuze, turn)`,
	`CREATE INDEX IF NOT EXISTS i_rec_os ON rec(id_osoba)`,
	`CREATE INDEX IF NOT EXISTS i_hlp_pair ON hl_poslanec(id_hlasovani, id_poslanec)`,
	`DROP TABLE IF EXISTS x_schuze`,
	`CREATE TABLE x_schuze AS SELECT id_schuze, id_org, "schůze" AS schuze FROM schuze WHERE pozvanka IS NULL`,
	`CREATE INDEX x_s1 ON x_schuze(id_org, schuze)`,
	`DROP TABLE IF EXISTS x_bod`,
	`CREATE TABLE x_bod AS SELECT b.id_bod, b.id_schuze, b.bod, b.id_tisk, b.id_sd, b.id_typ, s.id_org, s.schuze FROM bod_schuze b JOIN x_schuze s USING(id_schuze) WHERE b.pozvanka IS NULL`,
	`CREATE INDEX x_b1 ON x_bod(id_org, schuze, bod)`, `CREATE INDEX x_b2 ON x_bod(id_bod)`, `CREATE INDEX x_b3 ON x_bod(id_tisk)`,
	// vote → bod → tisk (via number of bod within the same meeting)
	`DROP TABLE IF EXISTS x_vote_tisk`,
	`CREATE TABLE x_vote_tisk AS SELECT h.id_hlasovani, h.id_organ, h.bod AS bod_no, b.id_bod, b.id_tisk, b.id_typ, (SELECT max(hi.id_tisk) FROM hist hi WHERE hi.id_hlas = h.id_hlasovani) AS hist_tisk
	 FROM hl_hlasovani h LEFT JOIN x_bod b ON b.id_org = h.id_organ AND b.schuze = h.schuze AND b.bod = h.bod AND h.bod > 0`,
	`CREATE INDEX x_vt ON x_vote_tisk(id_hlasovani)`, `CREATE INDEX x_vt2 ON x_vote_tisk(id_tisk)`,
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
	// vote with ISO date
	`DROP TABLE IF EXISTS x_vote`,
	`CREATE TABLE x_vote AS SELECT id_hlasovani, id_organ, schuze, cislo, bod, ` + fmt.Sprintf(isoDate, "datum") + ` AS date, "čas" AS time, vysledek, druh_hlasovani,
	 pro, proti, zdrzel, nehlasoval, prihlaseno, kvorum, nazev_dlouhy FROM hl_hlasovani`,
	`CREATE INDEX x_v1 ON x_vote(id_hlasovani)`,
	// final vote on a print (O1): the vote the print history (hist.id_hlas) links from a
	// third-reading agenda item (bod_schuze.id_typ 5) or from approval in the first reading
	// under §90/2 (17, 18); otherwise the last decided vote in the latest such item.
	`DROP TABLE IF EXISTS x_final_vote`,
	`CREATE TABLE x_final_vote (id_tisk INTEGER PRIMARY KEY, id_hlasovani INTEGER NOT NULL, id_hist INTEGER, date TEXT, method TEXT NOT NULL)`,
	`INSERT INTO x_final_vote
	 SELECT id_tisk, id_hlasovani, id_hist, date, 'hist' FROM (
	   SELECT vt.id_tisk, vt.id_hlasovani, hi.id_hist, v.date,
	          row_number() OVER (PARTITION BY vt.id_tisk ORDER BY v.date DESC, v.cislo DESC) AS rn
	   FROM x_vote_tisk vt JOIN hist hi ON hi.id_hlas = vt.id_hlasovani AND hi.id_tisk = vt.id_tisk
	   JOIN x_vote v ON v.id_hlasovani = vt.id_hlasovani
	   WHERE vt.id_typ IN (5, 17, 18)) WHERE rn = 1`,
	`INSERT INTO x_final_vote
	 SELECT id_tisk, id_hlasovani, NULL, date, 'last_in_bod' FROM (
	   SELECT vt.id_tisk, vt.id_hlasovani, v.date,
	          row_number() OVER (PARTITION BY vt.id_tisk ORDER BY v.date DESC, v.cislo DESC) AS rn
	   FROM x_vote_tisk vt JOIN x_vote v ON v.id_hlasovani = vt.id_hlasovani
	   WHERE vt.id_typ IN (5, 17, 18) AND v.vysledek IN ('A', 'R') AND vt.id_tisk IS NOT NULL
	     AND vt.id_tisk NOT IN (SELECT id_tisk FROM x_final_vote)) WHERE rn = 1`,
	// per-club tallies (periods 2021ps and 2025ps). Letters as documented:
	// A for; B, N against; C, K abstained; F did not vote; @, M, W absent.
	`DROP TABLE IF EXISTS x_club_vote`,
	`CREATE TABLE x_club_vote AS
	 SELECT hp.id_hlasovani, coalesce(k.id_klub, 0) AS id_klub,
	   sum(hp.vysledek = 'A') AS for_n, sum(hp.vysledek IN ('B','N')) AS against_n,
	   sum(hp.vysledek IN ('C','K')) AS abstained_n, sum(hp.vysledek = 'F') AS not_voted_n,
	   sum(hp.vysledek IN ('@','M','W')) AS absent_n
	 FROM hl_poslanec hp JOIN x_vote v ON v.id_hlasovani = hp.id_hlasovani
	 JOIN poslanec p ON p.id_poslanec = hp.id_poslanec
	 LEFT JOIN x_klub k ON k.id_osoba = p.id_osoba AND v.date BETWEEN k.od AND k.do AND k.id_obdobi = v.id_organ
	 WHERE v.id_organ IN (173, 174)
	 GROUP BY hp.id_hlasovani, coalesce(k.id_klub, 0)`,
	`CREATE INDEX x_cv1 ON x_club_vote(id_hlasovani)`,
	// vote → steno part
	`DROP TABLE IF EXISTS x_vote_part`,
	`CREATE TABLE x_vote_part AS SELECT DISTINCT hv.id_hlasovani, s.id_steno, hv.typ
	 FROM hl_vazby hv JOIN x_vote v ON v.id_hlasovani = hv.id_hlasovani
	 JOIN steno s ON s.id_org = v.id_organ AND s.schuze = v.schuze AND s.turn = hv.turn`,
	`CREATE INDEX x_vp1 ON x_vote_part(id_hlasovani)`, `CREATE INDEX x_vp2 ON x_vote_part(id_steno)`,
}

func buildHelpers(db *sql.DB) error {
	t0 := time.Now()
	for _, q := range helperSQL {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("helper table: %w\n%s", err, q)
		}
	}
	slog.Info("helper tables built", "took", time.Since(t0).Round(time.Millisecond))
	return nil
}
