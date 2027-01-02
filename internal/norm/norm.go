// Package norm normalises stenographic text (rules N1–N2 of plan 1, §7.3) and produces
// the comparison form used for quotes and search: lowercase tokens with rune offsets
// into the display text, without punctuation and without stenographer notes.
package norm

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Clean applies N2 to already decoded text (N1 is the cp1250 decoder in package steno):
// NFC, U+2060 and other invisible format characters removed, non-breaking spaces to
// spaces, runs of white space collapsed inside a paragraph, paragraphs separated by "\n".
func Clean(s string) string {
	s = norm.NFC.String(s)
	var paras []string
	for _, line := range strings.Split(s, "\n") {
		var b strings.Builder
		space := false
		for _, r := range line {
			switch {
			case r == 0x2060 || r == 0x200b || r == 0x200c || r == 0x200d || r == 0xfeff || r == 0x00ad:
				continue
			case r == 0x00a0 || r == 0x202f || r == 0x2007 || unicode.IsSpace(r):
				space = true
				continue
			}
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
		if b.Len() > 0 {
			paras = append(paras, b.String())
		}
	}
	return strings.Join(paras, "\n")
}

// Token is one comparison token with its rune span [Start, End) in the source text.
type Token struct {
	Text       string
	Start, End int
}

// IsNote reports whether a parenthesised string (without the parentheses) is a
// stenographer note: it starts with an upper-case letter or a digit and is shorter
// than 300 characters, e.g. "Potlesk." or "9.10 hodin".
func IsNote(inner string) bool {
	if utf8.RuneCountInString(inner) >= 300 {
		return false
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(inner))
	return unicode.IsUpper(r) || unicode.IsDigit(r)
}

// noteSpans returns rune spans of stenographer notes including the parentheses.
func noteSpans(rs []rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(rs); i++ {
		if rs[i] != '(' {
			continue
		}
		depth := 0
		for j := i; j < len(rs) && j-i < 302; j++ {
			if rs[j] == '(' {
				depth++
			} else if rs[j] == ')' {
				depth--
				if depth == 0 {
					if IsNote(string(rs[i+1 : j])) {
						out = append(out, [2]int{i, j + 1})
						i = j
					}
					break
				}
			}
		}
	}
	return out
}

func foldRune(r rune) rune {
	switch r {
	case '„', '“', '”', '‟', '«', '»', '‚', '‘', '’', '‛', '`', '´':
		return '"'
	case '–', '—', '‒', '―', '−':
		return '-'
	}
	return unicode.ToLower(r)
}

// Tokens splits text into comparison tokens. Letters and digits form tokens; a dot or
// comma between two digits stays inside the token ("1.5", "10,5"). Everything else is a
// separator. Stenographer notes are skipped.
func Tokens(text string) []Token {
	rs := []rune(text)
	skip := noteSpans(rs)
	var out []Token
	var cur []rune
	start := -1
	flush := func(end int) {
		if len(cur) > 0 {
			out = append(out, Token{Text: string(cur), Start: start, End: end})
		}
		cur, start = cur[:0], -1
	}
	k := 0
	for i := 0; i < len(rs); i++ {
		if k < len(skip) && i == skip[k][0] {
			flush(i)
			i = skip[k][1] - 1
			k++
			continue
		}
		if unicode.Is(unicode.Cf, rs[i]) {
			continue // invisible format characters (U+2060 …) never split a word
		}
		r := foldRune(rs[i])
		inner := (r == '.' || r == ',') && len(cur) > 0 && unicode.IsDigit(cur[len(cur)-1]) && i+1 < len(rs) && unicode.IsDigit(rs[i+1])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || inner || unicode.Is(unicode.Mn, r) {
			if start < 0 {
				start = i
			}
			cur = append(cur, r)
			continue
		}
		flush(i)
	}
	flush(len(rs))
	return out
}

// Words returns only the token texts.
func Words(text string) []string {
	ts := Tokens(text)
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Text
	}
	return out
}

// Key is the comparison form of a short string (tokens joined by single spaces).
func Key(text string) string { return strings.Join(Words(text), " ") }

// Fold removes diacritics from a lower-case token (for stems and FTS).
func Fold(s string) string {
	d := norm.NFD.String(s)
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
