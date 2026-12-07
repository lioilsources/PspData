// Package schema extracts dataset and table descriptions from the psp.cz open-data pages.
package schema

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"pspdata/internal/htmlx"
)

type Dataset struct {
	Section     string `json:"section"`
	File        string `json:"file"`
	URL         string `json:"url"`
	Description string `json:"description_verbatim"`
	DescURL     string `json:"description_url,omitempty"`
	StatedSize  string `json:"stated_size"`
	StatedFreq  string `json:"stated_update"`
}

var reParen = regexp.MustCompile(`\(ZIP,\s*(.*?),\s*(aktualizace[^)]*)\)`)

// Datasets parses the table on hp.sqw?k=1300.
func Datasets(doc *html.Node, base string) []Dataset {
	var out []Dataset
	section := ""
	for _, t := range htmlx.Tables(doc, base) {
		for _, row := range t {
			if len(row) == 1 {
				section = row[0].Text
				continue
			}
			if len(row) < 2 || len(row[0].Links) == 0 || !strings.HasSuffix(strings.ToLower(row[0].Links[0].Abs), ".zip") {
				continue
			}
			d := Dataset{Section: section, File: row[0].Text, URL: row[0].Links[0].Abs, Description: row[1].Text}
			if len(row[1].Links) > 0 {
				d.DescURL = row[1].Links[0].Abs
			}
			if m := reParen.FindStringSubmatch(row[1].Text); m != nil {
				d.StatedSize, d.StatedFreq = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			}
			out = append(out, d)
		}
	}
	return out
}

type Column struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description_verbatim"`
}

type Ref struct {
	Column string `json:"column"`
	Table  string `json:"ref_table"`
	RefCol string `json:"ref_column"`
}

type Table struct {
	Name     string   `json:"table"`
	Page     string   `json:"page"`
	Intro    string   `json:"intro_verbatim"`
	FileNote string   `json:"file_note,omitempty"`
	Columns  []Column `json:"columns"`
	Refs     []Ref    `json:"refs"`
	Extra    []string `json:"notes_after,omitempty"`
}

var reRef = regexp.MustCompile(`([a-z_]+):([a-z_]+)`)
var reFile = regexp.MustCompile(`(?i)(V souborech uložena jako[^.]*\.unl[^.]*\.?)`)

// Tables parses "## Tabulka X" sections of a description page.
func Tables(doc *html.Node, page string) []Table {
	var out []Table
	var cur *Table
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "h2", "h3":
				txt := htmlx.Text(n)
				if strings.HasPrefix(txt, "Tabulka ") {
					out = append(out, Table{Name: strings.TrimPrefix(txt, "Tabulka "), Page: page})
					cur = &out[len(out)-1]
				} else {
					cur = nil
				}
				return
			case "p":
				if cur != nil {
					t := htmlx.Text(n)
					if len(cur.Columns) == 0 {
						cur.Intro = strings.TrimSpace(cur.Intro + " " + t)
					} else {
						cur.Extra = append(cur.Extra, t)
					}
					if m := reFile.FindString(t); m != "" {
						cur.FileNote = m
					}
				}
				return
			case "table":
				if cur != nil && len(cur.Columns) == 0 {
					for _, tr := range htmlx.Find(n, "tr") {
						var cells []string
						for c := tr.FirstChild; c != nil; c = c.NextSibling {
							if c.Type == html.ElementNode && c.Data == "td" {
								cells = append(cells, htmlx.Text(c))
							}
						}
						if len(cells) >= 3 && cells[0] != "Sloupec" {
							col := Column{Name: cells[0], Type: cells[1], Description: cells[2]}
							cur.Columns = append(cur.Columns, col)
							for _, m := range reRef.FindAllStringSubmatch(cells[2], -1) {
								cur.Refs = append(cur.Refs, Ref{Column: cells[0], Table: m[1], RefCol: m[2]})
							}
						}
					}
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}
