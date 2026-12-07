package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"pspdata/internal/cite"
	"pspdata/internal/retrieval"
)

func init() {
	register("index", "index passages|fts: passages of speeches (~700 chars) and the lexical FTS5 index (plan 1, §8)", runIndex)
	register("search", `search "<query>" [--osoba N] [--od YYYY-MM-DD] [--do YYYY-MM-DD] [--limit 20]: BM25 search in speeches`, runSearch)
	register("quote", `quote "<citát>": find a quotation in the archive (exact, found, partial, not_found)`, runQuote)
}

// passageID is stable across rebuilds: speech id × 100 + sequence.
func passageID(speechID int64, seq int) int64 { return speechID*100 + int64(seq) }

func runIndex(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp index passages|fts")
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "index "+args[0], "", "")
	if err != nil {
		return err
	}
	t0 := time.Now()
	st := map[string]int{}
	switch args[0] {
	case "passages":
		err = indexPassages(db, st)
	case "fts":
		err = indexFTS(db, st)
	default:
		return fmt.Errorf("unknown index %q", args[0])
	}
	if err != nil {
		return err
	}
	st["seconds"] = int(time.Since(t0).Seconds())
	slog.Info("index", "what", args[0], "stats", st)
	return finishRun(db, run, st)
}

func indexPassages(db dbtx, st map[string]int) error {
	rows, err := db.Query(`SELECT id, text, role, chars, id_source FROM speech ORDER BY id`)
	if err != nil {
		return err
	}
	type sp struct {
		id   int64
		text string
	}
	var keep []sp
	for rows.Next() {
		var s sp
		var role, src string
		var chars int
		if err := rows.Scan(&s.id, &s.text, &role, &chars, &src); err != nil {
			rows.Close()
			return err
		}
		if src == "none" || (role == "chair" && chars < 200) {
			st["speech_skipped"]++
			continue
		}
		keep = append(keep, s)
	}
	rows.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM passage`); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT INTO passage (id, speech_id, seq, start, "end") VALUES (?,?,?,?,?)`)
	if err != nil {
		return err
	}
	for _, s := range keep {
		for i, p := range retrieval.Passages(s.text) {
			if _, err := ins.Exec(passageID(s.id, i+1), s.id, i+1, p.Start, p.End); err != nil {
				return err
			}
			st["passages"]++
		}
	}
	ins.Close()
	return tx.Commit()
}

func indexFTS(db dbtx, st map[string]int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM passage_fts`); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT ps.id, ps.start, ps."end", s.text FROM passage ps JOIN speech s ON s.id = ps.speech_id ORDER BY ps.id`)
	if err != nil {
		return err
	}
	type item struct {
		id    int64
		stems string
	}
	var items []item
	for rows.Next() {
		var id int64
		var a, b int
		var text string
		if err := rows.Scan(&id, &a, &b, &text); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item{id, strings.Join(retrieval.Stems(retrieval.SliceRunes(text, a, b)), " ")})
	}
	rows.Close()
	ins, err := tx.Prepare(`INSERT INTO passage_fts (rowid, stems) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	for _, it := range items {
		if _, err := ins.Exec(it.id, it.stems); err != nil {
			return err
		}
		st["fts_rows"]++
	}
	ins.Close()
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO passage_fts(passage_fts) VALUES ('optimize')`)
	return err
}

func runSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	osoba := fs.Int("osoba", 0, "id_osoba")
	od := fs.String("od", "", "from date")
	do := fs.String("do", "", "to date")
	limit := fs.Int("limit", 10, "results")
	text, rest := firstPositional(args)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	t0 := time.Now()
	hits, op, err := retrieval.Search(db, retrieval.Query{Text: text, IDOsoba: *osoba, From: *od, To: *do, Limit: *limit})
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"query": text, "operator": op, "retrieval": "lexical", "took_ms": time.Since(t0).Milliseconds(), "hits": hits})
}

func runQuote(args []string) error {
	text, _ := firstPositional(args)
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	t0 := time.Now()
	r, err := cite.Find(db, text)
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"quote": text, "took_ms": time.Since(t0).Milliseconds(), "result": r})
}

// firstPositional splits "text --flags…" or "--flags… text".
func firstPositional(args []string) (string, []string) {
	var rest []string
	text := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			rest = append(rest, a)
			if !strings.Contains(a, "=") && i+1 < len(args) {
				rest = append(rest, args[i+1])
				i++
			}
			continue
		}
		if text == "" {
			text = a
		}
	}
	return text, rest
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
