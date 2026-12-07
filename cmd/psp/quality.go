package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"pspdata/internal/norm"
	"pspdata/internal/pspurl"
)

func init() {
	register("quality", "quality [--obdobi …]: gates of the base layer → recon/base_quality.json (plan 1, §7.6)", runQuality)
}

type gate struct {
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Target string  `json:"target"`
	Pass   *bool   `json:"pass,omitempty"` // nil = measure only
}

func pass(b bool) *bool { return &b }

func runQuality(args []string) error {
	obd := "2021ps,2025ps"
	if len(args) == 2 && args[0] == "--obdobi" {
		obd = args[1]
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	expectParts := map[string]float64{"2021ps": 13926}
	labelTarget := map[string]float64{"2021ps": 99.5, "2025ps": 100}
	bodTarget := map[string]float64{"2021ps": 73, "2025ps": 70}
	out := map[string]any{}
	allPass := true
	for _, o := range splitList(obd) {
		var gates []gate
		add := func(g gate) {
			if g.Pass != nil && !*g.Pass {
				allPass = false
			}
			gates = append(gates, g)
		}
		org := pspurl.OrgByPeriod[o]
		indexParts := one(db, `SELECT count(*) FROM psp.steno WHERE id_org = ? AND od_steno IS NOT NULL`, org)
		parts := one(db, `SELECT count(*) FROM part WHERE obdobi = ?`, o)
		empty := one(db, `SELECT count(*) FROM part p WHERE obdobi = ? AND NOT EXISTS (SELECT 1 FROM speech s WHERE s.id_steno = p.id_steno)`, o)
		add(gate{"parts_without_speech (parse errors)", empty, "0", pass(empty == 0)})
		add(gate{"parts_parsed", parts, fmt.Sprintf("= steno index (%v)", indexParts), pass(parts == indexParts)})
		if e, ok := expectParts[o]; ok {
			add(gate{"parts_vs_recon", parts, fmt.Sprintf("%v ± 1 %%", e), pass(parts >= e*0.99 && parts <= e*1.01)})
		}
		add(gate{"chars_million", round2(one(db, `SELECT sum(chars) FROM part WHERE obdobi = ?`, o) / 1e6), "measure", nil})
		sp := `FROM speech s JOIN part p USING(id_steno) WHERE p.obdobi = ? AND s.id_source <> 'none'`
		n := one(db, `SELECT count(*) `+sp, o)
		noID := one(db, `SELECT count(*) `+sp+` AND s.id_osoba IS NULL`, o)
		add(gate{"speeches", n, "measure", nil})
		add(gate{"speeches_without_id_osoba_pct", pct(noID, n), "≤ 1", pass(pct(noID, n) <= 1)})
		cont := one(db, `SELECT count(*) `+sp+` AND s.id_source = 'continuation'`, o)
		contLinked := one(db, `SELECT count(*) `+sp+` AND s.id_source = 'continuation' AND s.continues IS NOT NULL`, o)
		add(gate{"continuations_linked_pct", pct(contLinked, cont), "measure", nil})
		ok, tot, err := surnameCheck(db, o)
		if err != nil {
			return err
		}
		add(gate{"label_contains_surname_pct", pct(ok, tot), fmt.Sprintf("≥ %v", labelTarget[o]), pass(pct(ok, tot) >= labelTarget[o])})
		bod := one(db, `SELECT count(*) `+sp+` AND s.id_bod IS NOT NULL`, o)
		add(gate{"speeches_with_id_bod_pct", pct(bod, n), fmt.Sprintf("≥ %v", bodTarget[o]), pass(pct(bod, n) >= bodTarget[o])})
		add(gate{"speeches_with_id_tisk_pct", pct(one(db, `SELECT count(*) `+sp+` AND s.id_tisk IS NOT NULL`, o), n), "measure", nil})
		add(gate{"mp_speeches_with_club_pct", pct(one(db, `SELECT count(*) `+sp+` AND s.role = 'mp' AND s.id_klub IS NOT NULL`, o),
			one(db, `SELECT count(*) `+sp+` AND s.role = 'mp'`, o)), "measure", nil})
		wj := one(db, `SELECT count(*) FROM speech s JOIN part p USING(id_steno) WHERE p.obdobi = ? AND instr(s.text, char(8288)) > 0`, o)
		add(gate{"u2060_in_text", wj, "0", pass(wj == 0)})
		add(gate{"parts_with_audio_window_pct", pct(one(db, `SELECT count(*) FROM part WHERE obdobi = ? AND audio_window IS NOT NULL`, o), parts), "measure", nil})
		roles, _ := queryRows(db, `SELECT s.role, count(*) AS n `+sp+` GROUP BY 1 ORDER BY 2 DESC`, o)
		druh, _ := queryRows(db, `SELECT coalesce(r.druh,'null') AS druh, count(*) AS n FROM psp.rec r JOIN psp.steno t USING(id_steno) WHERE t.id_org = ? GROUP BY 1`, org)
		out[o] = map[string]any{"gates": gates, "roles": roles, "rec_druh_fill_o9": druh}
	}
	var dur sql.NullString
	db.QueryRow(`SELECT stats FROM run WHERE kind = 'parse' AND finished_at IS NOT NULL ORDER BY id DESC LIMIT 1`).Scan(&dur)
	var last map[string]any
	_ = json.Unmarshal([]byte(dur.String), &last)
	out["last_parse_run"] = last
	out["all_gates_pass"] = allPass
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
	if err := writeJSON(P("recon", "base_quality.json"), out); err != nil {
		return err
	}
	if !allPass {
		return fmt.Errorf("quality gates failed (see recon/base_quality.json)")
	}
	return nil
}

// surnameCheck counts resolved speeches (excluding continuations, whose label is copied)
// whose label contains the person's surname from osoby.
func surnameCheck(db *sql.DB, obdobi string) (ok, total float64, err error) {
	rows, err := db.Query(`SELECT s.label, coalesce(o.prijmeni,'') FROM speech s JOIN part p USING(id_steno)
		JOIN psp.osoby o ON o.id_osoba = s.id_osoba
		WHERE p.obdobi = ? AND s.id_source IN ('href','aname','order')`, obdobi)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var label, sur string
		rows.Scan(&label, &sur)
		total++
		if labelHasSurname(label, norm.Fold(strings.ToLower(sur))) {
			ok++
		}
	}
	return ok, total, rows.Err()
}
