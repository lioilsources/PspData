// Package retrieval builds passages and the lexical index of app.sqlite and answers
// search queries (plan 1, §8.1, §8.2, §8.5).
package retrieval

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"pspdata/internal/czstem"
	"pspdata/internal/norm"
)

// MaxPassage is the target passage length in characters.
const MaxPassage = 700

// Span is a rune range [Start, End) in a speech text.
type Span struct{ Start, End int }

// Passages splits a speech text into consecutive paragraphs of at most MaxPassage
// characters; a longer paragraph is split at a sentence end (or a space).
func Passages(text string) []Span {
	rs := []rune(text)
	var paras []Span
	s := 0
	for i := 0; i <= len(rs); i++ {
		if i == len(rs) || rs[i] == '\n' {
			if i > s {
				paras = append(paras, Span{s, i})
			}
			s = i + 1
		}
	}
	var chunks []Span
	for _, p := range paras {
		for p.End-p.Start > MaxPassage {
			cut := splitPoint(rs, p.Start, p.Start+MaxPassage)
			chunks = append(chunks, Span{p.Start, cut})
			for cut < p.End && rs[cut] == ' ' {
				cut++
			}
			p.Start = cut
		}
		if p.End > p.Start {
			chunks = append(chunks, p)
		}
	}
	// merge consecutive paragraphs while they fit
	var out []Span
	for _, c := range chunks {
		if n := len(out); n > 0 && c.End-out[n-1].Start <= MaxPassage {
			out[n-1].End = c.End
			continue
		}
		out = append(out, c)
	}
	return out
}

// splitPoint finds the last sentence end (". ", "? ", "! ") in (from+MaxPassage/2, limit],
// else the last space, else limit.
func splitPoint(rs []rune, from, limit int) int {
	lo := from + MaxPassage/2
	for i := limit - 1; i > lo; i-- {
		if (rs[i-1] == '.' || rs[i-1] == '?' || rs[i-1] == '!') && rs[i] == ' ' {
			return i
		}
	}
	for i := limit - 1; i > lo; i-- {
		if rs[i] == ' ' {
			return i
		}
	}
	return limit
}

// Stems returns the index form of a text: folded, stemmed comparison tokens.
func Stems(text string) []string {
	ws := norm.Words(text)
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, czstem.Stem(norm.Fold(w)))
	}
	return out
}

func isNumber(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) && r != ',' && r != '.' {
			return false
		}
	}
	return s != ""
}

// MatchQuery builds an FTS5 query from free text. op is "AND" or "OR". Numbers count
// twice (as in Pravdoměr) by repeating the term in OR queries.
func MatchQuery(text, op string) string {
	seen := map[string]bool{}
	var terms []string
	for _, s := range Stems(text) {
		if seen[s] || s == "" {
			continue
		}
		seen[s] = true
		t := `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
		terms = append(terms, t)
		if op == "OR" && isNumber(s) {
			terms = append(terms, t)
		}
	}
	return strings.Join(terms, " "+op+" ")
}

// Query is a search request.
type Query struct {
	Text    string
	IDOsoba int
	From    string // YYYY-MM-DD
	To      string
	Obdobi  string
	Limit   int
	Offset  int
}

// Hit is one search result (one passage).
type Hit struct {
	PassageID   int64   `json:"passage_id"`
	SpeechID    int64   `json:"speech_id"`
	Utterance   int64   `json:"utterance"`
	Start       int     `json:"start"`
	End         int     `json:"end"`
	Text        string  `json:"text"`
	Score       float64 `json:"score"`
	IDOsoba     *int64  `json:"id_osoba"`
	Speaker     string  `json:"speaker"`
	Role        string  `json:"role"`
	IDKlub      *int64  `json:"id_klub"`
	Klub        string  `json:"klub,omitempty"`
	Date        string  `json:"date"`
	Obdobi      string  `json:"obdobi"`
	Schuze      int     `json:"schuze"`
	URL         string  `json:"url"`
	AudioWindow *string `json:"audio_window"`
	IDTisk      *int64  `json:"id_tisk"`
}

// Search ranks passages by BM25. It tries AND of all terms first and falls back to OR.
func Search(db *sql.DB, q Query) ([]Hit, string, error) {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 20
	}
	for _, op := range []string{"AND", "OR"} {
		m := MatchQuery(q.Text, op)
		if m == "" {
			return nil, op, nil
		}
		hits, err := run(db, m, q)
		if err != nil {
			return nil, op, err
		}
		if len(hits) > 0 || op == "OR" {
			return hits, op, nil
		}
	}
	return nil, "", nil
}

func run(db *sql.DB, match string, q Query) ([]Hit, error) {
	where := []string{"passage_fts MATCH ?"}
	args := []any{match}
	if q.IDOsoba > 0 {
		where = append(where, "s.id_osoba = ?")
		args = append(args, q.IDOsoba)
	}
	if q.From != "" {
		where = append(where, "p.date >= ?")
		args = append(args, q.From)
	}
	if q.To != "" {
		where = append(where, "p.date <= ?")
		args = append(args, q.To)
	}
	if q.Obdobi != "" {
		where = append(where, "p.obdobi = ?")
		args = append(args, q.Obdobi)
	}
	args = append(args, q.Limit, q.Offset)
	rows, err := db.Query(`SELECT ps.id, s.id, s.utterance, ps.start, ps."end", s.text, bm25(passage_fts),
		s.id_osoba, s.label, s.role, s.id_klub, coalesce(o.zkratka,''), p.date, p.obdobi, p.schuze, p.url, p.audio_window, s.id_tisk
		FROM passage_fts JOIN passage ps ON ps.id = passage_fts.rowid
		JOIN speech s ON s.id = ps.speech_id JOIN part p ON p.id_steno = s.id_steno
		LEFT JOIN psp.organy o ON o.id_organ = s.id_klub
		WHERE `+strings.Join(where, " AND ")+` ORDER BY bm25(passage_fts) LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		var text string
		var osoba, klub, tisk sql.NullInt64
		var win sql.NullString
		if err := rows.Scan(&h.PassageID, &h.SpeechID, &h.Utterance, &h.Start, &h.End, &text, &h.Score,
			&osoba, &h.Speaker, &h.Role, &klub, &h.Klub, &h.Date, &h.Obdobi, &h.Schuze, &h.URL, &win, &tisk); err != nil {
			return nil, err
		}
		h.Text = SliceRunes(text, h.Start, h.End)
		h.Score = -h.Score
		h.IDOsoba, h.IDKlub, h.IDTisk = ptr(osoba), ptr(klub), ptr(tisk)
		if win.Valid {
			h.AudioWindow = &win.String
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

// SliceRunes returns runes [a, b) of s.
func SliceRunes(s string, a, b int) string {
	if a < 0 {
		a = 0
	}
	i, n := 0, 0
	start, end := len(s), len(s)
	for i < len(s) {
		if n == a {
			start = i
		}
		if n == b {
			end = i
			break
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
		n++
	}
	if a >= n && start == len(s) {
		return ""
	}
	return s[start:end]
}

// RareTerms returns up to k stems of text ordered by ascending document frequency.
func RareTerms(db *sql.DB, text string, k int) ([]string, error) {
	type tf struct {
		s string
		n int
	}
	seen := map[string]bool{}
	var ts []tf
	for _, s := range Stems(text) {
		if seen[s] || utf8.RuneCountInString(s) < 3 {
			continue
		}
		seen[s] = true
		n, err := DocFreq(db, s)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		ts = append(ts, tf{s, n})
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].n < ts[j].n })
	var out []string
	for i := 0; i < len(ts) && i < k; i++ {
		out = append(out, ts[i].s)
	}
	return out, nil
}

// DocFreq is the number of passages containing the stem.
func DocFreq(db *sql.DB, stem string) (int, error) {
	var n int
	err := db.QueryRow(`SELECT doc FROM passage_vocab WHERE term = ?`, stem).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}

// IDF returns log(N/df) weights for stems (unknown stems get the maximum weight).
func IDF(db *sql.DB, stems []string) (map[string]float64, error) {
	var total int
	if err := db.QueryRow(`SELECT count(*) FROM passage`).Scan(&total); err != nil {
		return nil, err
	}
	if total == 0 {
		total = 1
	}
	out := map[string]float64{}
	for _, s := range stems {
		if _, ok := out[s]; ok {
			continue
		}
		df, err := DocFreq(db, s)
		if err != nil {
			return nil, err
		}
		if df < 1 {
			df = 1
		}
		out[s] = math.Log(float64(total+1) / float64(df))
	}
	return out, nil
}
