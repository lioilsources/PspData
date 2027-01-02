package main

import (
	"database/sql"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pspdata/internal/fetch"
	"pspdata/internal/pspurl"
)

// stenoDir is where the parts of one meeting live: raw/steno/<obd>/<NNN>schuz/.
func stenoDir(obdobi string, schuze int) string {
	return P("raw", "steno", obdobi, fmt.Sprintf("%03dschuz", schuze))
}

func audioIndexPath(obdobi, date string) string {
	return P("raw", "audio_index", obdobi, date+".htm")
}

type stenoChange struct {
	Obdobi string `json:"obdobi"`
	File   string `json:"file"`
	Old    string `json:"old_sha256"`
	New    string `json:"new_sha256"`
	At     string `json:"at"`
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func runStenoFetch(args []string) error {
	fs := flag.NewFlagSet("steno fetch", flag.ContinueOnError)
	obd := fs.String("obdobi", "2021ps,2025ps", "periods")
	recheck := fs.Int("recheck-days", 14, "conditional GET of parts from the last N days")
	noAudio := fs.Bool("no-audio-index", false, "skip audio day index pages")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	cutoff := time.Now().AddDate(0, 0, -*recheck).Format("2006-01-02")
	stats := map[string]int{}
	var changes []stenoChange
	_ = readJSON(P("recon", "steno_changes.json"), &changes)
	for _, o := range splitList(*obd) {
		org, ok := pspurl.OrgByPeriod[o]
		if !ok {
			return fmt.Errorf("unknown period %q", o)
		}
		zips, err := stenoZipIndex(o)
		if err != nil {
			slog.Warn("zip index unavailable", "obdobi", o, "err", err)
		}
		hasZip := map[int]string{}
		for _, z := range zips {
			hasZip[z.Schuze] = z.URL
		}
		type turn struct {
			schuze, turn int
			date         string
		}
		rows, err := db.Query(`SELECT schuze, turn, coalesce(od_steno,'') FROM steno WHERE id_org = ? ORDER BY schuze, turn`, org)
		if err != nil {
			return err
		}
		bySchuze := map[int][]turn{}
		var order []int
		for rows.Next() {
			var t turn
			if err := rows.Scan(&t.schuze, &t.turn, &t.date); err != nil {
				rows.Close()
				return err
			}
			if _, ok := bySchuze[t.schuze]; !ok {
				order = append(order, t.schuze)
			}
			bySchuze[t.schuze] = append(bySchuze[t.schuze], t)
		}
		rows.Close()
		for _, s := range order {
			dir := stenoDir(o, s)
			if u, ok := hasZip[s]; ok {
				dst := dir + ".zip"
				m, err := client.Get(u, dst, "steno", 0)
				if err != nil {
					return fmt.Errorf("%s: %w", u, err)
				}
				if m.Status == 200 || m.NotModified {
					if _, err := os.Stat(dir); !m.NotModified || err != nil {
						if err := unzipTo(dst, dir); err != nil {
							return fmt.Errorf("unzip %s: %w", dst, err)
						}
						stats["zip_unpacked"]++
					} else {
						stats["zip_not_modified"]++
					}
				} else {
					slog.Warn("meeting zip failed", "url", u, "status", m.Status)
					stats["zip_failed"]++
				}
			}
			for _, t := range bySchuze[s] {
				name, ok := pspurl.PartFile(t.schuze, t.turn)
				if !ok {
					stats["part_name_unknown"]++
					continue
				}
				dst := filepath.Join(dir, name)
				_, statErr := os.Stat(dst)
				recent := t.date >= cutoff
				if statErr == nil && !recent {
					continue
				}
				old, _ := fetch.ReadMeta(dst + ".headers.json")
				m, err := client.Get(pspurl.Part(o, t.schuze, name, 0), dst, "steno", 0)
				if err != nil {
					if err == fetch.ErrBackoff {
						return err
					}
					slog.Warn("part fetch failed", "file", dst, "err", err)
					stats["part_failed"]++
					continue
				}
				switch {
				case m.Status != 200 && !m.NotModified:
					stats["part_http_error"]++
				case m.NotModified:
					stats["part_not_modified"]++
				default:
					stats["part_fetched"]++
					if old != nil && old.SHA256 != "" && old.SHA256 != m.SHA256 {
						changes = append(changes, stenoChange{o, name, old.SHA256, m.SHA256, m.FetchedAt.Format(time.RFC3339)})
					}
				}
			}
		}
		if !*noAudio {
			if err := fetchAudioIndexes(db, o, org, stats); err != nil {
				return err
			}
		}
		slog.Info("steno fetch", "obdobi", o, "stats", stats)
	}
	if len(changes) > 0 {
		if err := writeJSON(P("recon", "steno_changes.json"), changes); err != nil {
			return err
		}
	}
	fmt.Println(stats)
	return nil
}

// fetchAudioIndexes downloads the audio index page of every steno day not fetched yet.
// The pages are allowed by robots.txt; the MP3 files are not and are never fetched.
func fetchAudioIndexes(db *sql.DB, obdobi string, org int, stats map[string]int) error {
	rows, err := db.Query(`SELECT DISTINCT od_steno FROM steno WHERE id_org = ? AND od_steno IS NOT NULL ORDER BY 1`, org)
	if err != nil {
		return err
	}
	var days []string
	for rows.Next() {
		var d string
		rows.Scan(&d)
		days = append(days, d)
	}
	rows.Close()
	for _, d := range days {
		dst := audioIndexPath(obdobi, d)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if _, err := os.Stat(dst + ".http404"); err == nil {
			continue
		}
		m, err := client.Get(pspurl.AudioDay(obdobi, d), dst, "pages", 0)
		if err != nil {
			if err == fetch.ErrBackoff {
				return err
			}
			stats["audio_index_failed"]++
			continue
		}
		stats[fmt.Sprintf("audio_index_http%d", m.Status)]++
	}
	return nil
}
