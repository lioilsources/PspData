package main

import (
	"encoding/json"
	"fmt"
	"os"
	"pspdata/internal/schema"
	"sort"
	"strings"
)

func init() {
	register("handoff", "compose the numeric tables of PSP_RECON_HANDOFF.md from recon/*.json → recon/handoff_tables.md (prose is written by hand, A6)", runHandoff)
}

func rj(name string) map[string]any {
	var m map[string]any
	if err := readJSON(P("recon", name), &m); err != nil {
		return nil
	}
	return m
}

func rja(name string) []any {
	var a []any
	readJSON(P("recon", name), &a)
	return a
}

func f(v any) string {
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%.2f", x)
	case nil:
		return "–"
	default:
		return strings.ReplaceAll(fmt.Sprint(x), "|", "\\|")
	}
}

func runHandoff(args []string) error {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	// sec 3 — datasets
	ds := rj("datasets.json")
	inv := rj("inventory.json")
	zipInfo := map[string]map[string]any{}
	for _, z := range inv["zips"].([]any) {
		m := z.(map[string]any)
		zipInfo[m["file"].(string)] = m
	}
	w("### T3 Datové sady (recon/datasets.json, recon/inventory.json)\n\n| Sekce | Soubor | URL | Popis doslova | Velikost uvedená | Skutečná (B) | Last-Modified |\n|---|---|---|---|---|---|---|\n")
	for _, d := range ds["datasets"].([]any) {
		m := d.(map[string]any)
		z := zipInfo[m["file"].(string)]
		w("| %s | %s | %s | %s | %s | %s | %s |\n", f(m["section"]), f(m["file"]), f(m["url"]), f(m["description_verbatim"]), f(m["stated_size"]), f(z["size"]), f(z["last_modified"]))
	}

	// sec 4 — schema per file
	var sc schemaFile
	readJSON(P("recon", "schema.json"), &sc)
	w("\n### T4 Soubory ZIPů (recon/inventory.json; sloupce, typy a popisy z recon/schema.json, popis zkrácen na 70 znaků)\n\n")
	tdoc := map[string]schemaTable{}
	for _, t := range sc.Tables {
		tdoc[t.Name] = schemaTable{t.Columns, t.FileNote}
	}
	files := inv["files"].([]any)
	seenOnce := map[string]bool{}
	for _, x := range files {
		m := x.(map[string]any)
		file := m["file"].(string)
		if (file == "omluvy.unl" || file == "zmatecne.unl") && seenOnce[file] {
			continue
		}
		seenOnce[file] = true
		w("**%s / %s** → `%s` · řádků %s · sloupců %v (dok. %s) · %s", f(m["zip"]), file, f(m["table"]), f(m["rows"]), keys(m["columns_histogram"]), f(m["doc_columns"]), f(m["encoding"]))
		if file == "omluvy.unl" || file == "zmatecne.unl" {
			w(" · identická kopie v každém hl-*.zip")
		}
		if a, ok := m["anomalies"].([]any); ok && len(a) > 0 {
			w(" · **anomálie:** %s", f(a))
		}
		w("\n")
		if seenOnce["table:"+f(m["table"])] {
			w("- sloupce a ukázky jako u prvního souboru tabulky `%s` výše\n\n", f(m["table"]))
			continue
		}
		seenOnce["table:"+f(m["table"])] = true
		td := tdoc[f(m["table"])]
		cols, _ := m["columns"].([]any)
		var parts []string
		for i, c := range cols {
			cm := c.(map[string]any)
			d := ""
			if i < len(td.cols) {
				d = td.cols[i].Description
				if r := []rune(d); len(r) > 70 {
					d = string(r[:70]) + "…"
				}
			}
			np := ""
			if v, _ := cm["null_pct"].(float64); v > 0 {
				np = fmt.Sprintf(" [%s%% null]", f(v))
			}
			pers := ""
			if cm["personal"] == true {
				pers = " **[osobní údaj]**"
			}
			parts = append(parts, fmt.Sprintf("`%s` %s%s%s — %s", f(cm["name"]), f(cm["doc_type"]), np, pers, d))
		}
		if len(parts) > 0 {
			w("%s", "- "+strings.Join(parts, "\n- ")+"\n")
		}
		if sm, ok := m["samples_utf8"].([]any); ok {
			for _, r := range sm {
				var cells []string
				for _, c := range r.([]any) {
					cs := fmt.Sprint(c)
					if len([]rune(cs)) > 30 {
						cs = string([]rune(cs)[:30]) + "…"
					}
					cells = append(cells, cs)
				}
				w("  - ukázka: `%s`\n", strings.ReplaceAll(strings.Join(cells, "|"), "`", "'"))
			}
		}
		w("\n")
	}
	w("Dokumentované tabulky bez souboru: %s. Soubory bez dokumentace: %s.\n", f(inv["documented_tables_without_file"]), f(inv["files_without_documentation"]))

	// sec 5 — integrity + coverage
	lk := rj("links.json")
	w("\n### T5a Referenční integrita (recon/links.json → integrity)\n\n| Vazba | → | řádků s hodnotou | osiřelých | %% |\n|---|---|---|---|---|\n")
	for _, x := range lk["integrity"].([]any) {
		m := x.(map[string]any)
		if m["status"] != nil || m["error"] != nil {
			w("| %s | %s | %s | | |\n", f(m["from"]), f(m["to"]), f(firstNonNil(m["status"], m["error"])))
			continue
		}
		w("| %s | %s | %s | %s | %s |\n", f(m["from"]), f(m["to"]), f(m["rows_with_value"]), f(m["orphans"]), f(m["orphan_pct"]))
	}
	w("\n### T5b Pokrytí vazeb po obdobích, Q29.1 (recon/links.json → coverage_q29_1), v procentech\n\n| Období | hlasování | hlas→bod | hlas→tisk (bod) | hlas→tisk (hist) | hlas→tisk (kterékoli) | vystoupení | vyst.→bod | vyst.→tisk | vyst. s id_osoba | řečník = poslanec období | poslanec s klubem v den |\n|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, x := range lk["coverage_q29_1"].([]any) {
		m := x.(map[string]any)
		w("| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", f(m["period"]), f(m["votes"]), f(m["vote_to_bod_pct"]), f(m["vote_to_tisk_via_bod_pct"]), f(m["vote_to_tisk_via_hist_pct"]), f(m["vote_to_tisk_any_pct"]),
			f(m["speeches"]), f(m["speech_to_bod_pct"]), f(m["speech_to_tisk_pct"]), f(m["speech_with_id_osoba_pct"]), f(m["speech_by_mp_of_period_pct"]), f(m["speech_by_mp_with_club_on_day_pct_of_mp_speeches"]))
	}
	w("\n### T5c Dvojice poslanec × tisk, Q29.2 (recon/links.json → pairs_q29_2)\n\n| Období | s projevem | s hlasem | obojí | různých tisků v „obojí“ |\n|---|---|---|---|---|\n")
	for _, x := range lk["pairs_q29_2"].([]any) {
		m := x.(map[string]any)
		w("| %s | %s | %s | %s | %s |\n", f(m["period"]), f(m["pairs_mp_tisk_with_speech"]), f(m["pairs_mp_tisk_with_cast_vote"]), f(m["pairs_with_both"]), f(m["distinct_tisky_in_both"]))
	}
	cn := rj("counts.json")
	w("\n### T5d Objemy po obdobích (recon/counts.json → per_period)\n\n| Období | poslanci | kluby | schůze | body | hlasování | hlasy | tisky | části steno | schůze se steno | jednací dny steno | vystoupení (rec) | steno od–do |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, x := range cn["per_period"].([]any) {
		m := x.(map[string]any)
		w("| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s–%s |\n", f(m["period"]), f(m["poslanci"]), f(m["kluby"]), f(m["schuze"]), f(m["body"]), f(m["hlasovani"]), f(m["hlasy"]), f(m["tisky"]),
			f(m["steno_casti"]), f(m["steno_schuze"]), f(m["steno_dny"]), f(m["recnicka_vystoupeni"]), f(m["steno_min_den"]), f(m["steno_max_den"]))
	}
	w("\nGlobálně: %s\n", f(cn["global"]))
	w("\n### T5e Typy otázek PSP-QA, Q31.1 + Q31.3 (recon/counts.json → qa_types_q31)\n\n")
	for _, x := range cn["qa_types_q31"].([]any) {
		m := x.(map[string]any)
		w("**%s** — „%s“ · možných otázek **%s** · nepravdivé varianty: %s (na fakt %s, celkem %s)\n\n", f(m["id"]), f(m["question_template"]), f(m["count"]), f(m["false_variant_q31_3"]), f(m["false_variants_per_fact"]), f(m["false_variants_total"]))
		w("- SQL počtu: `%s`\n", f(m["count_sql"]))
		if ex, ok := m["examples"].([]any); ok {
			for _, e := range ex {
				bj, _ := json.Marshal(e)
				s := string(bj)
				if r := []rune(s); len(r) > 220 {
					s = string(r[:220]) + "…"
				}
				w("- příklad: `%s`\n", s)
			}
		}
		w("\n")
	}

	// sec 7 — audio
	days := rj("audio_days.json")
	byP := map[string]int{}
	after := map[string]int{}
	for _, d := range days["days"].([]any) {
		m := d.(map[string]any)
		byP[m["period"].(string)]++
		if m["date"].(string) > "2023-07-26" {
			after[m["period"].(string)]++
		}
	}
	type agg struct{ n, win, steno float64 }
	dsum := map[string]*agg{}
	for _, x := range rja("audio_dayindex.json") {
		m := x.(map[string]any)
		p := m["period"].(string)
		if dsum[p] == nil {
			dsum[p] = &agg{}
		}
		ws, _ := m["windows"].([]any)
		st := 0
		for _, wv := range ws {
			if su, ok := wv.(map[string]any)["steno_urls"].([]any); ok && len(su) > 0 {
				st++
			}
		}
		dsum[p].n++
		dsum[p].win += float64(len(ws))
		dsum[p].steno += float64(st)
	}
	w("\n### T7 Audio po obdobích (recon/audio_days.json, recon/audio_dayindex.json; velikost okna 13,42 MB z recon/audio_probe.json)\n\n| Období | dní s audiem | z toho po 2023-07-26 | vzorek dní | oken/den (vše) | oken/den se steno | odhad hodin řeči (okna se steno × 10 min) | odhad hodin po 2023-07-26 | odhad GB (všechna okna × 13,42 MB) |\n|---|---|---|---|---|---|---|---|---|\n")
	var ps []string
	for p := range byP {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	var totH, totAfter, totGB float64
	for _, p := range ps {
		a := dsum[p]
		if a == nil || a.n == 0 {
			continue
		}
		wd, sd := a.win/a.n, a.steno/a.n
		h := float64(byP[p]) * sd * 10 / 60
		ha := float64(after[p]) * sd * 10 / 60
		gb := float64(byP[p]) * wd * 13.42 / 1000
		totH, totAfter, totGB = totH+h, totAfter+ha, totGB+gb
		w("| %s | %d | %d | %d | %.1f | %.1f | %.0f | %.0f | %.0f |\n", p, byP[p], after[p], int(a.n), wd, sd, h, ha, gb)
	}
	w("| **celkem** | | | | | | **%.0f** | **%.0f** | **%.0f** |\n", totH, totAfter, totGB)

	// sec 8 numbers are written by hand from asr_baseline/clipmatch/detector_fp
	os.MkdirAll(P("recon"), 0o755)
	return os.WriteFile(P("recon", "handoff_tables.md"), []byte(b.String()), 0o644)
}

func keys(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return "–"
	}
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return strings.Join(k, "/")
}

func firstNonNil(a ...any) any {
	for _, x := range a {
		if x != nil {
			return x
		}
	}
	return nil
}

type schemaTable struct {
	cols []schema.Column
	note string
}

func init() {
	register("assemble", "assemble <handoff dir> <out>: fill markers in <dir>/prose.md from <dir>/*.md and recon/*.json → <out>", runAssemble)
}

func readOr(path, def string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	return strings.TrimRight(string(b), "\n")
}

func section(tables, title string) string {
	i := strings.Index(tables, "### "+title)
	if i < 0 {
		return ""
	}
	s := tables[i:]
	if j := strings.Index(s[4:], "\n### "); j >= 0 {
		s = s[:j+4]
	}
	return strings.TrimRight(s, "\n")
}

func runAssemble(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("assemble <dir> <out>")
	}
	dir, out := args[0], args[1]
	prose := readOr(dir+"/prose.md", "")
	tables := readOr(P("recon", "handoff_tables.md"), "")
	pv := rj("pravdomat.json")
	var p strings.Builder
	if pv != nil {
		fmt.Fprintf(&p, "**Nalezeno.** %s\n\n", f(pv["name_note"]))
		repo := pv["repo"].(map[string]any)
		fmt.Fprintf(&p, "- Repo: `%s`, větev `%s`, HEAD `%s` (čteno jen lokálně, nic nezapsáno).\n", f(repo["remote"]), f(repo["branch"]), f(repo["head"]))
		ms := pv["milestones"].(map[string]any)
		var mk []string
		for k := range ms {
			mk = append(mk, k)
		}
		sort.Strings(mk)
		for _, k := range mk {
			fmt.Fprintf(&p, "- %s: %s\n", k, f(ms[k]))
		}
		fmt.Fprintf(&p, "- Dokumenty: %s\n", f(pv["docs_exist"]))
		fmt.Fprintf(&p, "- Kde běží: %s\n", f(pv["where_runs"]))
		fmt.Fprintf(&p, "- Rozhraní zdroje dat (shrnutí): %s\n", f(pv["retrieval_interface_note"]))
		fmt.Fprintf(&p, "- Plánované detektory hlasu (QP.3, Q32.1): %s\n", f(pv["planned_voice_detectors"]))
		fmt.Fprintf(&p, "- Plánované ASR: %s\n\n", f(pv["planned_asr"]))
		vb := pv["verbatim"].(map[string]any)
		order := []struct{ k, title, lang string }{
			{"plan_zasady_kap2", "Plán kap. 2 — Zásady (doslova)", "md"},
			{"plan_milniky_kap9", "Plán kap. 9 — Milníky", "md"},
			{"plan_metriky_kap10", "Plán kap. 10 — Metriky kvality", "md"},
			{"api_claim_verdict", "docs/API.md — `claim`, `verdict`, `claims_summary` (schéma důkazu a citace)", "md"},
			{"go_claims_types", "api/internal/claims/types.go — Claim, Query, FactCheck, Evidence, Verdict, Summary", "go"},
			{"go_quote_span", "api/internal/quote/quote.go — gate citací (hlavička)", "go"},
			{"go_search_interface", "api/internal/search/search.go — rozhraní zdroje dat pro retrieval", "go"},
			{"sql_claims", "api/internal/store/migrations/0002_claims.up.sql", "sql"},
			{"m2_zasady_v_kodu", "docs/M2_CLAIMS.md — Zásady v kódu", "md"},
			{"m2_co_chybi", "docs/M2_CLAIMS.md — Co chybí (PSP jako primární zdroj)", "md"},
			{"models_table", "docs/PRAVDOMER_MODELS.md — Doporučení v jedné tabulce", "md"},
			{"models_asr_9", "docs/PRAVDOMER_MODELS.md — ASR", "md"},
			{"models_voice_video_7", "docs/PRAVDOMER_MODELS.md — 7. Video deepfake a syntetický hlas", "md"},
			{"sources_psp_row", "docs/PRAVDOMER_SOURCES.md — řádek PSP", "md"},
			{"sources_hlidac_row", "docs/PRAVDOMER_SOURCES.md — řádek Hlídač státu", "md"},
		}
		for _, o := range order {
			v := f(vb[o.k])
			v = strings.ReplaceAll(v, "\\|", "|")
			fence := "````"
			fmt.Fprintf(&p, "#### %s\n\n%s%s\n%s\n%s\n\n", o.title, fence, o.lang, v, fence)
		}
	} else {
		p.WriteString("nenalezeno")
	}
	repl := map[string]string{
		"{{T3}}":     section(tables, "T3"),
		"{{T4}}":     section(tables, "T4"),
		"{{T5}}":     strings.Join([]string{section(tables, "T5a"), section(tables, "T5b"), section(tables, "T5c"), section(tables, "T5d"), section(tables, "T5e")}, "\n\n"),
		"{{T7}}":     section(tables, "T7"),
		"{{S8}}":     readOr(dir+"/s8.md", "(mikrotesty ještě neproběhly)"),
		"{{S12}}":    readOr(dir+"/s12.md", ""),
		"{{S1_R7}}":  readOr(dir+"/s1_r7.md", "čísla v sekci 8"),
		"{{S14_R7}}": readOr(dir+"/s14_r7.md", "R7: viz sekce 8."),
		"{{K0}}":     readOr(dir+"/k0.md", ""),
		"{{MODELS}}": readOr(dir+"/models.txt", ""),
		"{{REPORT}}": "````md\n" + readOr(dir+"/report.md", "") + "\n````",
		"{{COMMIT}}": readOr(dir+"/commit.txt", "(viz git log)"),
		"{{P}}":      p.String(),
	}
	for k, v := range repl {
		prose = strings.ReplaceAll(prose, k, v)
	}
	if err := os.WriteFile(out, []byte(prose+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes\n", out, len(prose))
	return nil
}
