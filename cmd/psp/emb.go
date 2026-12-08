package main

import (
	"bufio"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pspdata/internal/llm"
	"pspdata/internal/retrieval"
)

// UC34 of plan 2 (§7): data for embedding search over 20 years of speeches. The Go side
// writes the corpus, the LLM query items, the print-title test and BM25 candidates;
// vectors, training and the recall table are ml/emb_ft.

func init() {
	register("emb", "emb corpus|queries export|queries import|prints|bm25: data for UC34 embeddings (plan 2, §7) → $PSP_DATA/emb/", runEmb)
}

func runEmb(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp emb corpus|queries export|queries import|prints|bm25")
	}
	switch args[0] {
	case "corpus":
		return embCorpus(args[1:])
	case "queries":
		if len(args) > 1 && args[1] == "export" {
			return embQueriesExport(args[2:])
		}
		if len(args) > 1 && args[1] == "import" {
			return embQueriesImport(args[2:])
		}
	case "prints":
		return embPrints(args[1:])
	case "bm25":
		return embBM25(args[1:])
	}
	return fmt.Errorf("unknown emb subcommand %v", args)
}

type passageRow struct {
	ID       int64  `json:"id"`
	SpeechID int64  `json:"speech_id"`
	Obdobi   string `json:"obdobi"`
	Schuze   int    `json:"schuze"`
	IDTisk   *int64 `json:"id_tisk,omitempty"`
	Text     string `json:"text"`
}

// passages streams every passage with its text, ordered by passage.id.
func passages(db *sql.DB, fn func(passageRow) error) error {
	rows, err := db.Query(`SELECT ps.id, ps.speech_id, p.obdobi, p.schuze, s.id_tisk, s.text, ps.start, ps."end"
		FROM passage ps JOIN speech s ON s.id = ps.speech_id JOIN part p USING(id_steno) ORDER BY ps.id`)
	if err != nil {
		return err
	}
	type raw struct {
		r          passageRow
		text       string
		start, end int
	}
	var all []raw
	for rows.Next() {
		var x raw
		var tisk sql.NullInt64
		if err := rows.Scan(&x.r.ID, &x.r.SpeechID, &x.r.Obdobi, &x.r.Schuze, &tisk, &x.text, &x.start, &x.end); err != nil {
			rows.Close()
			return err
		}
		if tisk.Valid {
			v := tisk.Int64
			x.r.IDTisk = &v
		}
		all = append(all, x)
	}
	rows.Close()
	cache := map[int64][]rune{}
	for _, x := range all {
		rs, ok := cache[x.r.SpeechID]
		if !ok {
			cache = map[int64][]rune{} // passages of one speech are adjacent
			rs = []rune(x.text)
			cache[x.r.SpeechID] = rs
		}
		if x.end > len(rs) {
			x.end = len(rs)
		}
		x.r.Text = string(rs[x.start:x.end])
		if err := fn(x.r); err != nil {
			return err
		}
	}
	return nil
}

func embCorpus(args []string) error {
	fs := flag.NewFlagSet("emb corpus", flag.ContinueOnError)
	out := fs.String("out", P("emb", "passages.jsonl"), "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	n := 0
	byObd := map[string]int{}
	if err := passages(db, func(r passageRow) error {
		n++
		byObd[r.Obdobi]++
		return enc.Encode(r)
	}); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Printf("passages %d %v → %s\n", n, byObd, *out)
	return nil
}

// meetingBucket splits by meeting so test text never reaches training: 0–3 test, 4–7 dev, else train.
func meetingBucket(obdobi string, schuze int) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", obdobi, schuze)))
	switch b := int(h[0]) % 100; {
	case b < 4:
		return "test"
	case b < 8:
		return "dev"
	}
	return "train"
}

type queryMeta struct {
	PassageID int64  `json:"passage_id"`
	Split     string `json:"split"`
	Obdobi    string `json:"obdobi"`
}

func embQueriesExport(args []string) error {
	fs := flag.NewFlagSet("emb queries export", flag.ContinueOnError)
	out := fs.String("out", P("llm", "emb_queries.jsonl"), "LLM items")
	seed := fs.Int64("seed", 34, "seed")
	nTrain := fs.Int("train", 50000, "train queries")
	nEval := fs.Int("eval", 2000, "dev, test and time-test queries each")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	type cand struct {
		r     passageRow
		split string
	}
	byObdSplit := map[string][]cand{}
	if err := passages(db, func(r passageRow) error {
		if len([]rune(r.Text)) < 300 { // too short to ask a question about
			return nil
		}
		split := meetingBucket(r.Obdobi, r.Schuze)
		if r.Obdobi == "2025ps" {
			split = "time"
		}
		r.Text = strings.TrimSpace(r.Text)
		byObdSplit[r.Obdobi+"|"+split] = append(byObdSplit[r.Obdobi+"|"+split], cand{r, split})
		return nil
	}); err != nil {
		return err
	}
	// stratified by period inside each split; 10 % over-sampling covers invalid answers
	want := map[string]int{"train": *nTrain * 11 / 10, "dev": *nEval * 11 / 10, "test": *nEval * 11 / 10, "time": *nEval * 11 / 10}
	rng := rand.New(rand.NewSource(*seed))
	var keys []string
	for k := range byObdSplit {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tot := map[string]int{}
	for _, k := range keys {
		tot[strings.Split(k, "|")[1]] += len(byObdSplit[k])
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	counts := map[string]int{}
	for _, k := range keys {
		split := strings.Split(k, "|")[1]
		c := byObdSplit[k]
		n := int(float64(want[split])*float64(len(c))/float64(max(tot[split], 1)) + 0.5)
		for _, i := range rng.Perm(len(c))[:min(n, len(c))] {
			m, _ := json.Marshal(queryMeta{PassageID: c[i].r.ID, Split: split, Obdobi: c[i].r.Obdobi})
			enc.Encode(llm.Item{Key: fmt.Sprintf("query-v1:%d", c[i].r.ID), Prompt: "query-v1", MaxTokens: 80, Meta: m,
				User: "<pasaz>\n" + c[i].r.Text + "\n</pasaz>"})
			counts[split]++
		}
	}
	slog.Info("emb queries export", "items", counts, "out", *out)
	return nil
}

func embQueriesImport(args []string) error {
	fs := flag.NewFlagSet("emb queries import", flag.ContinueOnError)
	in := fs.String("in", P("llm", "emb_queries.jsonl"), "LLM items")
	outs := fs.String("out-llm", "", "LLM outputs (default: <in>.out.jsonl)")
	out := fs.String("out", P("emb", "queries.jsonl"), "queries")
	nTrain := fs.Int("train", 50000, "train queries")
	nEval := fs.Int("eval", 2000, "dev, test and time-test queries each")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *outs == "" {
		*outs = strings.TrimSuffix(*in, ".jsonl") + ".out.jsonl"
	}
	items, err := readItems(*in)
	if err != nil {
		return err
	}
	res, err := readOutputs(*outs)
	if err != nil {
		return err
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Key < res[j].Key })
	limit := map[string]int{"train": *nTrain, "dev": *nEval, "test": *nEval, "time": *nEval}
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
	for _, o := range res {
		it, ok := items[o.Key]
		if !ok {
			continue
		}
		var m queryMeta
		json.Unmarshal(it.Meta, &m)
		raw, ok := llm.ExtractJSON(o.Content)
		var q struct {
			Query string `json:"query"`
		}
		if !ok || json.Unmarshal(raw, &q) != nil || len([]rune(strings.TrimSpace(q.Query))) < 8 {
			st["invalid"]++
			continue
		}
		if copiesRun(q.Query, it.User, 4) { // the prompt allows at most three consecutive words
			st["copied_4_words"]++
			continue
		}
		if st[m.Split] >= limit[m.Split] {
			continue
		}
		st[m.Split]++
		enc.Encode(map[string]any{"qid": o.Key, "query": strings.TrimSpace(q.Query), "passage_id": m.PassageID, "split": m.Split, "obdobi": m.Obdobi})
	}
	slog.Info("emb queries import", "stats", st, "out", *out)
	return writeJSON(P("emb", "queries_stats.json"), st)
}

// copiesRun reports whether q contains n consecutive words of text (case-insensitive).
func copiesRun(q, text string, n int) bool {
	qw := strings.Fields(strings.ToLower(q))
	t := " " + strings.Join(strings.Fields(strings.ToLower(text)), " ") + " "
	for i := 0; i+n <= len(qw); i++ {
		if strings.Contains(t, " "+strings.Join(qw[i:i+n], " ")+" ") {
			return true
		}
	}
	return false
}

func embPrints(args []string) error {
	fs := flag.NewFlagSet("emb prints", flag.ContinueOnError)
	n := fs.Int("n", 1000, "prints")
	seed := fs.Int64("seed", 34, "seed")
	out := fs.String("out", P("emb", "prints.jsonl"), "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT s.id_tisk, t.nazev_tisku, group_concat(ps.id) FROM speech s JOIN passage ps ON ps.speech_id = s.id
		JOIN psp.tisky t ON t.id_tisk = s.id_tisk WHERE s.id_tisk IS NOT NULL AND length(t.nazev_tisku) >= 15
		GROUP BY s.id_tisk ORDER BY s.id_tisk`)
	if err != nil {
		return err
	}
	type pr struct {
		id    int64
		title string
		ids   string
	}
	var all []pr
	for rows.Next() {
		var p pr
		rows.Scan(&p.id, &p.title, &p.ids)
		all = append(all, p)
	}
	rows.Close()
	rng := rand.New(rand.NewSource(*seed))
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	k := 0
	for _, i := range rng.Perm(len(all))[:min(*n, len(all))] {
		var ids []int64
		for _, s := range strings.Split(all[i].ids, ",") {
			var v int64
			fmt.Sscan(s, &v)
			ids = append(ids, v)
		}
		enc.Encode(map[string]any{"qid": fmt.Sprintf("print:%d", all[i].id), "query": all[i].title, "positives": ids})
		k++
	}
	fmt.Printf("print queries %d of %d prints with speeches → %s\n", k, len(all), *out)
	return nil
}

// embBM25 writes the lexical top-k for every query of the given files (plan 1 retrieval).
func embBM25(args []string) error {
	fs := flag.NewFlagSet("emb bm25", flag.ContinueOnError)
	in := fs.String("in", P("emb", "queries.jsonl")+","+P("emb", "prints.jsonl"), "query files")
	k := fs.Int("k", 50, "hits per query")
	out := fs.String("out", P("emb", "bm25.jsonl"), "output (appended: queries already in it are skipped)")
	shard := fs.String("shard", "", "k/n: only queries whose index modulo n is k (run n processes, then concatenate)")
	skip := fs.String("skip-splits", "train", "query splits without BM25 lists (a search takes seconds on the full corpus; train negatives come from the dense model)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	done := map[string]bool{}
	if b, err := os.ReadFile(*out); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			var r struct {
				QID string `json:"qid"`
			}
			if json.Unmarshal([]byte(l), &r) == nil && r.QID != "" {
				done[r.QID] = true
			}
		}
	}
	sk, sn := 0, 1
	if *shard != "" {
		if _, err := fmt.Sscanf(*shard, "%d/%d", &sk, &sn); err != nil || sn < 1 || sk < 0 || sk >= sn {
			return fmt.Errorf("--shard %q: want k/n", *shard)
		}
	}
	idx := -1
	skipSplit := map[string]bool{}
	for _, x := range splitList(*skip) {
		skipSplit[x] = true
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	n := 0
	for _, path := range splitList(*in) {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, l := range strings.Split(string(b), "\n") {
			var q struct {
				QID   string `json:"qid"`
				Query string `json:"query"`
				Split string `json:"split"`
			}
			if json.Unmarshal([]byte(l), &q) != nil || q.QID == "" || skipSplit[q.Split] {
				continue
			}
			idx++
			if idx%sn != sk || done[q.QID] {
				continue
			}
			hits, _, err := retrieval.Search(db, retrieval.Query{Text: q.Query, Limit: *k})
			if err != nil {
				return fmt.Errorf("%s: %w", q.QID, err)
			}
			ids := make([]int64, 0, len(hits))
			for _, h := range hits {
				ids = append(ids, h.PassageID)
			}
			enc.Encode(map[string]any{"qid": q.QID, "hits": ids})
			n++
			if n%500 == 0 {
				slog.Info("emb bm25", "queries", n)
			}
		}
	}
	fmt.Printf("bm25 for %d queries → %s\n", n, *out)
	return nil
}
