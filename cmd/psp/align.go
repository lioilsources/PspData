package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"pspdata/internal/pspurl"
)

func init() {
	register("align", "align [--obdobi 2021ps,2025ps]: class V – stance in debate vs. the final vote (plan 1, §11.4) → alignment, recon/uc36_alignment.json", runAlign)
	register("agg", "agg: weekly metrics per club and for the whole chamber (plan 1, §11.7) → agg_week", runAgg)
}

// voteLabel maps a stance and a vote letter to a class V label.
func voteLabel(stance, vote string) string {
	switch vote {
	case "C", "K":
		return "abstained"
	case "F", "@", "M", "W", "":
		return "not_voted"
	}
	against := vote == "B" || vote == "N"
	switch {
	case stance == "for" && vote == "A", stance == "against" && against:
		return "match"
	case stance == "for" && against, stance == "against" && vote == "A":
		return "differ"
	}
	return "unclear"
}

type stanceObs struct {
	label   string
	conf    float64
	date    string
	reading int64
	utt     int64
}

func runAlign(args []string) error {
	obd := "2021ps,2025ps"
	if len(args) == 2 && args[0] == "--obdobi" {
		obd = args[1]
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "align", "", "")
	if err != nil {
		return err
	}
	report := map[string]map[string]int{}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, o := range splitList(obd) {
		org := pspurl.OrgByPeriod[o]
		counts := map[string]int{}
		// current stances of persons towards prints, with date and reading
		rows, err := tx.Query(`SELECT s1.id_osoba, st.id_tisk, st.label, st.confidence, p.date, coalesce(s1.reading,0), st.utterance
			FROM stance st JOIN speech s1 ON s1.id = st.utterance JOIN part p ON p.id_steno = s1.id_steno
			WHERE st.superseded_by IS NULL AND p.obdobi = ? AND s1.id_osoba IS NOT NULL`, o)
		if err != nil {
			return err
		}
		type pair struct{ osoba, tisk int64 }
		obs := map[pair][]stanceObs{}
		for rows.Next() {
			var pr pair
			var so stanceObs
			if err := rows.Scan(&pr.osoba, &pr.tisk, &so.label, &so.conf, &so.date, &so.reading, &so.utt); err != nil {
				rows.Close()
				return err
			}
			obs[pr] = append(obs[pr], so)
		}
		rows.Close()
		var pairs []pair
		for p := range obs {
			pairs = append(pairs, p)
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].osoba != pairs[j].osoba {
				return pairs[i].osoba < pairs[j].osoba
			}
			return pairs[i].tisk < pairs[j].tisk
		})
		for _, pr := range pairs {
			var idHlas sql.NullInt64
			var voteDate sql.NullString
			var voteReading sql.NullInt64
			tx.QueryRow(`SELECT f.id_hlasovani, f.date, vt.id_typ FROM psp.x_final_vote f LEFT JOIN psp.x_vote_tisk vt ON vt.id_hlasovani = f.id_hlasovani AND vt.id_tisk = f.id_tisk
				WHERE f.id_tisk = ?`, pr.tisk).Scan(&idHlas, &voteDate, &voteReading)
			if !idHlas.Valid {
				counts["no_final_vote"]++
				continue
			}
			// is the person an MP of the period?
			var idPoslanec sql.NullInt64
			tx.QueryRow(`SELECT id_poslanec FROM psp.poslanec WHERE id_osoba = ? AND id_obdobi = ?`, pr.osoba, org).Scan(&idPoslanec)
			if !idPoslanec.Valid {
				counts["not_mp"]++
				continue
			}
			var vote sql.NullString
			tx.QueryRow(`SELECT vysledek FROM psp.hl_poslanec WHERE id_hlasovani = ? AND id_poslanec = ?`, idHlas.Int64, idPoslanec.Int64).Scan(&vote)
			// explicit stance: latest for/against with confidence ≥ 0.8 not after the vote;
			// the same reading as the vote wins
			var best *stanceObs
			for i := range obs[pr] {
				so := &obs[pr][i]
				if (so.label != "for" && so.label != "against") || so.conf < 0.8 || so.date > voteDate.String {
					continue
				}
				sameNew := voteReading.Valid && so.reading == voteReading.Int64
				sameBest := best != nil && voteReading.Valid && best.reading == voteReading.Int64
				if best == nil || (sameNew && !sameBest) || (sameNew == sameBest && so.date > best.date) {
					best = so
				}
			}
			label := "unclear"
			var st, sDate sql.NullString
			var sRead, utt sql.NullInt64
			if best != nil {
				label = voteLabel(best.label, vote.String)
				st = sql.NullString{String: best.label, Valid: true}
				sDate = sql.NullString{String: best.date, Valid: true}
				sRead = sql.NullInt64{Int64: best.reading, Valid: best.reading > 0}
				utt = sql.NullInt64{Int64: best.utt, Valid: true}
			} else if vote.String == "C" || vote.String == "K" || vote.String == "F" || vote.String == "@" || vote.String == "M" || vote.String == "W" {
				label = voteLabel("", vote.String)
			}
			var klub sql.NullInt64
			tx.QueryRow(`SELECT id_klub FROM psp.x_klub WHERE id_osoba = ? AND id_obdobi = ? AND ? BETWEEN od AND do LIMIT 1`, pr.osoba, org, voteDate.String).Scan(&klub)
			if _, err := tx.Exec(`UPDATE alignment SET superseded_by = ? WHERE id_osoba = ? AND id_tisk = ? AND superseded_by IS NULL AND run_id <> ?`, run, pr.osoba, pr.tisk, run); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO alignment (id_osoba, id_tisk, id_hlasovani, vote, utterance, stance, stance_date, stance_reading, vote_date, label, id_klub, run_id)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, pr.osoba, pr.tisk, idHlas, vote, utt, st, sDate, sRead, voteDate, label, klub, run); err != nil {
				return err
			}
			counts[label]++
		}
		report[o] = counts
		slog.Info("align", "obdobi", o, "counts", counts)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := writeJSON(P("recon", "uc36_alignment.json"), map[string]any{"counts": report, "run_id": run,
		"note": "pairs = (person, print) with a stance row; labels per plan 1 §11.4; not_mp = speaker is not an MP of the period"}); err != nil {
		return err
	}
	b, _ := json.Marshal(report)
	fmt.Println(string(b))
	return finishRun(db, run, report)
}

// ---- aggregation ------------------------------------------------------------------

func isoWeek(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	y, w := t.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

type aggKey struct {
	week string
	klub int64
}

func runAgg(args []string) error {
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "agg", "", "")
	if err != nil {
		return err
	}
	val := map[aggKey]map[string]float64{}
	add := func(week string, klub int64, metric string, v float64) {
		keys := []aggKey{{week, 0}}
		if klub > 0 {
			keys = append(keys, aggKey{week, klub})
		}
		for _, k := range keys {
			if val[k] == nil {
				val[k] = map[string]float64{}
			}
			val[k][metric] += v
		}
	}
	// speeches, coverage
	rows, err := db.Query(`SELECT p.date, coalesce(s.id_klub,0), s.chars, s.id_osoba IS NOT NULL, s.id_tisk IS NOT NULL
		FROM speech s JOIN part p USING(id_steno) WHERE s.id_source <> 'none'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var date string
		var klub int64
		var chars float64
		var hasOsoba, hasTisk bool
		rows.Scan(&date, &klub, &chars, &hasOsoba, &hasTisk)
		w := isoWeek(date)
		add(w, klub, "speeches", 1)
		add(w, klub, "chars", chars)
		if hasOsoba {
			add(w, klub, "_speaker", 1)
		}
		if hasTisk {
			add(w, klub, "_print", 1)
		}
	}
	rows.Close()
	// statements and class A verdicts (current runs only)
	rows, err = db.Query(`SELECT p.date, coalesce(s.id_klub,0), st.kind, coalesce(st.class,''),
		coalesce((SELECT v.label FROM verdict v WHERE v.statement_id = st.id AND v.superseded_by IS NULL ORDER BY v.run_id DESC LIMIT 1),'')
		FROM statement st JOIN speech s ON s.id = st.speech_id JOIN part p USING(id_steno)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var date, kind, class, verdict string
		var klub int64
		rows.Scan(&date, &klub, &kind, &class, &verdict)
		w := isoWeek(date)
		add(w, klub, "statements", 1)
		if kind == "fact" {
			add(w, klub, "statements_fact", 1)
		}
		switch class {
		case "A":
			add(w, klub, "class_a", 1)
			if verdict == "supported" || verdict == "refuted" || verdict == "unverifiable" {
				add(w, klub, "a_"+verdict, 1)
			}
		case "B":
			add(w, klub, "class_b", 1)
		}
	}
	rows.Close()
	// class V by week of the vote and club at the vote
	rows, err = db.Query(`SELECT vote_date, coalesce(id_klub,0), label FROM alignment WHERE superseded_by IS NULL AND vote_date IS NOT NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var date, label string
		var klub int64
		rows.Scan(&date, &klub, &label)
		w := isoWeek(date)
		add(w, klub, "v_"+label, 1)
		add(w, klub, "_v", 1)
	}
	rows.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM agg_week`); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT INTO agg_week (week, id_klub, metric, value, n) VALUES (?,?,?,?,?)`)
	if err != nil {
		return err
	}
	n := 0
	for k, m := range val {
		sp := m["speeches"]
		put := func(metric string, v, den float64) error {
			n++
			_, err := ins.Exec(k.week, k.klub, metric, v, int64(den))
			return err
		}
		for _, metric := range []string{"speeches", "chars", "statements", "statements_fact", "class_a", "class_b"} {
			if err := put(metric, m[metric], sp); err != nil {
				return err
			}
		}
		for _, metric := range []string{"a_supported", "a_refuted", "a_unverifiable"} {
			if err := put(metric, m[metric], m["class_a"]); err != nil {
				return err
			}
		}
		for _, metric := range []string{"v_match", "v_differ", "v_abstained", "v_not_voted", "v_unclear"} {
			if err := put(metric, m[metric], m["_v"]); err != nil {
				return err
			}
		}
		if sp > 0 {
			if err := put("coverage_speaker", m["_speaker"]/sp, sp); err != nil {
				return err
			}
			if err := put("coverage_print", m["_print"]/sp, sp); err != nil {
				return err
			}
		}
	}
	ins.Close()
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("agg", "rows", n, "cells", len(val))
	return finishRun(db, run, map[string]int{"rows": n})
}
