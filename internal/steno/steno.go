// Package steno parses one part ("turn", sNNNMMM.htm) of a psp.cz stenographic record
// into speeches. Markup (checked on 2017ps–2025ps samples):
//
//	<!-- sttm -->(9.10 hodin)<!-- ettm -->            start time of the part
//	(pokračuje Věra Kovářová)                         speech continued from the previous part
//	<p><a href="/sqw/detail.sqw?id=6214">Předsedající Věra Kovářová</a>: text…</p>
//	<a href="bqbs/b00990201.htm" class="bqbs">        start/continuation of an agenda item
//	(Potlesk.) (Jednání přerušeno v 9.11 hodin.)      stenographer notes in parentheses
package steno

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/charmap"
)

type Speech struct {
	Obdobi    string   `json:"obdobi"`
	Schuze    int      `json:"schuze"`
	Cast      int      `json:"cast"`
	Poradi    int      `json:"poradi"`
	IDOsoba   int      `json:"id_osoba"`
	Aname     int      `json:"aname,omitempty"`
	IDSource  string   `json:"id_source,omitempty"`
	Label     string   `json:"label"`
	Jmeno     string   `json:"jmeno,omitempty"`
	Funkce    string   `json:"funkce,omitempty"`
	Text      string   `json:"text"`
	URL       string   `json:"url"`
	CasOd     string   `json:"cas_od,omitempty"`
	CasDo     string   `json:"cas_do,omitempty"`
	Pokracuje bool     `json:"pokracuje,omitempty"`
	BodRefs   []string `json:"bod_refs,omitempty"`
}

type Part struct {
	Start      string   // "9.10" from sttm, empty if missing
	Continued  string   // name in "(pokračuje …)"
	Speeches   []Speech // in order
	Notes      []string // all parenthesised notes
	WordJoiner int      // count of U+2060 characters
	Unlinked   int      // paragraphs that look like a speaker header without a person link
	Chars      int
}

var reSttm = regexp.MustCompile(`<!-- sttm -->\s*\(([0-9]{1,2}[.:][0-9]{2})\s*hodin\)\s*<!-- ettm -->`)
var reCont = regexp.MustCompile(`\(pokračuje\s+([^)]+)\)`)
var reID = regexp.MustCompile(`detail\.sqw\?id=(\d+)`)
var reAname = regexp.MustCompile(`^r(\d+)$`)
var reChrome = regexp.MustCompile(`(?s)<!-- s[hxy] -->.*?<!-- e[hxy] -->`)

// speakerAnchor reports whether n is a speaker anchor: a person link (2025ps zip markup)
// or a named anchor rN (older markup, person resolved via rec.aname).
func speakerAnchor(n *html.Node) (id, aname int, ok bool) {
	if n.Type != html.ElementNode || n.Data != "a" {
		return 0, 0, false
	}
	if m := reID.FindStringSubmatch(attr(n, "href")); m != nil {
		id, _ = strconv.Atoi(m[1])
		ok = true
	}
	for _, k := range []string{"id", "name"} {
		if m := reAname.FindStringSubmatch(attr(n, k)); m != nil {
			aname, _ = strconv.Atoi(m[1])
			ok = true
		}
	}
	if !ok && attr(n, "href") == "#" {
		ok, aname = true, -1 // 2017ps markup: anonymous anchor, resolved by order in rec
	}
	return
}

var reNote = regexp.MustCompile(`\(([^()]{1,300})\)`)
var reUnlinked = regexp.MustCompile(`^(Poslan|Předsed|Místopředsed|Ministr|Senátor|Prezident|Veřejn|Guvern|Náměst)[^:]{3,120}: `)

func Decode(raw []byte) string {
	b, err := charmap.Windows1250.NewDecoder().Bytes(raw)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

func text(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && n.Data == "br" {
			b.WriteString(" ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return b.String()
}

func norm(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	return strings.Join(strings.Fields(s), " ")
}

// ParsePart parses one part file (raw cp1250 bytes).
func ParsePart(raw []byte) Part {
	p := parsePart(raw)
	if p.Chars == 0 {
		// 2006ps markup: the text sits inside a layout table cell; the content region is
		// delimited by <!-- eh --> … <!-- sf -->. Parse only that region.
		src := Decode(raw)
		if i := strings.Index(src, "<!-- eh -->"); i >= 0 {
			if j := strings.Index(src[i:], "<!-- sf -->"); j > 0 {
				start := ""
				if m := reSttm.FindString(src); m != "" {
					start = m
				}
				inner := "<html><body>" + start + src[i+len("<!-- eh -->"):i+j] + "</body></html>"
				enc, err := charmap.Windows1250.NewEncoder().String(inner)
				if err == nil {
					p = parsePart([]byte(enc))
				}
			}
		}
	}
	k := 0
	for i := range p.Speeches {
		if p.Speeches[i].Aname == -1 {
			k++
			p.Speeches[i].Aname = -k
		}
	}
	return p
}

func parsePart(raw []byte) Part {
	src := reChrome.ReplaceAllString(Decode(raw), "")
	var p Part
	if m := reSttm.FindStringSubmatch(src); m != nil {
		p.Start = strings.Replace(m[1], ":", ".", 1)
	}
	p.WordJoiner = strings.Count(src, "⁠") + strings.Count(src, "&#x2060;")
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return p
	}
	var body *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil && body == nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if body == nil {
		return p
	}
	cur := -1
	var pendingBod []string
	appendText := func(t string) {
		t = norm(t)
		if t == "" {
			return
		}
		for _, m := range reNote.FindAllStringSubmatch(t, -1) {
			p.Notes = append(p.Notes, m[1])
		}
		p.Chars += len([]rune(t))
		if m := reCont.FindStringSubmatch(t); m != nil && (cur < 0 || (len(p.Speeches) == 1 && p.Speeches[0].Label == "")) {
			if cur >= 0 {
				p.Speeches = p.Speeches[:0]
			}
			cur = -1
		}
		if cur < 0 {
			if m := reCont.FindStringSubmatch(t); m != nil {
				p.Continued = strings.TrimSpace(m[1])
				p.Speeches = append(p.Speeches, Speech{Label: p.Continued, Pokracuje: true, BodRefs: pendingBod})
				pendingBod = nil
				cur = 0
				rest := strings.TrimSpace(strings.Replace(t, m[0], "", 1))
				if rest != "" {
					p.Speeches[cur].Text = rest
				}
				return
			}
			// text before the first speaker (e.g. opening note)
			p.Speeches = append(p.Speeches, Speech{Label: "", Text: t})
			cur = 0
			return
		}
		if reUnlinked.MatchString(t) {
			p.Unlinked++
		}
		if p.Speeches[cur].Text == "" {
			p.Speeches[cur].Text = t
		} else {
			p.Speeches[cur].Text += "\n" + t
		}
	}
	// walk block-level children; a speaker starts with <a href=detail.sqw?id=N> as first meaningful node of a <p>
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "a" && strings.Contains(attr(c, "class"), "bqbs") {
				pendingBod = append(pendingBod, attr(c, "href"))
				if cur >= 0 {
					p.Speeches[cur].BodRefs = append(p.Speeches[cur].BodRefs, attr(c, "href"))
				}
				continue
			}
			if c.Type == html.ElementNode && c.Data == "p" {
				// speaker?
				first := firstMeaningful(c)
				if first != nil && first.Type == html.ElementNode && first.Data == "a" {
					if id, an, ok := speakerAnchor(first); ok && norm(text(first)) != "" {
						label := norm(text(first))
						rest := ""
						for s := first.NextSibling; s != nil; s = s.NextSibling {
							rest += text(s)
						}
						// text after the anchor may sit outside the <b> wrappers
						for anc := first.Parent; anc != nil && anc != c; anc = anc.Parent {
							for s := anc.NextSibling; s != nil; s = s.NextSibling {
								rest += text(s)
							}
						}
						rest = strings.TrimLeft(norm(rest), ": ")
						p.Speeches = append(p.Speeches, Speech{IDOsoba: id, Aname: an, Label: label, BodRefs: pendingBod})
						pendingBod = nil
						cur = len(p.Speeches) - 1
						appendText(rest)
						continue
					}
				}
				// ordinary paragraph (the HTML5 parser closes unclosed <p> at the next <p>)
				var buf bytes.Buffer
				for s := c.FirstChild; s != nil; s = s.NextSibling {
					if s.Type == html.ElementNode && s.Data == "a" && strings.Contains(attr(s, "class"), "bqbs") {
						pendingBod = append(pendingBod, attr(s, "href"))
						if cur >= 0 {
							p.Speeches[cur].BodRefs = append(p.Speeches[cur].BodRefs, attr(s, "href"))
						}
						continue
					}
					buf.WriteString(text(s))
				}
				appendText(buf.String())
				continue
			}
			if c.Type == html.ElementNode && c.Data == "a" {
				if id, an, ok := speakerAnchor(c); ok && norm(text(c)) != "" {
					p.Speeches = append(p.Speeches, Speech{IDOsoba: id, Aname: an, Label: norm(text(c)), BodRefs: pendingBod})
					pendingBod = nil
					cur = len(p.Speeches) - 1
					if s := c.NextSibling; s != nil && s.Type == html.TextNode {
						s.Data = strings.TrimLeft(s.Data, ": ")
					}
					continue
				}
			}
			if c.Type == html.TextNode {
				appendText(c.Data)
				continue
			}
			if c.Type == html.ElementNode && (c.Data == "div" || c.Data == "span" || c.Data == "font" || c.Data == "b" || c.Data == "i") {
				walk(c)
			}
		}
	}
	walk(body)
	return p
}

func firstMeaningful(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode && strings.TrimSpace(strings.ReplaceAll(c.Data, " ", " ")) == "" {
			continue
		}
		if c.Type == html.ElementNode && (c.Data == "b" || c.Data == "strong") {
			if f := firstMeaningful(c); f != nil {
				return f
			}
		}
		return c
	}
	return nil
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}
