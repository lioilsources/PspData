package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"pspdata/internal/llm"
	"pspdata/internal/tab"
)

func init() {
	register("check", "check [--all]: tab-v1 verdicts for class A statements with a structure; class B → not_checked (plan 1, §9.4)", runCheck)
}

type structMeta struct {
	StatementID string `json:"statement_id,omitempty"`
	QAID        string `json:"qa_id,omitempty"`
	// QASet names the PSP-QA wording ("natural"); outputs of different wordings share IDs
	// and are written to separate files.
	QASet string `json:"qa_set,omitempty"`
}

// qaStructFile is the output file of a struct prompt for a PSP-QA wording ("" = template
// statements). struct-v1 keeps its original names; later versions add their suffix.
func qaStructFile(set, prompt string) string {
	name := "struct_"
	if set != "" {
		name += set + "_"
	}
	if v := strings.TrimPrefix(prompt, "struct-"); prompt != "" && v != "v1" {
		name += v + "_"
	}
	return P("qa", "psp-qa-v1", name+"llm.json")
}

func readQA(path string) ([]QAItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []QAItem
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var it QAItem
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, sc.Err()
}

func structUser(date, agenda, print, claim, quote string) string {
	if agenda == "" {
		agenda = "neuveden"
	}
	if print == "" {
		print = "žádný"
	}
	return fmt.Sprintf("Datum projevu: %s\nBod: %s\nTisk: %s\n<vyrok>\nVýrok: %s\nCitace: %s\n</vyrok>", date, agenda, print,
		strings.ReplaceAll(claim, "<", "‹"), strings.ReplaceAll(quote, "<", "‹"))
}

// exportStruct writes struct items with the given prompt (class A statements, or PSP-QA texts)
// or paraphrase-v1 items (PSP-QA texts).
func exportStruct(kind, out, qaFile, prompt string) error {
	if !strings.HasPrefix(prompt, "struct-") {
		return fmt.Errorf("struct prompt %q: want struct-vN", prompt)
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	n := 0
	put := func(it llm.Item) {
		b, _ := json.Marshal(it)
		w.Write(append(b, '\n'))
		n++
	}
	if qaFile != "" {
		items, err := readQA(qaFile)
		if err != nil {
			return err
		}
		set := ""
		if strings.Contains(filepath.Base(qaFile), "natural") {
			set = "natural"
		}
		for _, q := range items {
			m, _ := json.Marshal(structMeta{QAID: q.ID, QASet: set})
			if kind == "paraphrase" {
				put(llm.Item{Key: "paraphrase-v1:" + q.ID, Prompt: "paraphrase-v1", MaxTokens: 200, Meta: m,
					User: "<vyrok>\n" + strings.ReplaceAll(q.Text, "<", "‹") + "\n</vyrok>"})
				continue
			}
			put(llm.Item{Key: prompt + ":" + q.ID, Prompt: prompt, MaxTokens: 300, Meta: m,
				User: structUser(q.Context.Date, "", "", q.Text, q.Text)})
		}
	} else {
		if kind != "struct" {
			return fmt.Errorf("paraphrase needs --qa")
		}
		db, err := openApp()
		if err != nil {
			return err
		}
		defer db.Close()
		rows, err := db.Query(`SELECT st.id, st.claim, st.quote, p.date, s.id_bod, s.id_tisk FROM statement st JOIN speech s ON s.id = st.speech_id
			JOIN part p USING(id_steno) WHERE st.class = 'A' AND st.structure IS NULL ORDER BY st.id`)
		if err != nil {
			return err
		}
		type row struct {
			id, claim, quote, date string
			bod, tisk              sql.NullInt64
		}
		var all []row
		for rows.Next() {
			var r row
			rows.Scan(&r.id, &r.claim, &r.quote, &r.date, &r.bod, &r.tisk)
			all = append(all, r)
		}
		rows.Close()
		for _, r := range all {
			m, _ := json.Marshal(structMeta{StatementID: r.id})
			put(llm.Item{Key: prompt + ":" + r.id, Prompt: prompt, MaxTokens: 300, Meta: m,
				User: structUser(r.date, agendaName(db, r.bod), printName(db, r.tisk), r.claim, r.quote)})
		}
	}
	slog.Info("llm export", "kind", kind, "items", n, "out", out)
	return w.Flush()
}

// importStruct stores structures on statements, or for PSP-QA writes the structures
// (struct) or natural sentences (paraphrase) next to the output file.
func importStruct(items map[string]llm.Item, outs []llm.Output, prompt string) error {
	st := map[string]int{}
	qa := map[string]json.RawMessage{}
	qaSet := ""
	var db *sql.DB
	for _, o := range outs {
		it, ok := items[o.Key]
		if !ok || o.Error != "" {
			st["skipped"]++
			continue
		}
		var m structMeta
		json.Unmarshal(it.Meta, &m)
		raw, ok := llm.ExtractJSON(o.Content)
		if !ok {
			st["invalid_json"]++
			continue
		}
		if strings.HasPrefix(prompt, "struct-") {
			var s tab.Structure
			if json.Unmarshal(raw, &s) != nil || s.Predicate == "" {
				st["invalid_structure"]++
				continue
			}
		}
		if m.QAID != "" {
			qa[m.QAID] = raw
			qaSet = m.QASet
			st["qa"]++
			continue
		}
		if db == nil {
			var err error
			if db, err = openApp(); err != nil {
				return err
			}
			defer db.Close()
		}
		if _, err := db.Exec(`UPDATE statement SET structure = ? WHERE id = ?`, string(raw), m.StatementID); err != nil {
			return err
		}
		st["statements"]++
	}
	if len(qa) > 0 {
		path := P("qa", "psp-qa-v1", strings.TrimSuffix(prompt, "-v1")+"_llm.json")
		if strings.HasPrefix(prompt, "struct-") {
			path = qaStructFile(qaSet, prompt)
		}
		if err := writeJSON(path, qa); err != nil {
			return err
		}
		slog.Info("qa outputs written", "path", path)
	}
	b, _ := json.Marshal(st)
	fmt.Println(string(b))
	return nil
}

func checker(db *sql.DB, processed string) *tab.Checker {
	u, _ := url.Parse(publicURL())
	return &tab.Checker{DB: db, BaseURL: publicURL(), Site: u.Host, Retrieved: processed}
}

func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	all := fs.Bool("all", false, "re-check statements that already have a current verdict")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "check", "", tab.Method)
	if err != nil {
		return err
	}
	q := `SELECT st.id, coalesce(st.class,''), coalesce(st.structure,''), coalesce(s.id_osoba,0), p.date, coalesce(s.id_tisk,0), p.obdobi
		FROM statement st JOIN speech s ON s.id = st.speech_id JOIN part p USING(id_steno) WHERE st.class IN ('A','B')`
	if !*all {
		q += ` AND st.id NOT IN (SELECT statement_id FROM verdict WHERE superseded_by IS NULL)`
	}
	rows, err := db.Query(q + ` ORDER BY st.id`)
	if err != nil {
		return err
	}
	type row struct {
		id, class, structure, date, obdobi string
		osoba, tisk                        int64
	}
	var todo []row
	for rows.Next() {
		var r row
		rows.Scan(&r.id, &r.class, &r.structure, &r.osoba, &r.date, &r.tisk, &r.obdobi)
		todo = append(todo, r)
	}
	rows.Close()
	c := checker(db, envOr("PSP_PROCESSED", ""))
	counts := map[string]int{}
	// evaluate first: the checker reads through db, and the app database has one connection,
	// so a transaction held open during the checks would deadlock
	type result struct {
		id string
		v  tab.Verdict
	}
	var results []result
	for _, r := range todo {
		var v tab.Verdict
		switch {
		case r.class == "B":
			v = tab.Verdict{Label: "not_checked", Reason: "external", Method: tab.Method, Evidence: []tab.Evidence{}}
		case r.structure == "":
			continue // waits for its structure
		default:
			var s tab.Structure
			if err := json.Unmarshal([]byte(r.structure), &s); err != nil {
				v = tab.Verdict{Label: "unverifiable", Reason: "invalid_structure", Method: tab.Method, Evidence: []tab.Evidence{}}
			} else {
				v = c.Check(s, tab.Context{IDOsoba: r.osoba, Date: r.date, IDTisk: r.tisk, Obdobi: r.obdobi})
			}
		}
		results = append(results, result{r.id, v})
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, x := range results {
		v := x.v
		ev, _ := json.Marshal(v.Evidence)
		if _, err := tx.Exec(`UPDATE verdict SET superseded_by = ? WHERE statement_id = ? AND superseded_by IS NULL`, run, x.id); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO verdict (statement_id, method, label, reason, evidence, run_id) VALUES (?,?,?,?,?,?)`,
			x.id, tab.Method, v.Label, nullStr(v.Reason), string(ev), run); err != nil {
			return err
		}
		counts[v.Label]++
		if v.Reason != "" {
			counts["reason_"+v.Reason]++
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("check", "counts", counts)
	return finishRun(db, run, counts)
}

// qaLLMStructures loads struct outputs for PSP-QA (written by llm import).
func qaLLMStructures(set, prompt string) (map[string]tab.Structure, error) {
	var raw map[string]json.RawMessage
	if err := readJSON(qaStructFile(set, prompt), &raw); err != nil {
		return nil, err
	}
	out := map[string]tab.Structure{}
	for k, v := range raw {
		var s tab.Structure
		if json.Unmarshal(v, &s) == nil {
			out[k] = s
		}
	}
	return out, nil
}
