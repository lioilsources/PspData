package main

import (
	"fmt"
	"regexp"
	"strings"

	"pspdata/internal/htmlx"
)

func init() {
	register("tisky", "tisky: document links of a seeded sample of 20 prints (tiskt.sqw pages only; documents are behind robots-disallowed orig2.sqw) → recon/tisky.json", runTisky)
}

var reDocFile = regexp.MustCompile(`(?i)\.(pdf|docx?|rtf|xlsx?|zip|htm)$`)

func runTisky(args []string) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	// seeded sample: 20 prints across periods 6–10 and types (druh)
	rows, err := queryRows(db, `SELECT t.id_tisk, t.ct, t.cislo_za, t.id_druh, d.druh_tisku, t.id_org_obd, t.nazev_tisku FROM tisky t JOIN druh_tisku d ON d.id_druh_tisku=t.id_druh
		WHERE t.id_org_obd BETWEEN 170 AND 174 ORDER BY ((t.id_tisk*2654435761) % 1000003) LIMIT 400`)
	if err != nil {
		rows, err = queryRows(db, `SELECT t.id_tisk, t.ct, t.cislo_za, t.id_druh, t.id_druh AS druh_tisku, t.id_org_obd, t.nazev_tisku FROM tisky t
			WHERE t.id_org_obd BETWEEN 170 AND 174 ORDER BY ((t.id_tisk*2654435761) % 1000003) LIMIT 400`)
		if err != nil {
			return err
		}
	}
	// pick at most 2 per (druh) and 4 per period, up to 20
	perDruh, perObd := map[any]int{}, map[any]int{}
	var pick []map[string]any
	for _, r := range rows {
		if len(pick) >= 20 || perDruh[r["id_druh"]] >= 2 || perObd[r["id_org_obd"]] >= 4 {
			continue
		}
		perDruh[r["id_druh"]]++
		perObd[r["id_org_obd"]]++
		pick = append(pick, r)
	}
	var out []map[string]any
	fmtCount := map[string]int{}
	totalDocs := 0
	for _, r := range pick {
		o := toInt(r["id_org_obd"]) - 164
		u := fmt.Sprintf("https://www.psp.cz/sqw/text/tiskt.sqw?O=%d&CT=%d&CT1=%d", o, toInt(r["ct"]), toInt(r["cislo_za"]))
		sp, b, err := savePage(u, P("raw", "tisky_sample"))
		if err != nil {
			return err
		}
		item := map[string]any{"tisk": r, "url": u, "status": sp.Status}
		if b != nil {
			doc, _ := htmlx.Parse(b)
			var docs []map[string]string
			for _, l := range htmlx.Links(doc, u) {
				if strings.Contains(l.Href, "orig2.sqw") {
					ext := ""
					if m := reDocFile.FindStringSubmatch(l.Text); m != nil {
						ext = strings.ToLower(m[1])
						fmtCount[ext]++
					}
					docs = append(docs, map[string]string{"text": l.Text, "href": l.Href, "ext": ext})
				}
			}
			totalDocs += len(docs)
			item["documents"] = docs
		}
		out = append(out, item)
	}
	q := func(s string) any { v, _ := queryRows(db, s); return v }
	res := map[string]any{
		"sample": out, "formats_in_sample": fmtCount, "documents_in_sample": totalDocs,
		"robots_note":              "document downloads are /sqw/text/orig2.sqw?idd=… which psp.cz robots.txt disallows; no document was downloaded, page counts and scan share could not be measured",
		"t_url_by_period":          q(`SELECT id_org_obd, count(*) AS tisky, sum(t_url IS NOT NULL AND t_url<>'') AS with_t_url FROM tisky WHERE id_org_obd BETWEEN 165 AND 174 GROUP BY id_org_obd`),
		"tisky_by_period_and_druh": q(`SELECT id_org_obd, id_druh, count(*) AS n FROM tisky WHERE id_org_obd BETWEEN 170 AND 174 GROUP BY 1,2 ORDER BY 1,3 DESC`),
		"tisky_za_by_period":       q(`SELECT t.id_org_obd, count(*) AS n FROM tisky_za z JOIN tisky t USING(id_tisk) WHERE t.id_org_obd BETWEEN 165 AND 174 GROUP BY 1`),
		"eklep_links":              q(`SELECT (SELECT count(*) FROM tisk_eklep) AS tisk_eklep, (SELECT count(*) FROM tz_eklep) AS tz_eklep`),
		"eklep_sample":             q(`SELECT * FROM tisk_eklep LIMIT 3`),
		"hist_last_30_days":        q(`SELECT substr(datum,1,10) AS den, count(*) AS kroky FROM hist WHERE datum >= date('now','-30 day') GROUP BY 1 ORDER BY 1 DESC`),
		"hist_datum_format_sample": q(`SELECT datum FROM hist ORDER BY id_hist DESC LIMIT 3`),
		"senat": q(`SELECT (SELECT count(*) FROM se_tisk) AS se_tisk, (SELECT count(*) FROM psp2senat) AS vazby, (SELECT count(DISTINCT id_psp) FROM psp2senat) AS psp_tisky_s_vazbou,
			(SELECT count(*) FROM psp2senat p WHERE NOT EXISTS (SELECT 1 FROM se_tisk s WHERE s.id_tisk=p.id_senat)) AS orphan_senat,
			(SELECT count(*) FROM psp2senat p WHERE NOT EXISTS (SELECT 1 FROM tisky t WHERE t.id_tisk=p.id_psp)) AS orphan_psp`),
		"senat_by_typ":      q(`SELECT typ, count(*) AS n FROM psp2senat GROUP BY typ`),
		"se_tisk_by_obdobi": q(`SELECT id_obdobi, count(*) AS n FROM se_tisk GROUP BY 1 ORDER BY 1`),
	}
	return writeJSON(P("recon", "tisky.json"), res)
}

func toInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		var n int
		fmt.Sscan(x, &n)
		return n
	}
	return 0
}
