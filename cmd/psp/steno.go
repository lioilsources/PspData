package main

import (
	"archive/zip"
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pspdata/internal/htmlx"
	"pspdata/internal/steno"
)

func init() {
	register("steno", "steno fetch [--obdobi 2021ps,2025ps] [--recheck-days 14]: meeting ZIPs, parts of running meetings, audio day indexes; recon modes: sample|sizes|parse|all", runSteno)
}

type stenoZip struct {
	Period string `json:"period"`
	Schuze int    `json:"schuze"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	Status int    `json:"status"`
	LM     string `json:"last_modified"`
}

var reZipLink = regexp.MustCompile(`^(\d{3})schuz\.zip$`)

func stenoZipIndex(label string) ([]stenoZip, error) {
	u := "https://www.psp.cz/eknih/" + label + "/stenprot/zip/index.htm"
	sp, b, err := savePage(u, P("raw", "pages"))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("%s: HTTP %d", u, sp.Status)
	}
	doc, _ := htmlx.Parse(b)
	var out []stenoZip
	seen := map[string]bool{}
	for _, l := range htmlx.Links(doc, u) {
		if m := reZipLink.FindStringSubmatch(l.Href); m != nil && !seen[l.Abs] {
			seen[l.Abs] = true
			n, _ := strconv.Atoi(m[1])
			out = append(out, stenoZip{Period: label, Schuze: n, URL: l.Abs})
		}
	}
	return out, nil
}

func runSteno(args []string) error {
	mode := "all"
	if len(args) > 0 {
		mode = args[0]
	}
	if mode == "fetch" {
		return runStenoFetch(args[1:])
	}
	if mode == "sample" || mode == "all" {
		if err := stenoSample(); err != nil {
			return err
		}
	}
	if mode == "parse" || mode == "sample" || mode == "all" {
		if err := stenoParse(); err != nil {
			return err
		}
	}
	if mode == "sizes" || mode == "all" {
		if err := stenoSizes(); err != nil {
			return err
		}
	}
	return nil
}

// stenoSizes HEADs every per-meeting steno ZIP of every period.
func stenoSizes() error {
	var all []stenoZip
	var errs []string
	for _, p := range periods {
		zs, err := stenoZipIndex(p.Label)
		if err != nil {
			errs = append(errs, p.Label+": "+err.Error())
			continue
		}
		for i := range zs {
			m, err := client.Head(zs[i].URL)
			if err != nil {
				errs = append(errs, zs[i].URL+": "+err.Error())
				continue
			}
			zs[i].Size, zs[i].Status, zs[i].LM = m.Size, m.Status, m.H("Last-Modified")
		}
		fmt.Printf("%s: %d zips\n", p.Label, len(zs))
		all = append(all, zs...)
		writeJSON(P("recon", "steno_sizes.json"), map[string]any{"zips": all, "errors": errs})
	}
	return writeJSON(P("recon", "steno_sizes.json"), map[string]any{"zips": all, "errors": errs})
}

type sampleMeeting struct {
	Period string `json:"period"`
	IDOrg  int    `json:"id_org"`
	Schuze int    `json:"schuze"`
	Kind   string `json:"kind"`
	Parts  int    `json:"parts_in_index"`
	Night  int    `json:"night_parts_in_index"`
}

func pickSample(db *sql.DB) ([]sampleMeeting, error) {
	var out []sampleMeeting
	for _, p := range periods[len(periods)-3:] {
		q := func(kind, order, where string) error {
			row := db.QueryRow(`SELECT schuze, count(*) AS n, sum(od_t >= 1320 OR (od_t >= 0 AND od_t < 300)) AS night FROM steno
				WHERE id_org=? GROUP BY schuze HAVING n >= 3 `+where+` ORDER BY `+order+` LIMIT 1`, p.ID)
			var s, n, night int
			if err := row.Scan(&s, &n, &night); err != nil {
				return err
			}
			for _, x := range out {
				if x.Period == p.Label && x.Schuze == s {
					return nil
				}
			}
			out = append(out, sampleMeeting{p.Label, p.ID, s, kind, n, night})
			return nil
		}
		if err := q("short", "n ASC, schuze", ""); err != nil {
			return nil, err
		}
		if err := q("long", "n DESC, schuze", ""); err != nil {
			return nil, err
		}
		if err := q("night", "night DESC, n ASC, schuze", "AND schuze NOT IN (SELECT schuze FROM steno WHERE id_org="+strconv.Itoa(p.ID)+" GROUP BY schuze ORDER BY count(*) DESC LIMIT 1)"); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func stenoSample() error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ms, err := pickSample(db)
	if err != nil {
		return err
	}
	for i := range ms {
		m := &ms[i]
		u := fmt.Sprintf("https://www.psp.cz/eknih/%s/stenprot/zip/%03dschuz.zip", m.Period, m.Schuze)
		dst := P("raw", "steno_sample", m.Period, fmt.Sprintf("%03dschuz.zip", m.Schuze))
		h, err := client.Head(u)
		if err != nil {
			return err
		}
		if h.Size > 200<<20 {
			fmt.Println("skip (too large)", u, h.Size)
			continue
		}
		r, err := client.Get(u, dst, "steno", h.Size)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s %d B (HTTP %d)\n", m.Kind, u, r.Size, r.Status)
		if r.Status != 200 && !r.NotModified {
			m.Kind += fmt.Sprintf(" (ZIP HTTP %d, not available)", r.Status)
			continue
		}
		if err := unzipTo(dst, strings.TrimSuffix(dst, ".zip")); err != nil {
			return err
		}
	}
	return writeJSON(P("recon", "steno_sample.json"), ms)
}

func unzipTo(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	os.MkdirAll(dir, 0o755)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || strings.Contains(f.Name, "..") {
			continue
		}
		target := filepath.Join(dir, filepath.Base(f.Name))
		if err := extract(f, target); err != nil {
			return err
		}
	}
	return nil
}

var rePartFile = regexp.MustCompile(`^s(\d{3})(\d{3})\.htm$`)

type partStat struct {
	Period    string `json:"period"`
	Schuze    int    `json:"schuze"`
	Cast      int    `json:"cast"`
	Chars     int    `json:"chars"`
	Speeches  int    `json:"speeches"`
	NoID      int    `json:"speeches_without_id"`
	Start     string `json:"sttm"`
	DBOdT     int    `json:"db_od_t"`
	Notes     int    `json:"notes"`
	WJ        int    `json:"word_joiners"`
	Unlinked  int    `json:"unlinked_headers"`
	Continued bool   `json:"continued"`
	Intro     int    `json:"intro_chunks"`
}

func hm(min sql.NullInt64) string {
	if !min.Valid || min.Int64 < 0 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", min.Int64/60, min.Int64%60)
}

// stenoParse parses every part file under raw/steno_sample/*/*/ into JSONL and collects stats.
func stenoParse() error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	names := map[int][2]string{}
	rows, err := db.Query(`SELECT id_osoba, coalesce(jmeno,''), coalesce(prijmeni,'') FROM osoby`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int
		var j, p string
		rows.Scan(&id, &j, &p)
		names[id] = [2]string{j, p}
	}
	rows.Close()
	perOrg := map[string]int{}
	for _, p := range periods {
		perOrg[p.Label] = p.ID
	}
	dirs, _ := filepath.Glob(P("raw", "steno_sample", "*", "*schuz"))
	sort.Strings(dirs)
	var stats []partStat
	noteHist := map[string]int{}
	var parseErrs []string
	totalSpeeches, noID, cont := 0, 0, 0
	parseErrs = []string{}
	for _, d := range dirs {
		period := filepath.Base(filepath.Dir(d))
		files, _ := filepath.Glob(filepath.Join(d, "s*.htm"))
		sort.Strings(files)
		out, err := os.Create(d + ".jsonl")
		if err != nil {
			return err
		}
		w := bufio.NewWriter(out)
		lastSpeaker := Speaker{}
		for _, f := range files {
			m := rePartFile.FindStringSubmatch(filepath.Base(f))
			if m == nil {
				continue
			}
			schuze, _ := strconv.Atoi(m[1])
			cast, _ := strconv.Atoi(m[2])
			raw, err := os.ReadFile(f)
			if err != nil {
				parseErrs = append(parseErrs, f+": "+err.Error())
				continue
			}
			part := steno.ParsePart(raw)
			var odT, doT sql.NullInt64
			var day sql.NullString
			db.QueryRow(`SELECT od_t, do_t, od_steno FROM steno WHERE id_org=? AND schuze=? AND turn=?`, perOrg[period], schuze, cast).Scan(&odT, &doT, &day)
			ps := partStat{Period: period, Schuze: schuze, Cast: cast, Chars: part.Chars, Start: part.Start, DBOdT: int(odT.Int64),
				Notes: len(part.Notes), WJ: part.WordJoiner, Unlinked: part.Unlinked, Continued: part.Continued != ""}
			if !odT.Valid {
				ps.DBOdT = -1
			}
			url := fmt.Sprintf("https://www.psp.cz/eknih/%s/stenprot/%03dschuz/s%03d%03d.htm", period, schuze, schuze, cast)
			for i, s := range part.Speeches {
				s.Obdobi, s.Schuze, s.Cast, s.Poradi, s.URL = period, schuze, cast, i+1, url
				s.CasOd, s.CasDo = hm(odT), hm(doT)
				if s.IDOsoba != 0 {
					s.IDSource = "html_link"
				} else if s.Aname < 0 {
					var id sql.NullInt64
					db.QueryRow(`SELECT r.id_osoba FROM rec r JOIN steno st USING(id_steno) WHERE st.id_org=? AND st.schuze=? AND st.turn=? ORDER BY r.aname LIMIT 1 OFFSET ?`, perOrg[period], schuze, cast, -s.Aname-1).Scan(&id)
					if id.Valid && id.Int64 > 0 {
						s.IDOsoba, s.IDSource = int(id.Int64), "rec.order (anonymous anchor)"
					}
				} else if s.Aname > 0 {
					var id sql.NullInt64
					db.QueryRow(`SELECT r.id_osoba FROM rec r JOIN steno st USING(id_steno) WHERE st.id_org=? AND st.schuze=? AND st.turn=? AND r.aname=?`, perOrg[period], schuze, cast, s.Aname).Scan(&id)
					if id.Valid && id.Int64 > 0 {
						s.IDOsoba, s.IDSource = int(id.Int64), "rec.aname"
					}
				}
				if s.Pokracuje && s.IDOsoba == 0 && lastSpeaker.ID != 0 {
					s.IDSource = "previous_part"
					s.IDOsoba = lastSpeaker.ID // resolved from the previous part
				}
				if n, ok := names[s.IDOsoba]; ok {
					s.Jmeno = n[0] + " " + n[1]
					if !s.Pokracuje {
						s.Funkce = strings.TrimSpace(strings.Replace(s.Label, s.Jmeno, "", 1))
					}
				}
				if s.Label == "" && s.IDOsoba == 0 && i == 0 {
					s.Label = "(úvodní text části)"
				}
				if s.Label == "(úvodní text části)" {
					ps.Intro++
				} else {
					ps.Speeches++
					if s.IDOsoba == 0 {
						ps.NoID++
					}
				}
				if s.Pokracuje {
					cont++
				}
				b, _ := json.Marshal(s)
				w.Write(b)
				w.WriteString("\n")
			}
			if n := len(part.Speeches); n > 0 && part.Speeches[n-1].IDOsoba != 0 {
				lastSpeaker = Speaker{ID: part.Speeches[n-1].IDOsoba}
			}
			if len(part.Speeches) == 0 {
				parseErrs = append(parseErrs, url+": no text found")
			}
			for _, n := range part.Notes {
				noteHist[noteClass(n)]++
			}
			totalSpeeches += ps.Speeches
			noID += ps.NoID
			stats = append(stats, ps)
		}
		w.Flush()
		out.Close()
	}
	// aggregates
	agg := map[string]map[string]float64{}
	for _, s := range stats {
		a := agg[s.Period]
		if a == nil {
			a = map[string]float64{}
			agg[s.Period] = a
		}
		a["parts"]++
		a["chars"] += float64(s.Chars)
		a["speeches"] += float64(s.Speeches)
		a["speeches_without_id"] += float64(s.NoID)
		if s.Start == "" {
			a["parts_without_sttm"]++
		}
		if s.DBOdT < 0 {
			a["parts_without_db_time"]++
		}
		a["word_joiners"] += float64(s.WJ)
		a["unlinked_headers"] += float64(s.Unlinked)
	}
	for _, a := range agg {
		a["chars_per_part"] = round2(a["chars"] / a["parts"])
		a["chars_per_speech"] = round2(a["chars"] / a["speeches"])
		a["pct_speeches_without_id"] = pct(a["speeches_without_id"], a["speeches"])
		a["pct_parts_without_sttm"] = pct(a["parts_without_sttm"], a["parts"])
		a["pct_parts_without_db_time"] = pct(a["parts_without_db_time"], a["parts"])
	}
	type kv struct {
		K string
		V int
	}
	var notes []kv
	for k, v := range noteHist {
		notes = append(notes, kv{k, v})
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].V > notes[j].V })
	if len(notes) > 40 {
		notes = notes[:40]
	}
	return writeJSON(P("recon", "steno_parse.json"), map[string]any{
		"per_period_sample": agg, "parts": len(stats), "speeches": totalSpeeches, "speeches_without_id": noID,
		"continued_speeches": cont, "parse_errors": parseErrs, "top_note_classes": notes,
	})
}

type Speaker struct{ ID int }

var reTimeNote = regexp.MustCompile(`\d{1,2}[.:]\d{2}\s*hodin`)

// noteClass normalises a parenthesised stenographer note for a histogram.
func noteClass(n string) string {
	n = strings.TrimSpace(n)
	if reTimeNote.MatchString(n) {
		return reTimeNote.ReplaceAllString(n, "H.MM hodin")
	}
	if len([]rune(n)) > 40 {
		return "(long note > 40 chars)"
	}
	return n
}

var _ = io.EOF
