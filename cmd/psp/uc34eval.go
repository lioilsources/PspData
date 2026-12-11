package main

import (
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pspdata/internal/cite"
	"pspdata/internal/norm"
	"pspdata/internal/steno"
)

func init() {
	register("uc34-eval", "uc34-eval [--n 1000]: quote gates of plan 1 §8.6 → recon/uc34_eval.json", runUC34Eval)
}

type quoteCase struct {
	speechID int64
	text     string
}

// sampleSpans draws n spans of 12–40 words from indexed speeches.
func sampleSpans(db *sql.DB, rng *rand.Rand, n int) ([]quoteCase, error) {
	rows, err := db.Query(`SELECT DISTINCT speech_id FROM passage ORDER BY speech_id`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	var out []quoteCase
	for len(out) < n && len(ids) > 0 {
		id := ids[rng.Intn(len(ids))]
		var text string
		if err := db.QueryRow(`SELECT text FROM speech WHERE id = ?`, id).Scan(&text); err != nil {
			return nil, err
		}
		if q, ok := spanOf(text, rng); ok {
			out = append(out, quoteCase{id, q})
		}
	}
	return out, nil
}

// spanOf returns a random run of 12–40 tokens as the original substring (without notes).
func spanOf(text string, rng *rand.Rand) (string, bool) {
	ts := norm.Tokens(text)
	if len(ts) < 14 {
		return "", false
	}
	k := 12 + rng.Intn(29)
	if k > len(ts) {
		k = len(ts)
	}
	i := rng.Intn(len(ts) - k + 1)
	rs := []rune(text)
	s := string(rs[ts[i].Start:ts[i+k-1].End])
	if strings.Contains(s, "(") || strings.Contains(s, ")") {
		return "", false // spans across stenographer notes are tested separately
	}
	return s, true
}

// typographic noise: word joiners, other quote and dash forms, doubled spaces.
func typoNoise(s string, rng *rand.Rand) string {
	wj := string(rune(0x2060))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '„', '“', '"':
			b.WriteString([]string{"\"", "«", "”"}[rng.Intn(3)])
			continue
		case '–', '-':
			b.WriteString([]string{"-", "—", "−"}[rng.Intn(3)])
			continue
		case ' ':
			if rng.Intn(4) == 0 {
				b.WriteString("  ")
				continue
			}
		}
		b.WriteRune(r)
		if rng.Intn(25) == 0 {
			b.WriteString(wj)
		}
	}
	return b.String()
}

var spoken = map[string]string{"teď": "teďka", "tedy": "teda", "jsem": "sem", "jsme": "sme", "jestli": "esli", "takže": "takžé",
	"dva": "2", "tři": "3", "čtyři": "4", "pět": "5", "deset": "10", "sto": "100", "jedna": "1", "dvě": "2", "jeden": "1"}

// spokenNoise rewrites about 20 % of words in a spoken way.
func spokenNoise(s string, rng *rand.Rand) string {
	words := strings.Fields(s)
	n := len(words) / 5
	if n == 0 {
		n = 1
	}
	for _, i := range rng.Perm(len(words))[:n] {
		w := words[i]
		lw := strings.ToLower(strings.Trim(w, ".,;:!?"))
		switch {
		case spoken[lw] != "":
			words[i] = spoken[lw]
		case strings.HasSuffix(lw, "ji") && len([]rune(lw)) > 4:
			words[i] = strings.TrimSuffix(lw, "ji") + "ju"
		case strings.HasSuffix(lw, "ý") && len([]rune(lw)) > 4:
			words[i] = strings.TrimSuffix(lw, "ý") + "ej"
		default:
			words[i] = "jakoby " + w // filler word inserted
		}
	}
	return strings.Join(words, " ")
}

func sameText(db *sql.DB, got int64, want int64, quote string) bool {
	if got == want {
		return true
	}
	var text string
	if db.QueryRow(`SELECT text FROM speech WHERE id = ?`, got).Scan(&text) != nil {
		return false
	}
	return cite.MatchText(quote, text).Match == "exact"
}

func runUC34Eval(args []string) error {
	n := 1000
	if len(args) == 2 && args[0] == "--n" {
		fmt.Sscan(args[1], &n)
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	rng := rand.New(rand.NewSource(34))
	cases, err := sampleSpans(db, rng, n)
	if err != nil {
		return err
	}
	var lat []time.Duration
	type tally struct{ total, ok int }
	res := map[string]*tally{"exact": {}, "typo_exact": {}, "spoken_found": {}, "foreign_not_found": {}}
	var fails []map[string]any
	failN := map[string]int{}
	check := func(kind, q string, want int64, okFn func(cite.Result) bool) error {
		t0 := time.Now()
		r, err := cite.Find(db, q)
		if err != nil {
			return err
		}
		lat = append(lat, time.Since(t0))
		res[kind].total++
		if okFn(r) {
			res[kind].ok++
		} else if failN[kind] < 20 {
			failN[kind]++
			fails = append(fails, map[string]any{"kind": kind, "quote": q, "want": want, "got": r.SpeechID, "match": r.Match, "score": r.Score})
		}
		return nil
	}
	for _, c := range cases {
		c := c
		if err := check("exact", c.text, c.speechID, func(r cite.Result) bool {
			return r.Match == "exact" && sameText(db, r.SpeechID, c.speechID, c.text)
		}); err != nil {
			return err
		}
		if err := check("typo_exact", typoNoise(c.text, rng), c.speechID, func(r cite.Result) bool {
			return r.Match == "exact" && sameText(db, r.SpeechID, c.speechID, c.text)
		}); err != nil {
			return err
		}
		if err := check("spoken_found", spokenNoise(c.text, rng), c.speechID, func(r cite.Result) bool {
			return (r.Match == "exact" || r.Match == "found") && sameText(db, r.SpeechID, c.speechID, c.text)
		}); err != nil {
			return err
		}
	}
	foreign, err := foreignSpans(rng, 200)
	if err != nil {
		return err
	}
	for _, q := range foreign {
		if err := check("foreign_not_found", q, 0, func(r cite.Result) bool { return r.Match == "not_found" }); err != nil {
			return err
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	p95 := lat[len(lat)*95/100]
	rate := func(k string) float64 { return pct(float64(res[k].ok), float64(res[k].total)) }
	gates := []gate{
		{"exact_correct_speech_pct", rate("exact"), "100", pass(rate("exact") == 100)},
		{"typographic_noise_exact_pct", rate("typo_exact"), "100", pass(rate("typo_exact") == 100)},
		{"spoken_found_correct_speech_pct", rate("spoken_found"), "≥ 95", pass(rate("spoken_found") >= 95)},
		{"foreign_period_not_found_pct", rate("foreign_not_found"), "≥ 98", pass(rate("foreign_not_found") >= 98)},
		{"p95_query_ms_this_machine", float64(p95.Milliseconds()), "< 300 (2 cores)", pass(p95 < 300*time.Millisecond)},
	}
	host, _ := os.Hostname()
	out := map[string]any{"gates": gates, "counts": res, "failures_sample": fails, "seed": 34, "host_cores_note": "measured on " + host,
		"foreign_source": "2017ps parts from raw/steno_sample (outside the index), non-chair speeches of at least 200 characters"}
	if err := writeJSON(P("recon", "uc34_eval.json"), out); err != nil {
		return err
	}
	return printJSON(map[string]any{"gates": gates})
}

// foreignSpans takes spans from 2017ps sample parts, which are outside the index.
func foreignSpans(rng *rand.Rand, n int) ([]string, error) {
	files, _ := filepath.Glob(P("raw", "steno_sample", "2017ps", "*schuz", "s*.htm"))
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no 2017ps sample parts under raw/steno_sample")
	}
	var out []string
	for tries := 0; len(out) < n && tries < n*20; tries++ {
		b, err := os.ReadFile(files[rng.Intn(len(files))])
		if err != nil {
			return nil, err
		}
		p := steno.ParsePart(b)
		if len(p.Speeches) == 0 {
			continue
		}
		s := p.Speeches[rng.Intn(len(p.Speeches))]
		// like the index: no chairing and no short procedural turns
		if roleFromLabel(s.Label) == "chair" || len([]rune(s.Text)) < 200 {
			continue
		}
		if q, ok := spanOf(norm.Clean(s.Text), rng); ok {
			out = append(out, q)
		}
	}
	return out, nil
}
