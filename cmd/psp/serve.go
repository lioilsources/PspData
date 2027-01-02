package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"pspdata/internal/cite"
	"pspdata/internal/evidencepage"
	"pspdata/internal/llm"
	"pspdata/internal/pspurl"
	"pspdata/internal/retrieval"
	"pspdata/internal/tab"
	"pspdata/llm_prompts"
	"pspdata/web"
)

func init() {
	register("serve", "serve [--addr :8080] [--daily-at 03:15]: public read-only API and evidence pages (plan 1, §10)", runServe)
}

type server struct {
	db        *sql.DB
	mu        sync.Mutex // app.sqlite has one connection; the checker caches print names
	check     *tab.Checker
	processed string // processing date shown in page footers
	llm       *llm.Client
	limiter   *limiter
	token     string
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", envOr("PSP_ADDR", ":8080"), "listen address")
	dailyAt := fs.String("daily-at", "", "run psp daily every day at HH:MM local time (empty = off)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	s := newServer(db, time.Now().Format("2006-01-02"))
	defer func() { s.db.Close() }()
	if c, err := llm.NewFromEnv(); err == nil {
		s.llm = c
	}
	srv := &http.Server{Addr: *addr, Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *dailyAt != "" {
		go scheduleDaily(ctx, *dailyAt, time.Now, func() {
			if err := runDaily(nil); err != nil {
				slog.Error("daily failed", "err", err)
			}
			s.reopen()
		})
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sh)
	}()
	slog.Info("serving", "addr", *addr, "llm", s.llm != nil)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// reopen swaps the connection after daily replaced psp.sqlite.
func (s *server) reopen() {
	db, err := openApp()
	if err != nil {
		slog.Error("reopen failed", "err", err)
		return
	}
	s.mu.Lock()
	old := s.db
	s.db, s.check, s.processed = db, checker(db, time.Now().Format("2006-01-02")), time.Now().Format("2006-01-02")
	s.mu.Unlock()
	old.Close()
}

func newServer(db *sql.DB, processed string) *server {
	return &server{db: db, check: checker(db, processed), processed: processed, limiter: newLimiter(5, time.Now), token: os.Getenv("PSP_INTERNAL_TOKEN")}
}

// scheduleDaily calls f every day at hh:mm; now is injected for tests.
func scheduleDaily(ctx context.Context, at string, now func() time.Time, f func()) {
	for {
		wait := untilNext(at, now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			f()
		}
	}
}

func untilNext(at string, now time.Time) time.Duration {
	var h, m int
	fmt.Sscanf(at, "%d:%d", &h, &m)
	next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next.Sub(now)
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /v1/search", s.search)
	mux.HandleFunc("POST /v1/quote", s.quote)
	mux.HandleFunc("POST /v1/check", s.checkClaim)
	mux.HandleFunc("POST /v1/check/structured", s.checkStructured)
	mux.HandleFunc("GET /v1/statements", s.statements)
	mux.HandleFunc("GET /v1/statements/{id}", s.statement)
	mux.HandleFunc("GET /v1/prints/{obdobi}/{ct}", s.printInfo)
	mux.HandleFunc("GET /v1/prints/changes", s.printChanges)
	mux.HandleFunc("GET /v1/metrics/weekly", s.weekly)
	mux.HandleFunc("GET /v1/status", s.status)
	mux.HandleFunc("GET /v1/clubs", s.clubs)
	mux.HandleFunc("GET /internal/llm/export", s.internal(s.llmExport))
	mux.HandleFunc("POST /internal/llm/import", s.internal(s.llmImport))
	mux.HandleFunc("GET /v1/methodology", s.methodology)
	mux.HandleFunc("GET /d/vote/{id}", s.page("vote"))
	mux.HandleFunc("GET /d/print/{id}", s.page("print"))
	mux.HandleFunc("GET /d/speech/{id}", s.page("speech"))
	mux.HandleFunc("GET /d/person/{id}", s.page("person"))
	mux.HandleFunc("GET /d/meeting/{org}/{schuze}", s.page("meeting"))
	mux.Handle("GET /", spa())
	return s.middleware(mux)
}

func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the limit applies to the API and evidence pages, not to the site's own assets
		limited := strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/d/")
		if limited && !s.limiter.allow(clientIP(r)) {
			w.Header().Set("Retry-After", "1")
			writeErr(w, http.StatusTooManyRequests, "rate_limited")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if strings.HasPrefix(r.URL.Path, "/d/") {
			w.Header().Set("Cache-Control", "public, max-age=86400")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=60")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" { // behind Caddy
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

// limiter is a per-address token bucket.
type limiter struct {
	mu   sync.Mutex
	rate float64
	now  func() time.Time
	b    map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(rate float64, now func() time.Time) *limiter {
	return &limiter{rate: rate, now: now, b: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	b, ok := l.b[key]
	if !ok {
		if len(l.b) > 100000 {
			l.b = map[string]*bucket{}
		}
		b = &bucket{tokens: l.rate, last: t}
		l.b[key] = b
	}
	b.tokens += t.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.rate {
		b.tokens = l.rate
	}
	b.last = t
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func writeJSONResp(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSONResp(w, code, map[string]string{"error": msg})
}

func qInt(r *http.Request, k string, d int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return d
}

// ---- search ---------------------------------------------------------------------------

type apiHit struct {
	Kind      string  `json:"kind"`
	URL       string  `json:"url"`
	SourceURL string  `json:"source_url"`
	Title     string  `json:"title"`
	Published string  `json:"published"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
	PSP       any     `json:"psp"`
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" {
		writeErr(w, 400, "missing_q")
		return
	}
	limit := qInt(r, "limit", 10)
	if limit < 1 || limit > 50 {
		limit = 10
	}
	kind := q.Get("kind")
	if kind == "" {
		kind = "speech"
	}
	var hits []apiHit
	if kind == "speech" || kind == "all" {
		hs, _, err := retrieval.Search(s.db, retrieval.Query{Text: text, IDOsoba: qInt(r, "id_osoba", 0), From: q.Get("od"), To: q.Get("do"), Obdobi: q.Get("obdobi"), Limit: limit})
		if err != nil {
			writeErr(w, 500, "search_failed")
			return
		}
		for _, h := range hs {
			title := fmt.Sprintf("%s, %s", h.Speaker, evidencepage.CzDate(h.Date))
			if h.Klub != "" {
				title = fmt.Sprintf("%s (%s), %s", h.Speaker, h.Klub, evidencepage.CzDate(h.Date))
			}
			hits = append(hits, apiHit{Kind: "speech", URL: publicURL() + fmt.Sprintf("/d/speech/%d", h.SpeechID), SourceURL: h.URL, Title: title,
				Published: h.Date, Snippet: h.Text, Score: h.Score, PSP: h})
		}
	}
	if kind == "print" || kind == "vote" || kind == "all" {
		ph, err := s.searchPrints(text, limit, kind)
		if err != nil {
			writeErr(w, 500, "search_failed")
			return
		}
		hits = append(hits, ph...)
	}
	if hits == nil {
		hits = []apiHit{}
	}
	writeJSONResp(w, 200, map[string]any{"retrieval": "lexical", "hits": hits})
}

// searchPrints matches print names of the two current periods (stems, all must match).
func (s *server) searchPrints(text string, limit int, kind string) ([]apiHit, error) {
	stems := retrieval.Stems(text)
	if len(stems) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT id_tisk, nazev_tisku, coalesce(uplny_nazev_tisku,'') FROM psp.tisky WHERE id_org_obd IN (173,174) ORDER BY id_tisk DESC`)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id    int64
		score float64
	}
	var cands []cand
	for rows.Next() {
		var id int64
		var a, b string
		rows.Scan(&id, &a, &b)
		have := map[string]bool{}
		for _, st := range retrieval.Stems(a + " " + b) {
			have[st] = true
		}
		n := 0
		for _, st := range stems {
			if have[st] {
				n++
			}
		}
		if n == len(stems) {
			cands = append(cands, cand{id, float64(n)})
		}
		if len(cands) >= limit {
			break
		}
	}
	rows.Close()
	var out []apiHit
	for _, c := range cands {
		p, err := evidencepage.LoadPrint(s.db, c.id)
		if err != nil {
			continue
		}
		if kind != "vote" {
			out = append(out, apiHit{Kind: "print", URL: publicURL() + fmt.Sprintf("/d/print/%d", c.id), SourceURL: p.SourceURL,
				Title: fmt.Sprintf("Sněmovní tisk %d (%s)", p.CT, p.Obdobi), Published: p.Submitted, Snippet: evidencepage.PrintSentence(p), Score: c.score,
				PSP: map[string]any{"id_tisk": c.id, "ct": p.CT, "obdobi": p.Obdobi}})
		}
		if p.FinalVoteURL != "" && kind != "print" {
			out = append(out, apiHit{Kind: "vote", URL: publicURL() + p.FinalVoteURL, SourceURL: p.SourceURL, Title: "Závěrečné hlasování: " + p.Title,
				Snippet: p.FinalVoteSentence, Score: c.score, PSP: map[string]any{"id_tisk": c.id}})
		}
	}
	return out, nil
}

// ---- quote ----------------------------------------------------------------------------

func (s *server) quote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Quote string `json:"quote"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Quote) == "" {
		writeErr(w, 400, "missing_quote")
		return
	}
	res, err := cite.Find(s.db, req.Quote)
	if err != nil {
		writeErr(w, 500, "quote_failed")
		return
	}
	out := map[string]any{"match": res.Match, "meaning": res.Meaning, "score": res.Score, "diff": res.Diff, "not_in_archive": res.NotCovered}
	if res.SpeechID != 0 {
		sp, err := evidencepage.LoadSpeech(s.db, res.SpeechID)
		if err == nil {
			out["speech"] = map[string]any{"id": res.SpeechID, "url": publicURL() + fmt.Sprintf("/d/speech/%d", res.SpeechID), "source_url": sp.SourceURL,
				"date": sp.Date, "speaker": sp.Speaker, "club": sp.Club, "role": sp.Role}
			if sp.AudioWindow != "" {
				out["audio"] = map[string]any{"index_url": sp.AudioIndexURL, "window": sp.AudioWindow, "offset_s": 120}
			}
		}
		out["span"] = map[string]any{"start": res.Start, "end": res.End, "quote": res.Text}
	}
	writeJSONResp(w, 200, out)
}

// ---- check ----------------------------------------------------------------------------

type checkReq struct {
	Claim     string         `json:"claim"`
	Date      string         `json:"date"`
	Structure *tab.Structure `json:"structure"`
	Obdobi    string         `json:"obdobi"`
}

func periodOfDate(d string) string {
	if d >= "2025-10-04" {
		return "2025ps"
	}
	return "2021ps"
}

func (s *server) checkStructured(w http.ResponseWriter, r *http.Request) {
	var req checkReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.Structure == nil {
		writeErr(w, 400, "missing_structure")
		return
	}
	if req.Obdobi == "" {
		req.Obdobi = periodOfDate(req.Date)
	}
	v := s.check.Check(*req.Structure, tab.Context{Date: req.Date, Obdobi: req.Obdobi})
	writeJSONResp(w, 200, map[string]any{"verdict": v, "structure": req.Structure})
}

func (s *server) checkClaim(w http.ResponseWriter, r *http.Request) {
	var req checkReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Claim) == "" {
		writeErr(w, 400, "missing_claim")
		return
	}
	if s.llm == nil {
		writeErr(w, 503, "llm_unavailable")
		return
	}
	system, _ := llm_prompts.Get(structPrompt)
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	o, err := s.llm.Chat(ctx, system, structUser(req.Date, "", "", req.Claim, req.Claim), 300, nil)
	raw, ok := llm.ExtractJSON(o.Content)
	var st tab.Structure
	if err != nil || !ok || json.Unmarshal(raw, &st) != nil {
		writeErr(w, 503, "llm_unavailable")
		return
	}
	if req.Obdobi == "" {
		req.Obdobi = periodOfDate(req.Date)
	}
	v := s.check.Check(st, tab.Context{Date: req.Date, Obdobi: req.Obdobi})
	writeJSONResp(w, 200, map[string]any{"verdict": v, "structure": st, "model": o.Model})
}

// ---- statements -------------------------------------------------------------------

type apiStatement struct {
	ID      string          `json:"id"`
	Claim   string          `json:"claim"`
	Quote   string          `json:"quote"`
	Kind    string          `json:"kind"`
	Class   *string         `json:"class"`
	Verdict json.RawMessage `json:"verdict"`
	PSP     map[string]any  `json:"psp"`
}

func (s *server) statementRows(where string, args []any, limit int) ([]apiStatement, error) {
	rows, err := s.db.Query(`SELECT st.id, st.claim, st.quote, st.kind, st.class, st.speech_id, st.start, st."end", st.checkworthy, p.date, p.url,
		coalesce(p.audio_window,''), coalesce(s.id_osoba,0), coalesce(s.id_klub,0), coalesce(s.id_tisk,0), s.role,
		v.label, v.reason, v.evidence, v.method
		FROM statement st JOIN speech s ON s.id = st.speech_id JOIN part p USING(id_steno)
		LEFT JOIN verdict v ON v.statement_id = st.id AND v.superseded_by IS NULL
		WHERE `+where+` ORDER BY p.date DESC, st.id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	var out []apiStatement
	var osoby, kluby []int64
	for rows.Next() {
		var a apiStatement
		var class, label, reason, evidence, method sql.NullString
		var speech, start, end, osoba, klub, tisk int64
		var cw float64
		var date, url, window, role string
		rows.Scan(&a.ID, &a.Claim, &a.Quote, &a.Kind, &class, &speech, &start, &end, &cw, &date, &url, &window, &osoba, &klub, &tisk, &role,
			&label, &reason, &evidence, &method)
		if class.Valid {
			a.Class = &class.String
		}
		if label.Valid {
			vb, _ := json.Marshal(map[string]any{"label": label.String, "reason": reason.String, "method": method.String, "evidence": json.RawMessage(evidence.String)})
			a.Verdict = vb
		} else {
			a.Verdict = json.RawMessage("null")
		}
		a.PSP = map[string]any{"speech_id": speech, "speech_url": publicURL() + fmt.Sprintf("/d/speech/%d", speech), "source_url": url, "date": date,
			"span": map[string]int64{"start": start, "end": end}, "id_osoba": osoba, "id_klub": klub, "id_tisk": tisk, "role": role, "checkworthy": cw}
		if window != "" {
			a.PSP["audio_window"] = window
		}
		osoby, kluby = append(osoby, osoba), append(kluby, klub)
		out = append(out, a)
	}
	rows.Close()
	for i := range out {
		out[i].PSP["speaker"] = evidencepage.PersonName(s.db, osoby[i])
		if kluby[i] != 0 {
			out[i].PSP["club"] = evidencepage.ClubAbbr(s.db, kluby[i])
		}
	}
	return out, nil
}

func (s *server) statements(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	add := func(cond string, v any) {
		where = append(where, cond)
		args = append(args, v)
	}
	if v := q.Get("class"); v != "" {
		add("st.class = ?", v)
	}
	if v := q.Get("label"); v != "" {
		add("v.label = ?", v)
	}
	if v := qInt(r, "id_klub", 0); v != 0 {
		add("s.id_klub = ?", v)
	}
	if v := qInt(r, "id_tisk", 0); v != 0 {
		add("s.id_tisk = ?", v)
	}
	if v := q.Get("od"); v != "" {
		add("p.date >= ?", v)
	}
	if v := q.Get("do"); v != "" {
		add("p.date <= ?", v)
	}
	if v := q.Get("cursor"); v != "" { // "date|id" of the last item
		parts := strings.SplitN(v, "|", 2)
		if len(parts) == 2 {
			where = append(where, "(p.date < ? OR (p.date = ? AND st.id > ?))")
			args = append(args, parts[0], parts[0], parts[1])
		}
	}
	limit := qInt(r, "limit", 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	list, err := s.statementRows(strings.Join(where, " AND "), args, limit)
	if err != nil {
		writeErr(w, 500, "query_failed")
		return
	}
	next := ""
	if len(list) == limit {
		last := list[len(list)-1]
		next = fmt.Sprintf("%s|%s", last.PSP["date"], last.ID)
	}
	if list == nil {
		list = []apiStatement{}
	}
	writeJSONResp(w, 200, map[string]any{"statements": list, "next_cursor": next})
}

func (s *server) statement(w http.ResponseWriter, r *http.Request) {
	list, err := s.statementRows("st.id = ?", []any{r.PathValue("id")}, 1)
	if err != nil {
		writeErr(w, 500, "query_failed")
		return
	}
	if len(list) == 0 {
		writeErr(w, 404, "not_found")
		return
	}
	// run history
	rows, _ := s.db.Query(`SELECT v.run_id, v.label, coalesce(v.reason,''), coalesce(v.superseded_by,0) FROM verdict v WHERE v.statement_id = ? ORDER BY v.run_id`, list[0].ID)
	var hist []map[string]any
	for rows != nil && rows.Next() {
		var run, sup int64
		var label, reason string
		rows.Scan(&run, &label, &reason, &sup)
		hist = append(hist, map[string]any{"run_id": run, "label": label, "reason": reason, "superseded_by": sup})
	}
	if rows != nil {
		rows.Close()
	}
	list[0].PSP["history"] = hist
	writeJSONResp(w, 200, list[0])
}

// ---- prints ---------------------------------------------------------------------------

func (s *server) printInfo(w http.ResponseWriter, r *http.Request) {
	org, ok := pspurl.OrgByPeriod[r.PathValue("obdobi")]
	ct, err := strconv.Atoi(r.PathValue("ct"))
	if !ok || err != nil {
		writeErr(w, 400, "bad_print")
		return
	}
	var id int64
	if err := s.db.QueryRow(`SELECT id_tisk FROM psp.tisky WHERE id_org_obd = ? AND ct = ? AND coalesce(cislo_za,0) = 0`, org, ct).Scan(&id); err != nil {
		writeErr(w, 404, "not_found")
		return
	}
	p, err := evidencepage.LoadPrint(s.db, id)
	if err != nil {
		writeErr(w, 500, "load_failed")
		return
	}
	out := map[string]any{"id_tisk": id, "ct": p.CT, "obdobi": p.Obdobi, "title": p.Title, "author": p.Author, "submitted": p.Submitted,
		"law_number": p.LawNumber, "steps": p.Steps, "source_url": p.SourceURL, "evidence_url": publicURL() + fmt.Sprintf("/d/print/%d", id)}
	var fv sql.NullInt64
	s.db.QueryRow(`SELECT id_hlasovani FROM psp.x_final_vote WHERE id_tisk = ?`, id).Scan(&fv)
	if fv.Valid {
		if v, err := evidencepage.LoadVote(s.db, fv.Int64); err == nil {
			out["final_vote"] = map[string]any{"id_hlasovani": fv.Int64, "date": v.Date, "result": evidencepage.ResultText(v.Result), "for": v.For,
				"against": v.Against, "abstained": v.Abstained, "clubs": v.Clubs, "url": publicURL() + fmt.Sprintf("/d/vote/%d", fv.Int64)}
		}
	}
	// speeches and stances
	type sp struct {
		ID      int64  `json:"speech_id"`
		Date    string `json:"date"`
		IDOsoba int64  `json:"id_osoba"`
		Role    string `json:"role"`
		Stance  string `json:"stance,omitempty"`
		Quote   string `json:"stance_quote,omitempty"`
	}
	rows, err := s.db.Query(`SELECT s.id, p.date, coalesce(s.id_osoba,0), s.role, coalesce(st.label,''), coalesce(st.quote,'')
		FROM speech s JOIN part p USING(id_steno) LEFT JOIN stance st ON st.utterance = s.utterance AND st.id_tisk = s.id_tisk AND st.superseded_by IS NULL
		WHERE s.id_tisk = ? AND s.id = s.utterance ORDER BY s.id`, id)
	if err == nil {
		var list []sp
		for rows.Next() {
			var x sp
			rows.Scan(&x.ID, &x.Date, &x.IDOsoba, &x.Role, &x.Stance, &x.Quote)
			list = append(list, x)
		}
		rows.Close()
		out["speeches"] = list
	}
	// class V per club (only match/not differ unless the gate is open, plan 1 §4.3)
	gates := map[string]any{}
	readJSON(P("recon", "publication_gates.json"), &gates)
	rows, err = s.db.Query(`SELECT coalesce(id_klub,0), label, count(*) FROM alignment WHERE id_tisk = ? AND superseded_by IS NULL GROUP BY 1, 2 ORDER BY 1, 2`, id)
	if err == nil {
		cv := map[string]map[string]int{}
		var keys []int64
		var labels []string
		var counts []int
		for rows.Next() {
			var k int64
			var l string
			var n int
			rows.Scan(&k, &l, &n)
			keys, labels, counts = append(keys, k), append(labels, l), append(counts, n)
		}
		rows.Close()
		for i, k := range keys {
			if labels[i] == "differ" && gates["publish_differ"] != true {
				continue
			}
			c := evidencepage.ClubAbbr(s.db, k)
			if cv[c] == nil {
				cv[c] = map[string]int{}
			}
			cv[c][labels[i]] = counts[i]
		}
		out["class_v_by_club"] = cv
	}
	writeJSONResp(w, 200, out)
}

func (s *server) printChanges(w http.ResponseWriter, r *http.Request) {
	since := r.URL.Query().Get("since")
	if since == "" {
		since = time.Now().AddDate(0, 0, -14).Format("2006-01-02")
	}
	rows, err := s.db.Query(`SELECT h.id_tisk, t.ct, t.id_org_obd, t.nazev_tisku, substr(h.datum,1,10), coalesce(a.popis_akce,'')
		FROM psp.hist h JOIN psp.tisky t USING(id_tisk) LEFT JOIN psp.prechody pr ON pr.id_prechod = h.id_prechod LEFT JOIN psp.typ_akce a ON a.id_akce = pr.id_akce
		WHERE substr(h.datum,1,10) >= ? AND h.datum NOT LIKE '3021%' AND t.id_org_obd IN (173,174) ORDER BY h.datum DESC, h.id_hist DESC LIMIT 200`, since)
	if err != nil {
		writeErr(w, 500, "query_failed")
		return
	}
	defer rows.Close()
	var list []map[string]any
	for rows.Next() {
		var id, ct int64
		var org int
		var naz, date, step string
		rows.Scan(&id, &ct, &org, &naz, &date, &step)
		list = append(list, map[string]any{"id_tisk": id, "ct": ct, "obdobi": pspurl.PeriodByOrg[org], "title": naz, "date": date, "step": step})
	}
	writeJSONResp(w, 200, map[string]any{"since": since, "changes": list})
}

func (s *server) weekly(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if to == "" {
		to = "9999"
	}
	rows, err := s.db.Query(`SELECT week, id_klub, metric, value, n FROM agg_week WHERE week >= ? AND week <= ? AND (? = 0 OR id_klub = ?) ORDER BY week, id_klub, metric`,
		from, to, qInt(r, "id_klub", 0), qInt(r, "id_klub", 0))
	if err != nil {
		writeErr(w, 500, "query_failed")
		return
	}
	defer rows.Close()
	var list []map[string]any
	for rows.Next() {
		var week, metric string
		var klub, n int64
		var v float64
		rows.Scan(&week, &klub, &metric, &v, &n)
		list = append(list, map[string]any{"week": week, "id_klub": klub, "metric": metric, "value": v, "n": n})
	}
	writeJSONResp(w, 200, map[string]any{"rows": list})
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"commit": gitCommit(), "processed": s.processed}
	one := func(key, q string) {
		var v sql.NullString
		s.db.QueryRow(q).Scan(&v)
		out[key] = v.String
	}
	one("last_speech_day", `SELECT max(date) FROM part`)
	one("last_vote_day", `SELECT max(date) FROM psp.x_vote`)
	one("last_steno_day", `SELECT max(substr(od_steno,1,10)) FROM psp.steno`)
	pending, oldest := s.llmQueue()
	out["llm_queue"] = map[string]any{"pending_units": pending, "oldest": oldest}
	rows, err := s.db.Query(`SELECT id, kind, coalesce(model,''), coalesce(prompt,''), started_at, coalesce(finished_at,''), coalesce(stats,'') FROM run ORDER BY id DESC LIMIT 10`)
	if err == nil {
		var runs []map[string]any
		for rows.Next() {
			var id int64
			var kind, model, prompt, st, fin, stats string
			rows.Scan(&id, &kind, &model, &prompt, &st, &fin, &stats)
			runs = append(runs, map[string]any{"id": id, "kind": kind, "model": model, "prompt": prompt, "started_at": st, "finished_at": fin, "stats": json.RawMessage(nonEmptyJSON(stats))})
		}
		rows.Close()
		out["runs"] = runs
	}
	var q map[string]any
	if readJSON(P("recon", "base_quality.json"), &q) == nil {
		out["quality"] = q
	}
	var changes any
	if readJSON(P("recon", "steno_changes.json"), &changes) == nil {
		out["changed_parts"] = changes
	}
	writeJSONResp(w, 200, out)
}

func nonEmptyJSON(s string) string {
	if json.Valid([]byte(s)) {
		return s
	}
	return "null"
}

// ---- evidence pages ---------------------------------------------------------------

func (s *server) page(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if kind == "meeting" {
			id, err = strconv.ParseInt(r.PathValue("org"), 10, 64)
		}
		if err != nil {
			http.Error(w, "bad id", 400)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var buf strings.Builder
		var lerr error
		switch kind {
		case "vote":
			var v evidencepage.Vote
			if v, lerr = evidencepage.LoadVote(s.db, id); lerr == nil {
				lerr = evidencepage.RenderVote(&buf, v, s.processed)
			}
		case "print":
			var p evidencepage.Print
			if p, lerr = evidencepage.LoadPrint(s.db, id); lerr == nil {
				lerr = evidencepage.RenderPrint(&buf, p, s.processed)
			}
		case "speech":
			var sp evidencepage.Speech
			if sp, lerr = evidencepage.LoadSpeech(s.db, id); lerr == nil {
				lerr = evidencepage.RenderSpeech(&buf, sp, s.processed)
			}
		case "person":
			var p evidencepage.Person
			if p, lerr = evidencepage.LoadPerson(s.db, id); lerr == nil {
				lerr = evidencepage.RenderPerson(&buf, p, s.processed)
			}
		case "meeting":
			sch, _ := strconv.Atoi(r.PathValue("schuze"))
			var m evidencepage.Meeting
			if m, lerr = evidencepage.LoadMeeting(s.db, int(id), sch); lerr == nil {
				lerr = evidencepage.RenderMeeting(&buf, m, s.processed)
			}
		}
		if lerr != nil {
			if errors.Is(lerr, sql.ErrNoRows) {
				http.Error(w, "nenalezeno", 404)
				return
			}
			slog.Error("page", "kind", kind, "id", id, "err", lerr)
			http.Error(w, "chyba", 500)
			return
		}
		w.Write([]byte(buf.String()))
	}
}

func (s *server) clubs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`SELECT DISTINCT k.id_klub, o.zkratka, k.id_obdobi FROM psp.x_klub k JOIN psp.organy o ON o.id_organ = k.id_klub
		WHERE k.id_obdobi IN (173,174) ORDER BY k.id_obdobi DESC, k.id_klub`)
	if err != nil {
		writeErr(w, 500, "query_failed")
		return
	}
	defer rows.Close()
	var list []map[string]any
	for rows.Next() {
		var id int64
		var z string
		var org int
		rows.Scan(&id, &z, &org)
		list = append(list, map[string]any{"id_klub": id, "zkratka": z, "obdobi": pspurl.PeriodByOrg[org]})
	}
	writeJSONResp(w, 200, map[string]any{"clubs": list})
}

// methodology returns the measured numbers the /metodika page shows.
func (s *server) methodology(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	for key, file := range map[string]string{"uc34": "uc34_eval.json", "uc36": "uc36_eval.json", "uc38": "uc38_eval.json",
		"uc38_chain": "uc38_eval_chain.json", "gates": "publication_gates.json"} {
		var v map[string]any
		if readJSON(P("recon", file), &v) == nil {
			delete(v, "failures")
			delete(v, "failures_sample")
			out[key] = v
		}
	}
	writeJSONResp(w, 200, out)
}

// spa serves the embedded web site; unknown paths get index.html (client-side routing).
func spa() http.Handler {
	sub, _ := fs.Sub(web.Build, "build/site")
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		b, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "web not built (cd web && npm run build)", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	})
}
