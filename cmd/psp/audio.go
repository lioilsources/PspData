package main

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"pspdata/internal/htmlx"
)

func init() {
	register("audio", "audio [calendars|days|lindat|sample|probe|plan|tar NAME]: audio index, LINDAT metadata, sample via AudioPSP (psp.cz MP3 is disallowed by robots.txt) → recon/audio*.json", runAudio)
}

type audioDay struct {
	Period string `json:"period"`
	Date   string `json:"date"` // YYYY-MM-DD
	URL    string `json:"url"`
}

type audioWindow struct {
	File     string   `json:"file"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	StenoURL []string `json:"steno_urls"`
}

type dayIndex struct {
	audioDay
	Status  int           `json:"status"`
	Note    string        `json:"note_verbatim"`
	Windows []audioWindow `json:"windows"`
}

var reYearLink = regexp.MustCompile(`^(\d{4})/index\.htm$`)
var reDayLink = regexp.MustCompile(`(\d{4})/(\d{2})/(\d{2})/index\.htm$`)

func runAudio(args []string) error {
	mode := "all"
	if len(args) > 0 {
		mode = args[0]
	}
	steps := map[string]func() error{"calendars": audioCalendars, "days": audioDays, "lindat": audioLindat, "sample": audioSample, "probe": audioProbe}
	if mode == "all" {
		for _, k := range []string{"calendars", "days", "lindat", "sample", "probe"} {
			if err := steps[k](); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
		return nil
	}
	if f, ok := steps[mode]; ok {
		return f()
	}
	if mode == "plan" || mode == "tar" {
		return audioPassCmd(args)
	}
	return fmt.Errorf("unknown mode %s", mode)
}

// audioCalendars walks /eknih/<period>/audio/index.htm and its year pages and lists all days with audio.
func audioCalendars() error {
	var days []audioDay
	var notes []string
	for _, p := range periods {
		base := "https://www.psp.cz/eknih/" + p.Label + "/audio/"
		sp, b, err := savePage(base+"index.htm", P("raw", "pages"))
		if err != nil {
			return err
		}
		if b == nil {
			notes = append(notes, fmt.Sprintf("%s: audio index HTTP %d", p.Label, sp.Status))
			continue
		}
		type pg struct {
			url string
			b   []byte
		}
		pages := []pg{{base + "index.htm", b}}
		doc, _ := htmlx.Parse(b)
		for _, l := range htmlx.Links(doc, base+"index.htm") {
			if reYearLink.MatchString(l.Href) {
				_, yb, err := savePage(l.Abs, P("raw", "pages"))
				if err == nil && yb != nil {
					pages = append(pages, pg{l.Abs, yb})
				}
			}
		}
		seen := map[string]bool{}
		for _, pb := range pages {
			d, _ := htmlx.Parse(pb.b)
			for _, l := range htmlx.Links(d, pb.url) {
				if m := reDayLink.FindStringSubmatch(l.Abs); m != nil && strings.Contains(l.Abs, "/"+p.Label+"/audio/") {
					date := m[1] + "-" + m[2] + "-" + m[3]
					if !seen[date] {
						seen[date] = true
						days = append(days, audioDay{p.Label, date, base + m[1] + "/" + m[2] + "/" + m[3] + "/index.htm"})
					}
				}
			}
		}
		fmt.Printf("%s: %d days\n", p.Label, len(seen))
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	return writeJSON(P("recon", "audio_days.json"), map[string]any{"days": days, "notes": notes})
}

// microtest days: one 2021ps day in AudioPSP range (2023-Q2) and one 2018 day are added by audioSample.
var extraDays = []string{"2023-04-05", "2018-01-10"}

func parseDay(b []byte, d audioDay) dayIndex {
	di := dayIndex{audioDay: d, Status: 200}
	doc, _ := htmlx.Parse(b)
	txt := htmlx.Text(doc)
	if i := strings.Index(txt, "Zvukové záznamy jsou"); i >= 0 {
		end := strings.Index(txt[i:], ".")
		if j := strings.Index(txt[i:], "MB."); j > 0 {
			end = j + 3
		}
		di.Note = txt[i : i+end]
	}
	for _, t := range htmlx.Tables(doc, d.URL) {
		for _, row := range t {
			for ci, c := range row {
				for _, l := range c.Links {
					if strings.HasSuffix(strings.ToLower(l.Href), ".mp3") {
						w := audioWindow{File: filepath.Base(l.Href)}
						if a, b, ok := strings.Cut(c.Text, "-"); ok {
							w.From, w.To = strings.TrimSpace(a), strings.TrimSpace(b)
						}
						for _, c2 := range row[ci+1:] {
							for _, l2 := range c2.Links {
								w.StenoURL = append(w.StenoURL, l2.Abs)
							}
						}
						di.Windows = append(di.Windows, w)
					}
				}
			}
		}
	}
	return di
}

// audioDays fetches a seeded sample of day pages per period (+ microtest days).
func audioDays() error {
	var cal struct {
		Days []audioDay `json:"days"`
	}
	if err := readJSON(P("recon", "audio_days.json"), &cal); err != nil {
		return err
	}
	byPeriod := map[string][]audioDay{}
	for _, d := range cal.Days {
		byPeriod[d.Period] = append(byPeriod[d.Period], d)
	}
	rng := rand.New(rand.NewSource(26))
	var pick []audioDay
	for _, p := range periods {
		ds := byPeriod[p.Label]
		idx := rng.Perm(len(ds))
		for i := 0; i < len(idx) && i < 12; i++ {
			pick = append(pick, ds[idx[i]])
		}
	}
	for _, want := range extraDays {
		for _, d := range cal.Days {
			if d.Date == want {
				pick = append(pick, d)
			}
		}
	}
	var out []dayIndex
	for _, d := range pick {
		sp, b, err := savePage(d.URL, P("raw", "pages"))
		if err != nil {
			return err
		}
		if b == nil {
			out = append(out, dayIndex{audioDay: d, Status: sp.Status})
			continue
		}
		out = append(out, parseDay(b, d))
	}
	return writeJSON(P("recon", "audio_dayindex.json"), out)
}

// --- LINDAT metadata (no data download) ---

type lindatItem struct {
	Name   string
	Handle string
	UUID   string
}

var lindatItems = []lindatItem{
	{"AudioPSP 24.01", "11234/1-5404", "b8cffcd1-6b03-458b-a9e8-8474fe7cec5a"},
	{"ParCzech4Speech 1.0", "11234/1-5946", "8cc95ecb-680f-4454-b041-58a787a5ca5f"},
	{"ParCzech 4.0", "11234/1-5360", "d49b1623-8f0d-4a6d-99f6-03cfd990bec7"},
}

func audioLindat() error {
	api := "https://lindat.mff.cuni.cz/repository/server/api/core/"
	var out []map[string]any
	for _, it := range lindatItems {
		stem := strings.ReplaceAll(strings.ToLower(strings.Fields(it.Name)[0]), " ", "")
		itemPath := P("raw", "lindat_meta", stem+".item.json")
		if _, err := client.Get(api+"items/"+it.UUID, itemPath, "lindat", 0); err != nil {
			return err
		}
		bPath := P("raw", "lindat_meta", stem+".bundles.json")
		if _, err := client.Get(api+"items/"+it.UUID+"/bundles?size=20", bPath, "lindat", 0); err != nil {
			return err
		}
		var item struct {
			Metadata map[string][]struct {
				Value string `json:"value"`
			} `json:"metadata"`
		}
		readJSON(itemPath, &item)
		md := map[string][]string{}
		for k, vs := range item.Metadata {
			for _, v := range vs {
				md[k] = append(md[k], v.Value)
			}
		}
		var bundles struct {
			Embedded struct {
				Bundles []struct {
					UUID string `json:"uuid"`
					Name string `json:"name"`
				} `json:"bundles"`
			} `json:"_embedded"`
		}
		readJSON(bPath, &bundles)
		var files []map[string]any
		var licenseText string
		for _, b := range bundles.Embedded.Bundles {
			fp := P("raw", "lindat_meta", stem+"."+b.Name+".bitstreams.json")
			if _, err := client.Get(api+"bundles/"+b.UUID+"/bitstreams?size=100", fp, "lindat", 0); err != nil {
				return err
			}
			var bs struct {
				Embedded struct {
					Bitstreams []struct {
						Name      string `json:"name"`
						SizeBytes int64  `json:"sizeBytes"`
						Links     struct {
							Content struct {
								Href string `json:"href"`
							} `json:"content"`
						} `json:"_links"`
					} `json:"bitstreams"`
				} `json:"_embedded"`
			}
			readJSON(fp, &bs)
			for _, x := range bs.Embedded.Bitstreams {
				files = append(files, map[string]any{"bundle": b.Name, "name": x.Name, "size": x.SizeBytes, "url": x.Links.Content.Href})
				if b.Name == "LICENSE" {
					lp := P("raw", "lindat_meta", stem+".license.txt")
					if _, err := client.Get(x.Links.Content.Href, lp, "lindat", 0); err == nil {
						lb, _ := os.ReadFile(lp)
						licenseText = string(lb)
					}
				}
			}
		}
		out = append(out, map[string]any{"name": it.Name, "handle": "http://hdl.handle.net/" + it.Handle, "metadata": pickMD(md),
			"license_txt_verbatim": licenseText, "files": files})
	}
	return writeJSON(P("recon", "lindat.json"), out)
}

func pickMD(md map[string][]string) map[string][]string {
	out := map[string][]string{}
	for k, v := range md {
		if strings.HasPrefix(k, "dc.rights") || strings.HasPrefix(k, "dc.description") || strings.HasPrefix(k, "local.size") ||
			strings.HasPrefix(k, "dc.date.issued") || strings.HasPrefix(k, "local.files") || strings.HasPrefix(k, "dc.title") ||
			strings.HasPrefix(k, "dc.relation") || strings.HasPrefix(k, "dc.identifier") || strings.HasPrefix(k, "dc.language") ||
			strings.HasPrefix(k, "dc.type") || strings.HasPrefix(k, "dc.source") || strings.HasPrefix(k, "dc.coverage") {
			out[k] = v
		}
	}
	return out
}

// --- audio sample: prefix of an AudioPSP quarter tar via HTTP Range (CC0), never psp.cz MP3 ---

type tarSample struct {
	Tar    string `json:"tar"`
	URL    string `json:"url"`
	Bytes  int64  `json:"range_bytes"`
	Reason string `json:"reason"`
}

var tarSamples = []tarSample{
	{"audioPSP-2023-Q2.tar", "https://lindat.mff.cuni.cz/repository/server/api/core/bitstreams/90d4a740-06ce-4378-a73b-b34de7d1f195/content", 520 << 20,
		"latest period available in AudioPSP (9th period, 2021ps); psp.cz MP3 of the current period is disallowed by robots.txt"},
	{"audioPSP-2018-Q1.tar", "https://lindat.mff.cuni.cz/repository/server/api/core/bitstreams/a705b7e5-ab68-423a-aabe-64a8fa115681/content", 120 << 20,
		"one day from 2018 (old audio quality, R7a repeat)"},
}

func audioSample() error {
	var got []map[string]any
	for _, ts := range tarSamples {
		dir := P("raw", "audio_sample", strings.TrimSuffix(ts.Tar, ".tar"))
		os.MkdirAll(dir, 0o755)
		hdr := http.Header{}
		hdr.Set("Range", fmt.Sprintf("bytes=0-%d", ts.Bytes-1))
		resp, err := client.Open(ts.URL, hdr, "audio")
		if err != nil {
			return err
		}
		cr := &countReader{r: io.LimitReader(resp.Body, ts.Bytes)}
		tr := tar.NewReader(cr)
		n := 0
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, ".mp3") || strings.Contains(h.Name, "..") {
				continue
			}
			target := filepath.Join(dir, filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(h.Name))))+"-"+filepath.Base(filepath.Dir(filepath.Dir(h.Name)))+"-"+filepath.Base(filepath.Dir(h.Name)), filepath.Base(h.Name))
			os.MkdirAll(filepath.Dir(target), 0o755)
			f, err := os.Create(target + ".part")
			if err != nil {
				return err
			}
			w, err := io.Copy(f, tr)
			f.Close()
			if err != nil || w != h.Size {
				os.Remove(target + ".part")
				break // truncated last member
			}
			os.Rename(target+".part", target)
			got = append(got, map[string]any{"tar": ts.Tar, "member": h.Name, "size": h.Size, "path": target})
			n++
		}
		resp.Body.Close()
		client.Account("audio", cr.n)
		fmt.Printf("%s: %d files, %.1f MB read (HTTP %d, %s)\n", ts.Tar, n, float64(cr.n)/1e6, resp.StatusCode, resp.Header.Get("Content-Range"))
	}
	return writeJSON(P("recon", "audio_sample.json"), map[string]any{"source": tarSamples, "files": got,
		"note": "psp.cz robots.txt has 'Disallow: /*.mp3$' → no MP3 was requested from psp.cz (A3). Sample = byte-range prefix of AudioPSP 24.01 quarter tars (CC0, LINDAT)."})
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// audioProbe runs ffprobe on every sampled MP3.
func audioProbe() error {
	files, _ := filepath.Glob(P("raw", "audio_sample", "*", "*", "*.mp3"))
	sort.Strings(files)
	var out []map[string]any
	for _, f := range files {
		cmd := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration,bit_rate,size:stream=codec_name,sample_rate,channels,bit_rate", "-of", "json", f)
		b, err := cmd.Output()
		if err != nil {
			out = append(out, map[string]any{"file": f, "error": err.Error()})
			continue
		}
		var j any
		json.Unmarshal(b, &j)
		rel, _ := filepath.Rel(P(), f)
		out = append(out, map[string]any{"file": rel, "ffprobe": j})
	}
	return writeJSON(P("recon", "audio_probe.json"), out)
}
