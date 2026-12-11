package main

import (
	"database/sql"
	"encoding/csv"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

func init() {
	register("eval", "eval sample|sheet|import|score|list: gold samples and blind annotation sheets (plan 1, §11.6)", runEval)
}

// evalDir holds samples and sheets; they are part of the repository (public data only).
func evalDir() string { return envOr("PSP_EVAL_DIR", "eval") }

func runEval(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp eval sample|sheet|import|score|list")
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	switch args[0] {
	case "sample":
		return evalSample(db, args[1:])
	case "sheet":
		return evalSheet(db, args[1:])
	case "import":
		return evalImport(db, args[1:])
	case "score":
		return evalScore(db)
	case "list":
		return evalList(db)
	}
	return fmt.Errorf("unknown eval subcommand %q", args[0])
}

// evalSample draws units with a print, the same number per club, spread over lengths.
func evalSample(db *sql.DB, args []string) error {
	fs := flag.NewFlagSet("eval sample", flag.ContinueOnError)
	n := fs.Int("n", 600, "units")
	seed := fs.Int64("seed", 36, "seed")
	// 2025ps only keeps the sample out of the student's training data (plan 2, §11: train ends with 2021ps)
	obd := fs.String("obdobi", "2021ps,2025ps", "comma-separated periods")
	if err := fs.Parse(args); err != nil {
		return err
	}
	units, err := loadUnits(db, strings.Split(*obd, ","), "")
	if err != nil {
		return err
	}
	byKlub := map[int64][]unit{}
	var klubs []int64
	for _, u := range units {
		if !u.idTisk.Valid || u.role == "chair" {
			continue
		}
		k := u.idKlub.Int64
		if _, ok := byKlub[k]; !ok {
			klubs = append(klubs, k)
		}
		byKlub[k] = append(byKlub[k], u)
	}
	sort.Slice(klubs, func(i, j int) bool { return klubs[i] < klubs[j] })
	rng := rand.New(rand.NewSource(*seed))
	for _, k := range klubs {
		s := byKlub[k]
		// spread over length: sort by chars, then shuffle within deciles
		sort.Slice(s, func(i, j int) bool { return s[i].chars < s[j].chars })
		rng.Shuffle(len(s), func(i, j int) {
			if i/(len(s)/10+1) == j/(len(s)/10+1) {
				s[i], s[j] = s[j], s[i]
			}
		})
	}
	var picked []unit
	per := *n / len(klubs)
	for _, k := range klubs {
		s := byKlub[k]
		step := float64(len(s)) / float64(per)
		for i := 0; i < per && i < len(s); i++ {
			picked = append(picked, s[int(float64(i)*step)])
		}
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].utterance < picked[j].utterance })
	if err := os.MkdirAll(evalDir(), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, u := range picked {
		fmt.Fprintln(&b, u.utterance)
	}
	path := filepath.Join(evalDir(), "sample_stance.txt")
	fmt.Printf("%d units (%d clubs × %d) → %s\n", len(picked), len(klubs), per, path)
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func readSample() ([]int64, error) {
	b, err := os.ReadFile(filepath.Join(evalDir(), "sample_stance.txt"))
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, l := range strings.Fields(string(b)) {
		var id int64
		fmt.Sscan(l, &id)
		out = append(out, id)
	}
	return out, nil
}

type stanceRow struct {
	utt          int64
	batch, judge string
}

func stanceLabelsFor(db *sql.DB, ids []int64, batchOnly bool) ([]stanceRow, error) {
	var out []stanceRow
	for _, id := range ids {
		r := stanceRow{utt: id}
		db.QueryRow(`SELECT label FROM stance WHERE utterance = ? AND superseded_by IS NULL ORDER BY run_id DESC LIMIT 1`, id).Scan(&r.batch)
		db.QueryRow(`SELECT label FROM silver WHERE kind = 'stance' AND item = ?`, fmt.Sprint(id)).Scan(&r.judge)
		if r.batch != "" && (r.judge != "" || batchOnly) {
			out = append(out, r)
		}
	}
	return out, nil
}

// evalSheet writes the blind annotation sheet: 100 units where batch and judge disagree,
// 100 random where they agree. No model labels in the sheet.
func evalSheet(db *sql.DB, args []string) error {
	fs := flag.NewFlagSet("eval sheet", flag.ContinueOnError)
	// 2025ps has no judge labels: -random N takes N units with a batch label, stratified by the sample order
	random := fs.Int("random", 0, "units with only a batch label (no judge needed)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ids, err := readSample()
	if err != nil {
		return fmt.Errorf("run psp eval sample first: %w", err)
	}
	rows, err := stanceLabelsFor(db, ids, *random > 0)
	if err != nil {
		return err
	}
	var dis, agr []stanceRow
	for _, r := range rows {
		if r.batch == r.judge {
			agr = append(agr, r)
		} else {
			dis = append(dis, r)
		}
	}
	rng := rand.New(rand.NewSource(136))
	if *random > 0 {
		dis, agr = nil, rows
		rng.Shuffle(len(agr), func(i, j int) { agr[i], agr[j] = agr[j], agr[i] })
		if len(agr) > *random {
			agr = agr[:*random]
		}
	}
	rng.Shuffle(len(dis), func(i, j int) { dis[i], dis[j] = dis[j], dis[i] })
	rng.Shuffle(len(agr), func(i, j int) { agr[i], agr[j] = agr[j], agr[i] })
	if len(dis) > 100 {
		dis = dis[:100]
	}
	if len(agr) > 100 && *random == 0 {
		agr = agr[:100]
	}
	sel := append(append([]stanceRow{}, dis...), agr...)
	rng.Shuffle(len(sel), func(i, j int) { sel[i], sel[j] = sel[j], sel[i] })
	path := filepath.Join(evalDir(), "sheet_stance.csv")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"item", "date", "agenda", "print", "excerpt", "url", "gold_label", "note"})
	for _, r := range sel {
		var date, url, role string
		var bod, tisk sql.NullInt64
		db.QueryRow(`SELECT p.date, p.url, s.role, s.id_bod, s.id_tisk FROM speech s JOIN part p USING(id_steno) WHERE s.id = ?`, r.utt).Scan(&date, &url, &role, &bod, &tisk)
		var texts []string
		trs, _ := db.Query(`SELECT text FROM speech WHERE utterance = ? ORDER BY id`, r.utt)
		for trs.Next() {
			var t string
			trs.Scan(&t)
			texts = append(texts, t)
		}
		trs.Close()
		ex := strings.Join(texts, "\n")
		if utf8.RuneCountInString(ex) > 1500 {
			ex = string([]rune(ex)[:1500]) + " …"
		}
		w.Write([]string{fmt.Sprint(r.utt), date, agendaName(db, bod), printName(db, tisk), ex, url, "", ""})
	}
	w.Flush()
	fmt.Printf("sheet: %d disagreements + %d agreements → %s (gold_label: for|against|conditional|neutral|unclear|none)\n", len(dis), len(agr), path)
	return w.Error()
}

func evalImport(db *sql.DB, args []string) error {
	path := filepath.Join(evalDir(), "sheet_stance.csv")
	if len(args) > 0 {
		path = args[0]
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return err
	}
	kind := "stance"
	if strings.Contains(filepath.Base(path), "classA") {
		kind = "classA"
	}
	n := 0
	now := time.Now().UTC().Format(time.RFC3339)
	for i, r := range recs {
		if i == 0 || len(r) < 7 {
			continue
		}
		label := strings.TrimSpace(r[len(r)-2])
		if label == "" {
			continue
		}
		if kind == "stance" && !stanceLabels[label] {
			return fmt.Errorf("row %d: unknown label %q", i+1, label)
		}
		if _, err := db.Exec(`INSERT OR REPLACE INTO gold (kind, item, label, note, annotated_at) VALUES (?,?,?,?,?)`, kind, r[0], label, r[len(r)-1], now); err != nil {
			return err
		}
		n++
	}
	fmt.Printf("imported %d gold labels (%s)\n", n, kind)
	return nil
}

// evalScore computes the publication gates of plan 1 §4.3 from gold labels.
func evalScore(db *sql.DB) error {
	type acc struct{ ok, n float64 }
	stance := acc{}
	byKlub := map[string]*acc{}
	differ := acc{}
	agreeBatchJudge := acc{}
	rows, err := db.Query(`SELECT g.item, g.label, coalesce(st.label,''), coalesce(sv.label,''), coalesce(o.zkratka,'?')
		FROM gold g LEFT JOIN stance st ON st.utterance = CAST(g.item AS INTEGER) AND st.superseded_by IS NULL
		LEFT JOIN silver sv ON sv.kind = 'stance' AND sv.item = g.item
		LEFT JOIN speech s ON s.id = CAST(g.item AS INTEGER) LEFT JOIN psp.organy o ON o.id_organ = s.id_klub
		WHERE g.kind = 'stance'`)
	if err != nil {
		return err
	}
	type goldRow struct{ item, gold string }
	var golds []goldRow
	for rows.Next() {
		var item, gold, batch, judge, klub string
		rows.Scan(&item, &gold, &batch, &judge, &klub)
		golds = append(golds, goldRow{item, gold})
		if batch == "for" || batch == "against" {
			stance.n++
			if byKlub[klub] == nil {
				byKlub[klub] = &acc{}
			}
			byKlub[klub].n++
			if batch == gold {
				stance.ok++
				byKlub[klub].ok++
			}
		}
		if batch != "" && judge != "" {
			agreeBatchJudge.n++
			if batch == judge {
				agreeBatchJudge.ok++
			}
		}
	}
	rows.Close()
	// differ precision: alignment rows whose stance utterance has a gold label
	drows, err := db.Query(`SELECT a.stance, g.label FROM alignment a JOIN gold g ON g.kind = 'stance' AND g.item = CAST(a.utterance AS TEXT)
		WHERE a.superseded_by IS NULL AND a.label = 'differ'`)
	if err != nil {
		return err
	}
	for drows.Next() {
		var st, gold string
		drows.Scan(&st, &gold)
		differ.n++
		if st == gold {
			differ.ok++
		}
	}
	drows.Close()
	p := func(a acc) any {
		if a.n == 0 {
			return nil
		}
		return round2(a.ok / a.n)
	}
	perKlub := map[string]any{}
	for k, a := range byKlub {
		perKlub[k] = map[string]any{"precision": p(*a), "n": a.n}
	}
	gates := map[string]any{
		"stance_for_against_precision": p(stance), "stance_n": stance.n,
		"differ_precision": p(differ), "differ_n": differ.n,
		"publish_differ": differ.n >= 20 && differ.ok/differ.n >= 0.90,
	}
	out := map[string]any{"gold_items": len(golds), "gates": gates, "stance_precision_by_club": perKlub,
		"batch_vs_judge_agreement": p(agreeBatchJudge), "batch_vs_judge_n": agreeBatchJudge.n}
	if err := writeJSON(P("recon", "uc36_eval.json"), out); err != nil {
		return err
	}
	if err := writeJSON(P("recon", "publication_gates.json"), gates); err != nil {
		return err
	}
	return printJSON(out)
}

// evalList prints differ items for internal review (they stay off the public web until
// the gate in recon/publication_gates.json opens).
func evalList(db *sql.DB) error {
	rows, err := db.Query(`SELECT a.id_osoba, a.id_tisk, a.stance, a.vote, a.stance_date, a.vote_date, a.utterance, coalesce(p.url,'')
		FROM alignment a LEFT JOIN speech s ON s.id = a.utterance LEFT JOIN part p USING(id_steno)
		WHERE a.superseded_by IS NULL AND a.label = 'differ' ORDER BY a.vote_date DESC LIMIT 200`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var osoba, tisk, utt int64
		var st, vote, sd, vd, url string
		rows.Scan(&osoba, &tisk, &st, &vote, &sd, &vd, &utt, &url)
		fmt.Printf("osoba=%d tisk=%d stance=%s (%s) vote=%s (%s) %s\n", osoba, tisk, st, sd, vote, vd, url)
	}
	return rows.Err()
}
