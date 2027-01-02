package main

import (
	"archive/tar"
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A0 of plan 2 (§5.2): one pass over AudioPSP 24.01 (CC0, LINDAT). The plan (which file
// gives what) is fixed up front with seeds; the pass itself is ml/audio_pass/run.py.

type audioFile struct {
	Path    string `json:"path"`    // audio/psp/2013/11/25/2013112513581412.mp3
	Name    string `json:"name"`    // 2013112513581412
	Archive string `json:"archive"` // audioPSP-2013-Q4.tar
	Date    string `json:"date"`
	From    string `json:"from"` // hh:mm
	To      string `json:"to"`
	IDSteno int64  `json:"id_steno,omitempty"` // part starting 2 min into the window
	Obdobi  string `json:"obdobi,omitempty"`
}

type bonaPick struct {
	ID      string  `json:"id"`
	File    string  `json:"name"`
	OffsetS float64 `json:"offset_s"`
	Date    string  `json:"date"`
	IDSteno int64   `json:"id_steno"`
}

type audioPlan struct {
	Seeds    map[string]int64 `json:"seeds"`
	Files    []audioFile      `json:"files"`
	Bona     []bonaPick       `json:"bona"`
	Longform []string         `json:"longform"`
	Clipsrc  []string         `json:"clipsrc"`
	Probe    []string         `json:"probe"` // ffprobe on 1 %
	Tars     []lindatFile     `json:"tars"`
}

type lindatFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

func audioPassCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp audio plan | tar NAME --dir D")
	}
	switch args[0] {
	case "plan":
		return audioPlanCmd(args[1:])
	case "tar":
		return audioTarCmd(args[1:])
	}
	return fmt.Errorf("unknown audio subcommand %q", args[0])
}

func audioPlanCmd(args []string) error {
	fs := flag.NewFlagSet("audio plan", flag.ContinueOnError)
	out := fs.String("out", P("audio", "plan.json"), "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// file list from LINDAT metadata
	f, err := os.Open(P("raw", "lindat", "audioPSP-meta.audioFile.tsv"))
	if err != nil {
		return fmt.Errorf("download audioPSP-meta.audioFile.tsv first: %w", err)
	}
	defer f.Close()
	var files []audioFile
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		c := strings.Split(sc.Text(), "\t")
		if len(c) < 3 || c[0] == "filePath" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(c[0]), ".mp3")
		if len(name) != 16 {
			continue
		}
		files = append(files, audioFile{Path: c[0], Name: name, Archive: c[2],
			Date: name[0:4] + "-" + name[4:6] + "-" + name[6:8], From: name[8:10] + ":" + name[10:12], To: name[12:14] + ":" + name[14:16]})
	}
	if err := sc.Err(); err != nil {
		return err
	}
	// window ↔ part: the part starts 2 minutes into the window (H§7)
	db, err := openPSP(P("psp.sqlite"))
	if err != nil {
		return err
	}
	defer db.Close()
	type key struct {
		date string
		min  int
	}
	parts := map[key]struct {
		id  int64
		org int
	}{}
	rows, err := db.Query(`SELECT id_steno, id_org, od_steno, od_t FROM steno WHERE od_t IS NOT NULL AND id_org BETWEEN 170 AND 174`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var org, odt int
		var d string
		rows.Scan(&id, &org, &d, &odt)
		parts[key{d[:10], odt}] = struct {
			id  int64
			org int
		}{id, org}
	}
	rows.Close()
	withSteno := 0
	for i := range files {
		var h, m int
		fmt.Sscanf(files[i].From, "%d:%d", &h, &m)
		if p, ok := parts[key{files[i].Date, h*60 + m + 2}]; ok {
			files[i].IDSteno, files[i].Obdobi = p.id, periodByOrgInt(p.org)
			withSteno++
		}
	}
	plan := audioPlan{Seeds: map[string]int64{"bona": 39, "longform": 33, "clipsrc": 35, "probe": 1}, Files: files}
	// bona fide sample for detectors: 10 800 × 10 s, the same count per year 2013–2023
	byYear := map[string][]audioFile{}
	for _, f := range files {
		if f.IDSteno != 0 {
			byYear[f.Date[:4]] = append(byYear[f.Date[:4]], f)
		}
	}
	var years []string
	for y := range byYear {
		years = append(years, y)
	}
	sort.Strings(years)
	rng := rand.New(rand.NewSource(39))
	per := 10800 / len(years)
	for _, y := range years {
		fl := byYear[y]
		for i := 0; i < per; i++ {
			f := fl[rng.Intn(len(fl))]
			off := float64(rng.Intn(8200)) / 10 // 0–820 s, the window is ~838 s
			plan.Bona = append(plan.Bona, bonaPick{ID: fmt.Sprintf("b%s%04d", y, i), File: f.Name, OffsetS: off, Date: f.Date, IDSteno: f.IDSteno})
		}
	}
	// long-form ASR: 12 sitting days of 2021ps up to 26 Jul 2023, 10 consecutive windows with a part each
	days := map[string][]audioFile{}
	for _, f := range files {
		if f.Obdobi == "2021ps" && f.IDSteno != 0 {
			days[f.Date] = append(days[f.Date], f)
		}
	}
	var dayList []string
	for d, fl := range days {
		if len(fl) >= 10 {
			dayList = append(dayList, d)
		}
	}
	sort.Strings(dayList)
	rng = rand.New(rand.NewSource(33))
	rng.Shuffle(len(dayList), func(i, j int) { dayList[i], dayList[j] = dayList[j], dayList[i] })
	for _, d := range dayList[:min(12, len(dayList))] {
		fl := days[d]
		sort.Slice(fl, func(i, j int) bool { return fl[i].Name < fl[j].Name })
		start := rng.Intn(len(fl) - 9)
		for _, f := range fl[start : start+10] {
			plan.Longform = append(plan.Longform, f.Name)
		}
	}
	// clip material: 220 windows, 20 per year
	rng = rand.New(rand.NewSource(35))
	for _, y := range years {
		fl := byYear[y]
		for _, i := range rng.Perm(len(fl))[:min(20, len(fl))] {
			plan.Clipsrc = append(plan.Clipsrc, fl[i].Name)
		}
	}
	rng = rand.New(rand.NewSource(1))
	for _, i := range rng.Perm(len(files))[:len(files)/100] {
		plan.Probe = append(plan.Probe, files[i].Name)
	}
	// tar list with URLs from the LINDAT metadata collected in recon
	var items []struct {
		Files []lindatFile `json:"files"`
	}
	if err := readJSON(P("recon", "lindat.json"), &items); err != nil {
		return err
	}
	for _, it := range items {
		for _, lf := range it.Files {
			if strings.HasPrefix(lf.Name, "audioPSP-") && strings.HasSuffix(lf.Name, ".tar") {
				plan.Tars = append(plan.Tars, lf)
			}
		}
	}
	sort.Slice(plan.Tars, func(i, j int) bool { return plan.Tars[i].Name < plan.Tars[j].Name })
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := writeJSON(*out, plan); err != nil {
		return err
	}
	fmt.Printf("files %d (with a part %d), bona %d, longform %d, clipsrc %d, probe %d, tars %d → %s\n",
		len(files), withSteno, len(plan.Bona), len(plan.Longform), len(plan.Clipsrc), len(plan.Probe), len(plan.Tars), *out)
	return nil
}

func periodByOrgInt(org int) string {
	return map[int]string{170: "2010ps", 171: "2013ps", 172: "2017ps", 173: "2021ps", 174: "2025ps"}[org]
}

// audioTarCmd downloads one quarter tar from LINDAT over a single connection with Range
// resume, unpacks the MP3s into DIR/<quarter>/ and deletes the tar.
func audioTarCmd(args []string) error {
	name, rest := firstPositional(args)
	fs := flag.NewFlagSet("audio tar", flag.ContinueOnError)
	dir := fs.String("dir", P("audio", "work"), "work directory")
	planPath := fs.String("plan", P("audio", "plan.json"), "plan with tar URLs")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	var plan audioPlan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	var lf *lindatFile
	for i := range plan.Tars {
		if plan.Tars[i].Name == name {
			lf = &plan.Tars[i]
		}
	}
	if lf == nil {
		return fmt.Errorf("tar %q not in plan", name)
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	tarPath := filepath.Join(*dir, name)
	part := tarPath + ".part"
	t0 := time.Now()
	for attempt := 0; ; attempt++ {
		err := rangeDownload(lf.URL, part, lf.Size)
		if err == nil {
			break
		}
		if attempt >= 20 {
			return err
		}
		slog.Warn("tar download interrupted, resuming", "tar", name, "err", err)
		time.Sleep(time.Duration(10*(attempt+1)) * time.Second)
	}
	secs := time.Since(t0).Seconds()
	if err := os.Rename(part, tarPath); err != nil {
		return err
	}
	slog.Info("tar downloaded", "tar", name, "MB", lf.Size>>20, "MB_per_s", float64(lf.Size)/1e6/max(secs, 1))
	outDir := filepath.Join(*dir, strings.TrimSuffix(name, ".tar"))
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	tf, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	tr := tar.NewReader(bufio.NewReaderSize(tf, 1<<20))
	n := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			tf.Close()
			return fmt.Errorf("tar %s: %w", name, err)
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, ".mp3") || strings.Contains(h.Name, "..") {
			continue
		}
		dst := filepath.Join(outDir, filepath.Base(h.Name))
		w, err := os.Create(dst)
		if err != nil {
			tf.Close()
			return err
		}
		if _, err := io.Copy(w, tr); err != nil {
			w.Close()
			tf.Close()
			return err
		}
		w.Close()
		n++
	}
	tf.Close()
	if err := os.Remove(tarPath); err != nil {
		return err
	}
	return writeJSON(filepath.Join(outDir, "_tar.json"), map[string]any{"tar": name, "bytes": lf.Size, "mp3": n,
		"download_s": int(secs), "MB_per_s": float64(lf.Size) / 1e6 / max(secs, 1)})
}

func rangeDownload(url, path string, size int64) error {
	have := int64(0)
	if st, err := os.Stat(path); err == nil {
		have = st.Size()
	}
	if have == size {
		return nil
	}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "PspData/1.0 (+https://olin.now)")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case have > 0 && resp.StatusCode == http.StatusPartialContent:
	case resp.StatusCode == http.StatusOK:
		have = 0 // server ignored the range: start over
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	flags := os.O_CREATE | os.O_WRONLY
	if have == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	f.Close()
	if err != nil {
		return err
	}
	if have+n != size {
		return fmt.Errorf("short download: %d of %d", have+n, size)
	}
	return nil
}
