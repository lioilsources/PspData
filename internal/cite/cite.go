// Package cite finds a quotation in the archive (plan 1, §8.4): exact token match first,
// then an approximate match by local alignment of stems. Thresholds follow microtest
// R7b: score ≥ 0.60 found, 0.25–0.60 partial, below not_found.
package cite

import (
	"database/sql"
	"strings"

	"pspdata/internal/czstem"
	"pspdata/internal/norm"
	"pspdata/internal/retrieval"
)

const (
	FoundAt   = 0.60
	PartialAt = 0.25
	// MinPartialTokens: a partial match needs a run of at least this many matched words;
	// shorter overlaps are common phrases ("je povinností daňového poplatníka").
	MinPartialTokens = 8
)

// NotCovered lists what the archive does not contain; returned with every not_found.
var NotCovered = []string{
	"jednání výborů a komisí",
	"tiskové konference a rozhovory mimo jednací sál",
	"neveřejné části schůzí",
	"jednání mimo indexovaná volební období",
	"části, které ještě nebyly zpracovány",
}

// WordDiff is one aligned token pair; an empty side means insertion or deletion.
type WordDiff struct {
	Quote   string `json:"quote,omitempty"`
	Archive string `json:"archive,omitempty"`
	Same    bool   `json:"same"`
}

// Result of a quote lookup.
type Result struct {
	Match      string     `json:"match"` // exact | found | partial | not_found
	Meaning    string     `json:"meaning,omitempty"`
	Score      float64    `json:"score"`
	Matched    int        `json:"matched_words,omitempty"`
	SpeechID   int64      `json:"speech_id,omitempty"`
	Start      int        `json:"start"` // rune offsets into speech.text
	End        int        `json:"end"`
	Text       string     `json:"text,omitempty"` // archive text of the matched span
	Diff       []WordDiff `json:"diff,omitempty"`
	NotCovered []string   `json:"not_covered,omitempty"`
}

type tok struct {
	word, stem string
	start, end int
}

func tokens(text string) []tok {
	ts := norm.Tokens(text)
	out := make([]tok, len(ts))
	for i, t := range ts {
		out[i] = tok{t.Text, czstem.Stem(norm.Fold(t.Text)), t.Start, t.End}
	}
	return out
}

// Candidates returns speech ids that may contain the quote: passages matching the rarest
// stems (AND of four, then OR of six), at most limit speeches in BM25 order.
func Candidates(db *sql.DB, quote string, limit int) ([]int64, error) {
	rare, err := retrieval.RareTerms(db, quote, 6)
	if err != nil || len(rare) == 0 {
		return nil, err
	}
	q := func(terms []string, op string) ([]int64, error) {
		parts := make([]string, len(terms))
		for i, t := range terms {
			parts[i] = `"` + t + `"`
		}
		rows, err := db.Query(`SELECT ps.speech_id FROM passage_fts JOIN passage ps ON ps.id = passage_fts.rowid
			WHERE passage_fts MATCH ? ORDER BY bm25(passage_fts) LIMIT ?`, strings.Join(parts, " "+op+" "), limit*3)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []int64
		seen := map[int64]bool{}
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out, rows.Err()
	}
	k := 4
	if len(rare) < k {
		k = len(rare)
	}
	ids, err := q(rare[:k], "AND")
	if err != nil {
		return nil, err
	}
	if len(ids) < limit {
		more, err := q(rare, "OR")
		if err != nil {
			return nil, err
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range more {
			if !seen[id] {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

// Find looks the quote up among candidate speeches and returns the best result.
func Find(db *sql.DB, quote string) (Result, error) {
	q := tokens(quote)
	if len(q) == 0 {
		return notFound(), nil
	}
	ids, err := Candidates(db, quote, 50)
	if err != nil {
		return Result{}, err
	}
	stems := make([]string, len(q))
	for i, t := range q {
		stems[i] = t.stem
	}
	w, err := retrieval.IDF(db, stems)
	if err != nil {
		return Result{}, err
	}
	best := notFound()
	for _, id := range ids {
		var text string
		if err := db.QueryRow(`SELECT text FROM speech WHERE id = ?`, id).Scan(&text); err != nil {
			return Result{}, err
		}
		r := match(q, text, w)
		if rank[r.Match] > rank[best.Match] || (rank[r.Match] == rank[best.Match] && r.Score > best.Score) {
			r.SpeechID = id
			best = r
			if r.Match == "exact" {
				break
			}
		}
	}
	if best.Match == "not_found" {
		return notFound(), nil
	}
	return best, nil
}

var rank = map[string]int{"not_found": 0, "partial": 1, "found": 2, "exact": 3}

func notFound() Result {
	return Result{Match: "not_found", Meaning: "unverifiable", NotCovered: NotCovered}
}

// MatchText compares a quote with one text with uniform token weights (tests, checks).
func MatchText(quote, text string) Result { return match(tokens(quote), text, nil) }

// match compares quote tokens with a speech text. The score is the IDF-weighted share of
// quote tokens inside the best local alignment (uniform weights when w is nil), so that
// shared parliamentary formulas weigh little and names and numbers weigh a lot.
func match(q []tok, text string, w map[string]float64) Result {
	s := tokens(text)
	// exact: contiguous token sequence
	for i := 0; i+len(q) <= len(s); i++ {
		ok := true
		for j := range q {
			if s[i+j].word != q[j].word {
				ok = false
				break
			}
		}
		if ok {
			a, b := s[i].start, s[i+len(q)-1].end
			return Result{Match: "exact", Score: 1, Start: a, End: b, Text: retrieval.SliceRunes(text, a, b)}
		}
	}
	// approximate: Smith–Waterman on stems (match +1, mismatch −1, gap −1: a run must be mostly matches);
	// score = matched tokens / quote tokens
	n, m := len(q), len(s)
	if m == 0 {
		return Result{Match: "not_found"}
	}
	H := make([][]int32, n+1)
	for i := range H {
		H[i] = make([]int32, m+1)
	}
	var bi, bj int
	var bv int32
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			d := H[i-1][j-1] - 1
			if q[i-1].stem == s[j-1].stem {
				d = H[i-1][j-1] + 1
			}
			v := d
			if x := H[i-1][j] - 1; x > v {
				v = x
			}
			if x := H[i][j-1] - 1; x > v {
				v = x
			}
			if v < 0 {
				v = 0
			}
			H[i][j] = v
			if v > bv {
				bv, bi, bj = v, i, j
			}
		}
	}
	if bv == 0 {
		return Result{Match: "not_found"}
	}
	// traceback
	var diff []WordDiff
	i, j := bi, bj
	matched := 0
	end := s[bj-1].end
	start := end
	for i > 0 && j > 0 && H[i][j] > 0 {
		same := q[i-1].stem == s[j-1].stem
		switch {
		case same && H[i][j] == H[i-1][j-1]+1:
			diff = append(diff, WordDiff{q[i-1].word, s[j-1].word, true})
			matched++
			start = s[j-1].start
			i, j = i-1, j-1
		case !same && H[i][j] == H[i-1][j-1]-1:
			diff = append(diff, WordDiff{q[i-1].word, s[j-1].word, false})
			start = s[j-1].start
			i, j = i-1, j-1
		case H[i][j] == H[i-1][j]-1:
			diff = append(diff, WordDiff{Quote: q[i-1].word})
			i--
		default:
			diff = append(diff, WordDiff{Archive: s[j-1].word})
			start = s[j-1].start
			j--
		}
	}
	for l, r := 0, len(diff)-1; l < r; l, r = l+1, r-1 {
		diff[l], diff[r] = diff[r], diff[l]
	}
	weight := func(t tok) float64 {
		if w == nil {
			return 1
		}
		return w[t.stem]
	}
	var got, all float64
	for _, t := range q {
		all += weight(t)
	}
	for _, d := range diff {
		if d.Same {
			for _, t := range q {
				if t.word == d.Quote {
					got += weight(t)
					break
				}
			}
		}
	}
	score := 0.0
	if all > 0 {
		score = got / all
	}
	res := Result{Score: score, Matched: matched, Start: start, End: end, Text: retrieval.SliceRunes(text, start, end), Diff: diff}
	switch {
	case score >= FoundAt && (matched >= MinPartialTokens || matched*10 >= n*9):
		res.Match = "found"
	case score >= PartialAt && matched >= MinPartialTokens:
		res.Match = "partial"
	default:
		res.Match = "not_found"
	}
	return res
}
