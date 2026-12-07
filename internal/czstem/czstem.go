// Package czstem is a light Czech stemmer after Dolamic and Savoy ("light": case and
// possessive endings only, no derivational suffixes). It works on lower-case tokens
// without diacritics (norm.Fold), so the index and the query agree even when one side
// lacks diacritics. Every stem keeps at least three letters.
package czstem

import "strings"

var caseSuffixes = [][]string{
	5: {"atech"},
	4: {"etem", "atum"},
	3: {"ech", "ich", "eho", "emi", "emu", "ete", "eti", "iho", "imi", "imu", "ach", "ata", "aty", "ych", "ama", "ami", "ove", "ovi", "ymi"},
	2: {"em", "es", "im", "um", "at", "am", "os", "us", "ym", "mi", "ou"},
	1: {"a", "e", "i", "o", "u", "y"},
}

var possessive = []string{"ov", "in", "uv"}

// Stem returns the stem of a folded lower-case token. Tokens with digits are returned
// unchanged.
func Stem(w string) string {
	for _, r := range w {
		if r >= '0' && r <= '9' {
			return w
		}
	}
	n := len([]rune(w))
	if n <= 3 {
		return w
	}
	for k := 5; k >= 1; k-- {
		if n-k < 3 {
			continue
		}
		done := false
		for _, s := range caseSuffixes[k] {
			if strings.HasSuffix(w, s) {
				w, n, done = w[:len(w)-len(s)], n-k, true
				break
			}
		}
		if done {
			break
		}
	}
	if n > 5 {
		for _, s := range possessive {
			if strings.HasSuffix(w, s) {
				w = w[:len(w)-len(s)]
				break
			}
		}
	}
	return w
}
