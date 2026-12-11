package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pspdata/internal/llm"
)

func init() {
	register("backup", "backup [--keep 7]: VACUUM INTO $PSP_DATA/backup/app-YYYYMMDD.sqlite (plan 1, §13.5)", runBackup)
}

// ---- internal LLM queue (served by psp serve) ---------------------------------------

func (s *server) internal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if s.token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

// structPrompt is the struct prompt of the running pipeline and of /api/check-claim
// (struct-v2: recon/uc38_eval_chain_v2.json).
const structPrompt = "struct-v2"

// pendingItems lists LLM work not answered yet: extract-v1 for utterances of the given
// periods, structPrompt for class A statements without a structure.
func pendingItems(db *sql.DB, kind, obdobi, since string, limit int) ([]llm.Item, error) {
	switch kind {
	case "extract":
		done := map[string]bool{}
		rows, err := db.Query(`SELECT key FROM llm_item WHERE key LIKE 'extract-v1:%'`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k string
			rows.Scan(&k)
			done[k] = true
		}
		rows.Close()
		units, err := loadUnits(db, splitList(obdobi), since)
		if err != nil {
			return nil, err
		}
		items, err := unitItems(db, "extract", units, done)
		if err != nil {
			return nil, err
		}
		if limit > 0 && len(items) > limit {
			items = items[:limit]
		}
		return items, nil
	case "struct":
		rows, err := db.Query(`SELECT st.id, st.claim, st.quote, p.date, s.id_bod, s.id_tisk FROM statement st JOIN speech s ON s.id = st.speech_id
			JOIN part p USING(id_steno) WHERE st.class = 'A' AND st.structure IS NULL ORDER BY st.id LIMIT ?`, max(limit, 1))
		if err != nil {
			return nil, err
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
		var out []llm.Item
		for _, r := range all {
			m, _ := json.Marshal(structMeta{StatementID: r.id})
			out = append(out, llm.Item{Key: structPrompt + ":" + r.id, Prompt: structPrompt, MaxTokens: 300, Meta: m,
				User: structUser(r.date, agendaName(db, r.bod), printName(db, r.tisk), r.claim, r.quote)})
		}
		return out, nil
	}
	return nil, fmt.Errorf("kind %q", kind)
}

func (s *server) llmExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	obd := q.Get("obdobi")
	if obd == "" {
		obd = "2025ps"
	}
	items, err := pendingItems(s.db, q.Get("kind"), obd, q.Get("since"), qInt(r, "limit", 2000))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, it := range items {
		enc.Encode(it)
	}
}

type importBody struct {
	Items   []llm.Item   `json:"items"`
	Outputs []llm.Output `json:"outputs"`
}

func (s *server) llmImport(w http.ResponseWriter, r *http.Request) {
	var b importBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<20)).Decode(&b); err != nil || len(b.Outputs) == 0 {
		writeErr(w, 400, "bad_body")
		return
	}
	items := map[string]llm.Item{}
	for _, it := range b.Items {
		items[it.Key] = it
	}
	prompt := items[b.Outputs[0].Key].Prompt
	var err error
	switch {
	case strings.HasPrefix(prompt, "extract-"):
		err = importExtract(items, b.Outputs, prompt)
	case strings.HasPrefix(prompt, "struct-"):
		err = importStruct(items, b.Outputs, prompt)
	default:
		err = fmt.Errorf("no importer for %q", prompt)
	}
	if err != nil {
		slog.Error("llm import", "err", err)
		writeErr(w, 500, "import_failed")
		return
	}
	// after an import the service recomputes what depends on it (plan 1, §13.1 step 3)
	for _, step := range []func([]string) error{runCheck, runAlign, runAgg} {
		if err := step(nil); err != nil {
			slog.Error("post-import step", "err", err)
		}
	}
	writeJSONResp(w, 200, map[string]any{"imported": len(b.Outputs), "prompt": prompt})
}

func (s *server) llmQueue() (pending int, oldest string) {
	units, err := loadUnits(s.db, []string{"2025ps"}, "")
	if err != nil {
		return 0, ""
	}
	done := map[int64]bool{}
	rows, err := s.db.Query(`SELECT key FROM llm_item WHERE key LIKE 'extract-v1:%:0'`)
	if err == nil {
		for rows.Next() {
			var k string
			var u int64
			rows.Scan(&k)
			fmt.Sscanf(strings.TrimPrefix(k, "extract-v1:"), "%d", &u)
			done[u] = true
		}
		rows.Close()
	}
	for _, u := range units {
		if !done[u.utterance] {
			pending++
			if oldest == "" || u.date < oldest {
				oldest = u.date
			}
		}
	}
	return pending, oldest
}

// ---- psp llm sync (runs where the LLM is) ---------------------------------------

func llmSync(args []string) error {
	fs := flag.NewFlagSet("llm sync", flag.ContinueOnError)
	api := fs.String("api", os.Getenv("PSP_API"), "base URL of psp serve")
	kinds := fs.String("kinds", "extract,struct", "work kinds, in order")
	limit := fs.Int("limit", 2000, "items per kind")
	conc := fs.Int("concurrency", 16, "parallel requests to the LLM")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token := os.Getenv("PSP_INTERNAL_TOKEN")
	if *api == "" || token == "" {
		return fmt.Errorf("--api (or PSP_API) and PSP_INTERNAL_TOKEN are required")
	}
	c, err := llm.NewFromEnv()
	if err != nil {
		return err
	}
	hc := &http.Client{Timeout: 10 * time.Minute}
	dir, err := os.MkdirTemp("", "psp-sync-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, kind := range splitList(*kinds) {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/internal/llm/export?kind=%s&limit=%d", strings.TrimRight(*api, "/"), kind, *limit), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := hc.Do(req)
		if err != nil {
			return fmt.Errorf("export %s: %w", kind, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("export %s: HTTP %d %s", kind, resp.StatusCode, truncateStr(string(body), 200))
		}
		in, out := filepath.Join(dir, kind+".jsonl"), filepath.Join(dir, kind+".out.jsonl")
		if err := os.WriteFile(in, body, 0o600); err != nil {
			return err
		}
		if len(bytes.TrimSpace(body)) == 0 {
			slog.Info("llm sync: nothing pending", "kind", kind)
			continue
		}
		st, err := llm.Run(context.Background(), c, in, out, *conc)
		if err != nil {
			return fmt.Errorf("run %s: %w", kind, err)
		}
		items, err := readItems(in)
		if err != nil {
			return err
		}
		outs, err := readOutputs(out)
		if err != nil {
			return err
		}
		var list []llm.Item
		for _, it := range items {
			list = append(list, it)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
		payload, _ := json.Marshal(importBody{Items: list, Outputs: outs})
		req, _ = http.NewRequest("POST", strings.TrimRight(*api, "/")+"/internal/llm/import", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err = hc.Do(req)
		if err != nil {
			return fmt.Errorf("import %s: %w", kind, err)
		}
		rb, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("import %s: HTTP %d %s", kind, resp.StatusCode, truncateStr(string(rb), 200))
		}
		slog.Info("llm sync", "kind", kind, "stats", st, "server", strings.TrimSpace(string(rb)))
	}
	return nil
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---- backup -----------------------------------------------------------------------

func runBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	keep := fs.Int("keep", 7, "daily copies to keep")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	dir := P("backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, "app-"+time.Now().Format("20060102")+".sqlite")
	os.Remove(dst)
	if _, err := db.Exec(`VACUUM main INTO ?`, dst); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}
	old, _ := filepath.Glob(filepath.Join(dir, "app-*.sqlite"))
	sort.Strings(old)
	for len(old) > *keep {
		os.Remove(old[0])
		old = old[1:]
	}
	slog.Info("backup", "path", dst)
	return nil
}
