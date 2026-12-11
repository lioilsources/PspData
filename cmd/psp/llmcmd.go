package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"pspdata/internal/llm"
	"pspdata/internal/norm"
	"pspdata/internal/quote"
)

func init() {
	register("llm", "llm export --kind extract|judge|struct|paraphrase … | run --in F --out G | import G --in F | sync --api URL", runLLM)
}

const chunkMax = 3500 // with extract-v1 and 1200 answer tokens this fits a 4096-token context

// segment maps a part of a chunk back to a speech.
type segment struct {
	SpeechID int64 `json:"speech_id"`
	Start    int   `json:"start"`  // rune offset in speech.text
	End      int   `json:"end"`    // rune offset in speech.text
	Offset   int   `json:"offset"` // rune offset in the chunk
}

type unitMeta struct {
	Utterance int64     `json:"utterance"`
	Chunk     int       `json:"chunk"`
	Obdobi    string    `json:"obdobi"`
	Date      string    `json:"date"`
	Role      string    `json:"role"`
	IDTisk    int64     `json:"id_tisk,omitempty"`
	IDKlub    int64     `json:"id_klub,omitempty"`
	Reading   int64     `json:"reading,omitempty"`
	Agenda    string    `json:"agenda"`
	Print     string    `json:"print,omitempty"`
	Segments  []segment `json:"segments"`
}

var roleCz = map[string]string{"mp": "poslanec", "government": "člen vlády", "chair": "předsedající", "other": "jiný řečník"}

func runLLM(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp llm export|run|import …")
	}
	switch args[0] {
	case "export":
		return llmExport(args[1:])
	case "run":
		return llmRun(args[1:])
	case "import":
		return llmImport(args[1:])
	case "sync":
		return llmSync(args[1:])
	}
	return fmt.Errorf("unknown llm subcommand %q", args[0])
}

func llmRun(args []string) error {
	fs := flag.NewFlagSet("llm run", flag.ContinueOnError)
	in := fs.String("in", "", "input JSONL")
	out := fs.String("out", "", "output JSONL (appended, resumable)")
	conc := fs.Int("concurrency", 256, "parallel requests")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := llm.NewFromEnv()
	if err != nil {
		return err
	}
	// SIGTERM (qctl preemption) stops feeding; finished lines are already on disk
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	st, err := llm.Run(ctx, c, *in, *out, *conc)
	slog.Info("llm run finished", "model", c.Model, "stats", st)
	b, _ := json.Marshal(map[string]any{"model": c.Model, "in": *in, "stats": st,
		"items_per_hour": float64(st.Done) / st.Seconds * 3600, "in_tok_per_s": float64(st.PromptTokens) / st.Seconds, "out_tok_per_s": float64(st.OutTokens) / st.Seconds})
	os.WriteFile(*out+".stats.json", b, 0o644)
	if err == context.Canceled {
		return nil
	}
	return err
}

type unit struct {
	utterance                  int64
	obdobi, date, role         string
	idTisk, idBod, idKlub, rdg sql.NullInt64
	speeches                   []int64
	chars                      int
}

// loadUnits returns utterances in scope (plan 1, §11.1).
func loadUnits(db *sql.DB, obdobi []string, since string) ([]unit, error) {
	q := `SELECT s.utterance, s.id, s.role, s.chars, s.id_tisk, s.id_bod, s.id_klub, s.reading, p.obdobi, p.date
		FROM speech s JOIN part p USING(id_steno) WHERE s.id_source <> 'none'`
	var args []any
	if len(obdobi) > 0 {
		q += ` AND p.obdobi IN (` + strings.TrimSuffix(strings.Repeat("?,", len(obdobi)), ",") + `)`
		for _, o := range obdobi {
			args = append(args, o)
		}
	}
	q += ` ORDER BY s.utterance, s.id`
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []unit
	for rows.Next() {
		var u unit
		var id int64
		var chars int
		var tisk, bod, klub, rdg sql.NullInt64
		if err := rows.Scan(&u.utterance, &id, &u.role, &chars, &tisk, &bod, &klub, &rdg, &u.obdobi, &u.date); err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && out[n-1].utterance == u.utterance {
			last := &out[n-1]
			last.speeches = append(last.speeches, id)
			last.chars += chars
			if !last.idTisk.Valid {
				last.idTisk, last.idBod, last.rdg = tisk, bod, rdg
			}
			continue
		}
		u.speeches, u.chars, u.idTisk, u.idBod, u.idKlub, u.rdg = []int64{id}, chars, tisk, bod, klub, rdg
		out = append(out, u)
	}
	var keep []unit
	for _, u := range out {
		if u.chars < 200 || (u.role == "chair" && u.chars < 400) || (since != "" && u.date < since) {
			continue
		}
		keep = append(keep, u)
	}
	return keep, rows.Err()
}

// chunks splits the utterance text into pieces of at most chunkMax runes along paragraphs.
func chunks(texts map[int64]string, speeches []int64) [][]segment {
	var out [][]segment
	var cur []segment
	curLen := 0
	flush := func() {
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur, curLen = nil, 0
	}
	add := func(id int64, a, b int) {
		if curLen > 0 && curLen+1+(b-a) > chunkMax {
			flush()
		}
		off := curLen
		if curLen > 0 {
			off++ // "\n" separator
		}
		cur = append(cur, segment{id, a, b, off})
		curLen = off + (b - a)
	}
	for _, id := range speeches {
		rs := []rune(texts[id])
		start := 0
		for i := 0; i <= len(rs); i++ {
			if i == len(rs) || rs[i] == '\n' {
				for a := start; a < i; a += chunkMax {
					b := a + chunkMax
					if b > i {
						b = i
					}
					add(id, a, b)
				}
				start = i + 1
			}
		}
	}
	flush()
	return out
}

func chunkText(texts map[int64]string, segs []segment) string {
	var b strings.Builder
	for i, s := range segs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(sliceRunes(texts[s.SpeechID], s.Start, s.End))
	}
	return b.String()
}

func sliceRunes(s string, a, b int) string {
	rs := []rune(s)
	if a > len(rs) {
		a = len(rs)
	}
	if b > len(rs) {
		b = len(rs)
	}
	return string(rs[a:b])
}

func speechTexts(db *sql.DB, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range ids {
		var t string
		if err := db.QueryRow(`SELECT text FROM speech WHERE id = ?`, id).Scan(&t); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, nil
}

func agendaName(db *sql.DB, idBod sql.NullInt64) string {
	if !idBod.Valid {
		return "neuveden"
	}
	var n sql.NullString
	db.QueryRow(`SELECT uplny_naz FROM psp.bod_schuze WHERE id_bod = ? AND pozvanka IS NULL LIMIT 1`, idBod.Int64).Scan(&n)
	if !n.Valid || n.String == "" {
		return "neuveden"
	}
	return norm.Clean(n.String)
}

func printName(db *sql.DB, idTisk sql.NullInt64) string {
	if !idTisk.Valid {
		return ""
	}
	var ct sql.NullInt64
	var n sql.NullString
	db.QueryRow(`SELECT ct, nazev_tisku FROM psp.tisky WHERE id_tisk = ?`, idTisk.Int64).Scan(&ct, &n)
	if !n.Valid {
		return ""
	}
	return fmt.Sprintf("sněmovní tisk %d – %s", ct.Int64, norm.Clean(n.String))
}

func guardData(s string) string {
	s = strings.ReplaceAll(s, "</projev", "‹/projev")
	return strings.ReplaceAll(s, "<projev", "‹projev")
}

func llmExport(args []string) error {
	fs := flag.NewFlagSet("llm export", flag.ContinueOnError)
	kind := fs.String("kind", "extract", "extract|judge|struct|paraphrase")
	obd := fs.String("obdobi", "2021ps,2025ps", "periods")
	since := fs.String("since", "", "only units on or after this date")
	out := fs.String("out", "", "output JSONL")
	sample := fs.Int("sample", 0, "stratified sample size (0 = all)")
	seed := fs.Int64("seed", 36, "sample seed")
	withPrint := fs.Bool("with-print", false, "only units linked to a print")
	keys := fs.String("keys", "", "only units listed in this file (one utterance per line)")
	qaFile := fs.String("qa", "", "struct/paraphrase: PSP-QA statements file instead of the database")
	promptFlag := fs.String("prompt", structPrompt, "struct: prompt version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("--out is required")
	}
	switch *kind {
	case "extract", "judge":
	case "struct", "paraphrase":
		return exportStruct(*kind, *out, *qaFile, *promptFlag)
	default:
		return fmt.Errorf("kind %q not supported", *kind)
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	units, err := loadUnits(db, splitList(*obd), *since)
	if err != nil {
		return err
	}
	if *withPrint || *kind == "judge" {
		var k []unit
		for _, u := range units {
			if u.idTisk.Valid {
				k = append(k, u)
			}
		}
		units = k
	}
	if *keys != "" {
		want := map[int64]bool{}
		b, err := os.ReadFile(*keys)
		if err != nil {
			return err
		}
		for _, l := range strings.Fields(string(b)) {
			var id int64
			fmt.Sscan(l, &id)
			want[id] = true
		}
		var k []unit
		for _, u := range units {
			if want[u.utterance] {
				k = append(k, u)
			}
		}
		units = k
	}
	if *sample > 0 {
		units = stratified(units, *sample, *seed)
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	n := 0
	items, err := unitItems(db, *kind, units, nil)
	if err != nil {
		return err
	}
	for _, it := range items {
		b, _ := json.Marshal(it)
		w.Write(append(b, '\n'))
		n++
	}
	if err := w.Flush(); err != nil {
		return err
	}
	slog.Info("llm export", "kind", *kind, "units", len(units), "items", n, "out", *out)
	return nil
}

// unitItems builds extract-v1 or judge-v1 items; keys in skip are left out.
func unitItems(db *sql.DB, kind string, units []unit, skip map[string]bool) ([]llm.Item, error) {
	prompt, maxTok := "extract-v1", 1200
	if kind == "judge" {
		prompt, maxTok = "judge-v1", 400
	}
	var out []llm.Item
	for _, u := range units {
		if skip != nil && skip[fmt.Sprintf("%s:%d:0", prompt, u.utterance)] {
			continue
		}
		texts, err := speechTexts(db, u.speeches)
		if err != nil {
			return nil, err
		}
		agenda, print := agendaName(db, u.idBod), printName(db, u.idTisk)
		for ci, segs := range chunks(texts, u.speeches) {
			if kind == "judge" && ci > 0 {
				break // the judge sees the first chunk, like the annotation sheet
			}
			key := fmt.Sprintf("%s:%d:%d", prompt, u.utterance, ci)
			if skip != nil && skip[key] {
				continue
			}
			text := chunkText(texts, segs)
			p := print
			if p == "" {
				p = "žádný"
			}
			meta := unitMeta{Utterance: u.utterance, Chunk: ci, Obdobi: u.obdobi, Date: u.date, Role: u.role, IDTisk: u.idTisk.Int64,
				IDKlub: u.idKlub.Int64, Reading: u.rdg.Int64, Agenda: agenda, Print: print, Segments: segs}
			mb, _ := json.Marshal(meta)
			out = append(out, llm.Item{Key: key, Prompt: prompt, MaxTokens: maxTok, Meta: mb,
				User: fmt.Sprintf("Bod: %s\nTisk: %s\nRole řečníka: %s\nDatum: %s\n<projev>\n%s\n</projev>", agenda, p, roleCz[u.role], u.date, guardData(text))})
		}
	}
	return out, nil
}

// stratified draws n units with the same count per (period, club) stratum where possible.
func stratified(units []unit, n int, seed int64) []unit {
	rng := rand.New(rand.NewSource(seed))
	strata := map[string][]unit{}
	var keys []string
	for _, u := range units {
		k := u.obdobi + ":" + fmt.Sprint(u.idKlub.Int64)
		if _, ok := strata[k]; !ok {
			keys = append(keys, k)
		}
		strata[k] = append(strata[k], u)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := strata[k]
		rng.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
	}
	var out []unit
	for len(out) < n {
		added := false
		for _, k := range keys {
			if len(strata[k]) > 0 && len(out) < n {
				out = append(out, strata[k][0])
				strata[k] = strata[k][1:]
				added = true
			}
		}
		if !added {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].utterance < out[j].utterance })
	return out
}

// ---- import -------------------------------------------------------------------------

type extractAnswer struct {
	Stance struct {
		Label      string  `json:"label"`
		Quote      string  `json:"quote"`
		Confidence float64 `json:"confidence"`
	} `json:"stance"`
	Statements []struct {
		Quote       string  `json:"quote"`
		Claim       string  `json:"claim"`
		Kind        string  `json:"kind"`
		Class       *string `json:"class"`
		Checkworthy float64 `json:"checkworthy"`
	} `json:"statements"`
}

var stanceLabels = map[string]bool{"for": true, "against": true, "conditional": true, "neutral": true, "unclear": true, "none": true}
var kinds = map[string]bool{"fact": true, "opinion": true, "prediction": true, "procedural": true}

// locate validates a quote against the chunk text and maps it to a speech span.
func locate(chunk string, segs []segment, q string) (speechID int64, start, end int, exact string, ok bool) {
	sp, found := quote.Find(chunk, q, 0)
	if !found {
		return 0, 0, 0, "", false
	}
	rs := utf8.RuneCountInString(chunk[:sp.Start])
	re := rs + utf8.RuneCountInString(sp.Quote)
	for _, s := range segs {
		if rs >= s.Offset && re <= s.Offset+(s.End-s.Start) {
			return s.SpeechID, s.Start + rs - s.Offset, s.Start + re - s.Offset, sp.Quote, true
		}
	}
	return 0, 0, 0, "", false // crosses a speech boundary
}

func statementID(utterance int64, q string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d", utterance)
	h.Write([]byte{0})
	h.Write([]byte(norm.Key(q)))
	return "v" + hex.EncodeToString(h.Sum(nil))[:12]
}

func readItems(path string) (map[string]llm.Item, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]llm.Item{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var it llm.Item
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			return nil, err
		}
		out[it.Key] = it
	}
	return out, sc.Err()
}

func readOutputs(path string) ([]llm.Output, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	last := map[string]llm.Output{}
	var order []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var o llm.Output
		if err := json.Unmarshal(sc.Bytes(), &o); err != nil {
			continue
		}
		if _, ok := last[o.Key]; !ok {
			order = append(order, o.Key)
		}
		if prev, ok := last[o.Key]; ok && prev.Error == "" && o.Error != "" {
			continue
		}
		last[o.Key] = o
	}
	out := make([]llm.Output, 0, len(order))
	for _, k := range order {
		out = append(out, last[k])
	}
	return out, sc.Err()
}

func llmImport(args []string) error {
	fs := flag.NewFlagSet("llm import", flag.ContinueOnError)
	in := fs.String("in", "", "the export file the outputs belong to")
	outPath, rest := firstPositional(args)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *in == "" || outPath == "" {
		return fmt.Errorf("usage: psp llm import OUT.jsonl --in IN.jsonl")
	}
	items, err := readItems(*in)
	if err != nil {
		return err
	}
	outs, err := readOutputs(outPath)
	if err != nil {
		return err
	}
	if len(outs) == 0 {
		return fmt.Errorf("no outputs in %s", outPath)
	}
	prompt := items[outs[0].Key].Prompt
	switch {
	case strings.HasPrefix(prompt, "extract-"):
		return importExtract(items, outs, prompt)
	case strings.HasPrefix(prompt, "judge-"):
		return importJudge(items, outs, prompt)
	case strings.HasPrefix(prompt, "struct-"), strings.HasPrefix(prompt, "paraphrase-"):
		return importStruct(items, outs, prompt)
	}
	return fmt.Errorf("no importer for prompt %q", prompt)
}

func importExtract(items map[string]llm.Item, outs []llm.Output, prompt string) error {
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	model := outs[0].Model
	run, err := startRun(db, "llm import "+prompt, model, prompt)
	if err != nil {
		return err
	}
	st := map[string]int{}
	type chunkStance struct {
		label      string
		conf       float64
		quote      string
		speech     int64
		start, end int
	}
	byUtt := map[int64][]chunkStance{}
	uttTisk := map[int64]int64{}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cleared := map[int64]bool{}
	for _, o := range outs {
		it, ok := items[o.Key]
		if !ok {
			st["unknown_key"]++
			continue
		}
		st["items"]++
		var m unitMeta
		json.Unmarshal(it.Meta, &m)
		if o.Error != "" {
			st["request_error"]++
			continue
		}
		raw, ok := llm.ExtractJSON(o.Content)
		if !ok && o.FinishReason == "length" {
			if raw, ok = llm.Salvage(o.Content); ok {
				st["salvaged_truncated"]++
			}
		}
		var a extractAnswer
		if !ok || json.Unmarshal(raw, &a) != nil || !stanceLabels[a.Stance.Label] {
			st["invalid_json"]++
			// attempted: it does not go back to the queue (plan 1, §13.2 counts it)
			if _, err := tx.Exec(`INSERT OR REPLACE INTO llm_item (key, run_id) VALUES (?, ?)`, o.Key, run); err != nil {
				return err
			}
			continue
		}
		if o.Retried {
			st["retried"]++
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO llm_item (key, run_id) VALUES (?, ?)`, o.Key, run); err != nil {
			return err
		}
		texts := map[int64]string{}
		for _, s := range m.Segments {
			if _, ok := texts[s.SpeechID]; !ok {
				var t string
				if err := tx.QueryRow(`SELECT text FROM speech WHERE id = ?`, s.SpeechID).Scan(&t); err != nil {
					return err
				}
				texts[s.SpeechID] = t
			}
		}
		chunk := chunkText(texts, m.Segments)
		dropped := false
		cs := chunkStance{label: a.Stance.Label, conf: a.Stance.Confidence}
		if q := strings.TrimSpace(a.Stance.Quote); q != "" {
			if sid, s0, s1, exact, ok := locate(chunk, m.Segments, q); ok {
				cs.quote, cs.speech, cs.start, cs.end = exact, sid, s0, s1
			} else {
				dropped = true
				st["stance_quote_dropped"]++
				if cs.label == "for" || cs.label == "against" || cs.label == "conditional" {
					cs.label = "unclear" // a stance without a valid quote is not usable
				}
			}
		}
		byUtt[m.Utterance] = append(byUtt[m.Utterance], cs)
		if m.IDTisk > 0 {
			uttTisk[m.Utterance] = m.IDTisk
		}
		if !cleared[m.Utterance] {
			cleared[m.Utterance] = true
			if _, err := tx.Exec(`DELETE FROM statement WHERE speech_id IN (SELECT id FROM speech WHERE utterance = ?) AND id NOT IN (SELECT statement_id FROM verdict)`, m.Utterance); err != nil {
				return err
			}
		}
		if len(a.Statements) > 8 {
			st["statements_truncated"]++
			a.Statements = a.Statements[:8]
		}
		for _, s := range a.Statements {
			st["statements_total"]++
			q := strings.TrimSpace(s.Quote)
			n := utf8.RuneCountInString(q)
			if n < 10 || n > 300 || !kinds[s.Kind] || strings.TrimSpace(s.Claim) == "" {
				st["statements_invalid"]++
				continue
			}
			sid, s0, s1, exact, ok := locate(chunk, m.Segments, q)
			if !ok {
				st["statement_quote_dropped"]++
				dropped = true
				continue
			}
			var class sql.NullString
			if s.Kind == "fact" && s.Class != nil && (*s.Class == "A" || *s.Class == "B") {
				class = sql.NullString{String: *s.Class, Valid: true}
			}
			cw := s.Checkworthy
			if cw < 0 {
				cw = 0
			}
			if cw > 1 {
				cw = 1
			}
			if _, err := tx.Exec(`INSERT INTO statement (id, speech_id, start, "end", quote, claim, kind, class, checkworthy, run_id)
				VALUES (?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET speech_id=excluded.speech_id, start=excluded.start, "end"=excluded."end",
				quote=excluded.quote, claim=excluded.claim, kind=excluded.kind, class=excluded.class, checkworthy=excluded.checkworthy, run_id=excluded.run_id`,
				statementID(m.Utterance, exact), sid, s0, s1, exact, strings.TrimSpace(s.Claim), s.Kind, class, cw, run); err != nil {
				return err
			}
			st["statements_kept"]++
		}
		if dropped {
			st["items_with_dropped_quote"]++
		}
	}
	// utterance stance: the most confident explicit chunk stance, else the first chunk's
	for utt, cs := range byUtt {
		tisk, ok := uttTisk[utt]
		if !ok {
			continue
		}
		best := -1
		for i, c := range cs {
			if c.label == "for" || c.label == "against" || c.label == "conditional" {
				if best < 0 || c.conf > cs[best].conf {
					best = i
				}
			}
		}
		if best < 0 {
			best = 0
		}
		c := cs[best]
		var sid, s0, s1 sql.NullInt64
		if c.quote != "" {
			sid, s0, s1 = sql.NullInt64{Int64: c.speech, Valid: true}, sql.NullInt64{Int64: int64(c.start), Valid: true}, sql.NullInt64{Int64: int64(c.end), Valid: true}
		}
		if _, err := tx.Exec(`UPDATE stance SET superseded_by = ? WHERE utterance = ? AND id_tisk = ? AND superseded_by IS NULL AND run_id <> ?`, run, utt, tisk, run); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO stance (utterance, id_tisk, label, quote, speech_id, start, "end", confidence, run_id) VALUES (?,?,?,?,?,?,?,?,?)`,
			utt, tisk, c.label, c.quote, sid, s0, s1, c.conf, run); err != nil {
			return err
		}
		st["stance_"+c.label]++
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	st["invalid_json_pct_x100"] = st["invalid_json"] * 10000 / max(1, st["items"])
	st["items_with_dropped_quote_pct_x100"] = st["items_with_dropped_quote"] * 10000 / max(1, st["items"])
	slog.Info("llm import", "prompt", prompt, "run", run, "stats", st)
	b, _ := json.MarshalIndent(st, "", "  ")
	fmt.Println(string(b))
	return finishRun(db, run, st)
}

// importJudge stores judge labels in a side table used by eval (silver labels).
func importJudge(items map[string]llm.Item, outs []llm.Output, prompt string) error {
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "llm import "+prompt, outs[0].Model, prompt)
	if err != nil {
		return err
	}
	st := map[string]int{}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, o := range outs {
		it, ok := items[o.Key]
		if !ok || o.Error != "" {
			st["skipped"]++
			continue
		}
		var m unitMeta
		json.Unmarshal(it.Meta, &m)
		raw, ok := llm.ExtractJSON(o.Content)
		var a struct {
			Label  string `json:"label"`
			Quote  string `json:"quote"`
			Reason string `json:"reason"`
		}
		if !ok || json.Unmarshal(raw, &a) != nil || !stanceLabels[a.Label] {
			st["invalid_json"]++
			continue
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO silver (kind, item, label, note, run_id) VALUES ('stance', ?, ?, ?, ?)`,
			fmt.Sprint(m.Utterance), a.Label, a.Reason, run); err != nil {
			return err
		}
		st["imported"]++
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("judge import", "stats", st, "at", time.Now().Format(time.RFC3339))
	return finishRun(db, run, st)
}
