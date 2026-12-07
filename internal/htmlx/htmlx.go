// Package htmlx holds small HTML helpers: charset decoding, link extraction,
// table extraction and a minimal HTML → Markdown converter that keeps tables.
package htmlx

import (
	"bytes"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// ToUTF8 decodes raw page bytes using the Content-Type header and <meta> tags.
func ToUTF8(raw []byte, contentType string) ([]byte, string, error) {
	_, name, _ := charset.DetermineEncoding(raw, contentType)
	r, err := charset.NewReader(bytes.NewReader(raw), contentType)
	if err != nil {
		return nil, name, err
	}
	b, err := io.ReadAll(r)
	return b, name, err
}

func Parse(utf8 []byte) (*html.Node, error) { return html.Parse(bytes.NewReader(utf8)) }

// Text returns the whitespace-normalised text of n.
func Text(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "br" {
			b.WriteString(" ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func Attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

// Find returns all element nodes with tag name.
func Find(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == tag {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return out
}

type Link struct {
	Text string `json:"text"`
	Href string `json:"href"`
	Abs  string `json:"abs"`
}

func Links(n *html.Node, base string) []Link {
	bu, _ := url.Parse(base)
	var out []Link
	for _, a := range Find(n, "a") {
		h := Attr(a, "href")
		if h == "" {
			continue
		}
		abs := h
		if bu != nil {
			if u, err := bu.Parse(h); err == nil {
				abs = u.String()
			}
		}
		out = append(out, Link{Text: Text(a), Href: h, Abs: abs})
	}
	return out
}

// Cell is a table cell with its text and links.
type Cell struct {
	Text  string `json:"text"`
	Links []Link `json:"links,omitempty"`
	TH    bool   `json:"th,omitempty"`
}

// Tables returns every <table> as rows of cells (nested tables are flattened into their own entries).
func Tables(n *html.Node, base string) [][][]Cell {
	var out [][][]Cell
	for _, t := range Find(n, "table") {
		var rows [][]Cell
		for _, tr := range Find(t, "tr") {
			// skip rows of nested tables
			if p := closest(tr, "table"); p != t {
				continue
			}
			var row []Cell
			for c := tr.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
					row = append(row, Cell{Text: Text(c), Links: Links(c, base), TH: c.Data == "th"})
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		out = append(out, rows)
	}
	return out
}

func closest(n *html.Node, tag string) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == tag {
			return p
		}
	}
	return nil
}

// Markdown converts HTML to a rough Markdown keeping headings, links, lists and tables.
func Markdown(n *html.Node, base string) string {
	bu, _ := url.Parse(base)
	var b strings.Builder
	var f func(*html.Node)
	abs := func(h string) string {
		if bu != nil {
			if u, err := bu.Parse(h); err == nil {
				return u.String()
			}
		}
		return h
	}
	inline := func(n *html.Node) string {
		var ib strings.Builder
		var g func(*html.Node)
		g = func(n *html.Node) {
			switch {
			case n.Type == html.TextNode:
				ib.WriteString(n.Data)
				return
			case n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style"):
				return
			case n.Type == html.ElementNode && n.Data == "a" && Attr(n, "href") != "":
				ib.WriteString("[" + Text(n) + "](" + abs(Attr(n, "href")) + ")")
				return
			case n.Type == html.ElementNode && n.Data == "br":
				ib.WriteString(" ")
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				g(c)
			}
		}
		g(n)
		return strings.Join(strings.Fields(ib.String()), " ")
	}
	f = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head":
				return
			case "h1", "h2", "h3", "h4", "h5", "h6":
				lvl := int(n.Data[1] - '0')
				b.WriteString("\n" + strings.Repeat("#", lvl) + " " + inline(n) + "\n\n")
				return
			case "p", "div":
				// div may contain block children; only emit inline if no block descendants
				if !hasBlock(n) {
					if t := inline(n); t != "" {
						b.WriteString(t + "\n\n")
					}
					return
				}
			case "li":
				b.WriteString("- " + inline(n) + "\n")
				return
			case "table":
				rows := 0
				for _, tr := range Find(n, "tr") {
					if closest(tr, "table") != n {
						continue
					}
					var cells []string
					for c := tr.FirstChild; c != nil; c = c.NextSibling {
						if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
							cells = append(cells, strings.ReplaceAll(inline(c), "|", "\\|"))
						}
					}
					if len(cells) == 0 {
						continue
					}
					b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
					if rows == 0 {
						b.WriteString("|" + strings.Repeat(" --- |", len(cells)) + "\n")
					}
					rows++
				}
				b.WriteString("\n")
				return
			}
		}
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" && n.Parent != nil && n.Parent.Data == "body" {
			b.WriteString(strings.TrimSpace(n.Data) + "\n\n")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return b.String()
}

func hasBlock(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			switch c.Data {
			case "p", "div", "table", "ul", "ol", "h1", "h2", "h3", "h4", "h5", "h6", "li":
				return true
			}
			if hasBlock(c) {
				return true
			}
		}
	}
	return false
}
