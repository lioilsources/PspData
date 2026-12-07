package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UC36 §8.2 (plan 2): training data for the distilled stance classifier. The student sees
// what the teacher saw (agenda item, print, speech text), never the speaker or the club.

func init() {
	register("stance", "stance export: teacher labels for distillation (plan 2, §8.2) → $PSP_DATA/stance/data.jsonl", runStance)
}

func runStance(args []string) error {
	if len(args) == 0 || args[0] != "export" {
		return fmt.Errorf("usage: psp stance export [--out F] [--max-chars 5000]")
	}
	fs := flag.NewFlagSet("stance export", flag.ContinueOnError)
	out := fs.String("out", P("stance", "data.jsonl"), "output")
	maxChars := fs.Int("max-chars", 5000, "speech text cap (runes)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	type row struct {
		utt, tisk  int64
		label      string
		conf       float64
		obdobi     string
		schuze     int
		bod        sql.NullInt64
		klub       sql.NullInt64
		gold       sql.NullString
		judgeLabel sql.NullString
	}
	rows, err := db.Query(`SELECT st.utterance, st.id_tisk, st.label, st.confidence, p.obdobi, p.schuze, s.id_bod, s.id_klub, g.label, sv.label
		FROM stance st JOIN speech s ON s.id = st.utterance JOIN part p USING(id_steno)
		LEFT JOIN gold g ON g.kind = 'stance' AND g.item = CAST(st.utterance AS TEXT)
		LEFT JOIN silver sv ON sv.kind = 'stance' AND sv.item = CAST(st.utterance AS TEXT)
		WHERE st.superseded_by IS NULL ORDER BY st.utterance, st.id_tisk`)
	if err != nil {
		return err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.utt, &r.tisk, &r.label, &r.conf, &r.obdobi, &r.schuze, &r.bod, &r.klub, &r.gold, &r.judgeLabel); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	st := map[string]int{}
	for _, r := range all {
		var sb strings.Builder
		trows, err := db.Query(`SELECT text FROM speech WHERE utterance = ? ORDER BY id`, r.utt)
		if err != nil {
			return err
		}
		for trows.Next() {
			var t string
			trows.Scan(&t)
			sb.WriteString(t)
			sb.WriteString("\n")
		}
		trows.Close()
		text := truncateRunes(strings.TrimSpace(sb.String()), *maxChars)
		input := "Bod: " + agendaName(db, r.bod) + "\nTisk: " + printName(db, sql.NullInt64{Int64: r.tisk, Valid: true}) + "\n\n" + text
		split := "train"
		switch {
		case r.gold.Valid:
			split = "gold" // never trained on
		case r.obdobi == "2025ps":
			split = "test-B"
		case meetingBucket(r.obdobi, r.schuze) == "test" || meetingBucket(r.obdobi, r.schuze) == "dev":
			split = "test-A" // 8 % of meetings by hash; ≈ the plan's 10 %
		case stanceDevBucket(r.obdobi, r.schuze):
			split = "dev"
		}
		// weak for/against are left out of training only (§8.2)
		useTrain := !((r.label == "for" || r.label == "against") && r.conf < 0.8)
		if split == "train" && !useTrain {
			st["train_dropped_low_confidence"]++
			continue
		}
		st[split]++
		rec := map[string]any{"utterance": r.utt, "id_tisk": r.tisk, "input": input, "label": r.label, "confidence": r.conf,
			"split": split, "obdobi": r.obdobi}
		if r.gold.Valid {
			rec["gold"] = r.gold.String
			if r.klub.Valid {
				rec["id_klub"] = r.klub.Int64 // only for the per-club spread on gold, never a model input
			}
		}
		if r.judgeLabel.Valid {
			rec["judge"] = r.judgeLabel.String
		}
		if err := enc.Encode(rec); err != nil {
			return err
		}
	}
	fmt.Printf("stance rows %v → %s\n", st, *out)
	return writeJSON(P("stance", "data_stats.json"), st)
}

// stanceDevBucket puts ~5 % of the remaining training meetings into dev.
func stanceDevBucket(obdobi string, schuze int) bool {
	return meetingBucket(obdobi+"/dev", schuze) == "test" || (meetingBucket(obdobi+"/dev", schuze) == "dev" && schuze%4 == 0)
}
