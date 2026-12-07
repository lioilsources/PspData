package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pspdata/internal/htmlx"
	"pspdata/internal/schema"
)

func init() {
	register("schema", "parse saved data page + description pages → recon/datasets.json, recon/schema.json", runSchema)
}

const dataPage = "https://www.psp.cz/sqw/hp.sqw?k=1300"

var descPages = []string{"1301", "1302", "1303", "1305", "1306", "1307", "1308", "1309", "1310"}

func loadPage(u string) ([]byte, error) {
	return os.ReadFile(filepath.Join(P("raw", "pages"), pageName(u)+".utf8.html"))
}

func runSchema(args []string) error {
	b, err := loadPage(dataPage)
	if err != nil {
		return err
	}
	doc, _ := htmlx.Parse(b)
	ds := schema.Datasets(doc, dataPage)
	md, _ := os.ReadFile(filepath.Join(P("raw", "pages"), pageName(dataPage)+".md"))
	license := between(string(md), "### Využití dat a licence k používání", "## Navigace")
	format := between(string(md), "### Formát dat", "### Typy dat")
	types := between(string(md), "### Typy dat sloupců v tabulkách", "### Využití dat")
	note := between(string(md), "Data obsahují úplný stav", "### Formát dat")
	if note != "" {
		note = "Data obsahují úplný stav" + note
	}
	if err := writeJSON(P("recon", "datasets.json"), map[string]any{
		"page": dataPage, "datasets": ds, "license_verbatim": strings.TrimSpace(license),
		"format_verbatim": strings.TrimSpace(format), "types_verbatim": strings.TrimSpace(types),
		"note_verbatim": strings.TrimSpace(note),
	}); err != nil {
		return err
	}
	var tables []schema.Table
	for _, k := range descPages {
		u := "https://www.psp.cz/sqw/hp.sqw?k=" + k
		b, err := loadPage(u)
		if err != nil {
			return fmt.Errorf("%s: %w", u, err)
		}
		d, _ := htmlx.Parse(b)
		tables = append(tables, schema.Tables(d, u)...)
	}
	fmt.Printf("datasets: %d, tables: %d\n", len(ds), len(tables))
	return writeJSON(P("recon", "schema.json"), map[string]any{"tables": tables})
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		s = s[:j]
	}
	return s
}
