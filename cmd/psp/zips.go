package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"pspdata/internal/schema"
	"pspdata/internal/unl"
)

func init() {
	register("zips", "download every ZIP from recon/datasets.json, unpack, inventory → recon/inventory.json", runZips)
	register("heads", "HEAD every ZIP again → recon/heads_<ts>.json (daily update time, Q27.4)", runHeads)
}

type dsFile struct {
	Datasets []schema.Dataset `json:"datasets"`
}

type schemaFile struct {
	Tables []schema.Table `json:"tables"`
}

// personal columns: names only in reports, never values
var personalCols = map[string]bool{"narozeni": true, "umrti": true, "email": true, "telefon": true, "fax": true, "ulice": true,
	"obec": true, "psc": true, "psp_telefon": true, "adresa": true, "sirka": true, "delka": true, "facebook": true, "web": true}

// tableFor maps an UNL file name to the documented table name.
func tableFor(file string) string {
	b := strings.TrimSuffix(strings.ToLower(filepath.Base(file)), ".unl")
	if m := regexp.MustCompile(`^hl\d{4}([szxv]|h\d+)$`).FindStringSubmatch(b); m != nil {
		switch {
		case m[1] == "s":
			return "hl_hlasovani"
		case m[1] == "z":
			return "hl_check"
		case m[1] == "x":
			return "hl_zposlanec"
		case m[1] == "v":
			return "hl_vazby"
		default:
			return "hl_poslanec"
		}
	}
	if b == "tisk_eklep" || b == "tz_eklep" {
		return "tisk_eklep, tz_eklep"
	}
	return b
}

type colStat struct {
	Name     string  `json:"name"`
	DocType  string  `json:"doc_type,omitempty"`
	NullPct  float64 `json:"null_pct"`
	Pattern  string  `json:"dominant_pattern"`
	Personal bool    `json:"personal,omitempty"`
}

type fileInv struct {
	Zip        string         `json:"zip"`
	File       string         `json:"file"`
	Table      string         `json:"table"`
	InSchema   bool           `json:"in_schema"`
	Bytes      int64          `json:"bytes"`
	Encoding   string         `json:"encoding"`
	Delimiter  string         `json:"delimiter"`
	Rows       int            `json:"rows"`
	ColsHist   map[int]int    `json:"columns_histogram"`
	DocCols    int            `json:"doc_columns"`
	Columns    []colStat      `json:"columns"`
	Samples    [][]string     `json:"samples_utf8"`
	Stats      unl.Stats      `json:"stats"`
	Anomalies  []string       `json:"anomalies"`
	ModTime    string         `json:"zip_entry_modified"`
}

type zipInv struct {
	File         string    `json:"file"`
	URL          string    `json:"url"`
	Status       int       `json:"status"`
	LastModified string    `json:"last_modified"`
	ETag         string    `json:"etag"`
	Size         int64     `json:"size"`
	StatedSize   string    `json:"stated_size"`
	SHA256       string    `json:"sha256"`
	Entries      []string  `json:"entries"`
	FetchedAt    time.Time `json:"fetched_at"`
}

var patterns = []struct{ name, re string }{
	{"int", `^-?\d+$`},
	{"date DD.MM.YYYY", `^\d{2}\.\d{2}\.\d{4}$`},
	{"datetime YYYY-MM-DD HH", `^\d{4}-\d{2}-\d{2} \d{2}$`},
	{"datetime YYYY-MM-DD HH:MM", `^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$`},
	{"datetime YYYY-MM-DD HH:MM:SS", `^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`},
	{"datetime YYYY-MM-DD HH:MM:SS.f", `^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d+$`},
	{"time HH:MM", `^\d{1,2}:\d{2}$`},
	{"decimal", `^-?\d+\.\d+$`},
	{"text", `.`},
}
var patternRes = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, p := range patterns {
		out = append(out, regexp.MustCompile(p.re))
	}
	return out
}()

func classify(s string) string {
	for i, re := range patternRes {
		if re.MatchString(s) {
			return patterns[i].name
		}
	}
	return "text"
}

func runZips(args []string) error {
	var ds dsFile
	if err := readJSON(P("recon", "datasets.json"), &ds); err != nil {
		return err
	}
	var sc schemaFile
	_ = readJSON(P("recon", "schema.json"), &sc)
	tables := map[string]schema.Table{}
	for _, t := range sc.Tables {
		tables[t.Name] = t
	}
	var zips []zipInv
	var files []fileInv
	var sums []string
	for _, d := range ds.Datasets {
		dst := P("raw", "zip", d.File)
		m, err := client.Get(d.URL, dst, "zip", 0)
		if err != nil {
			return fmt.Errorf("%s: %w", d.URL, err)
		}
		zi := zipInv{File: d.File, URL: d.URL, Status: m.Status, LastModified: m.H("Last-Modified"), ETag: m.H("Etag"),
			Size: m.Size, StatedSize: d.StatedSize, SHA256: m.SHA256, FetchedAt: m.FetchedAt}
		fmt.Printf("%s %d %d bytes %s\n", d.File, m.Status, m.Size, zi.LastModified)
		if m.NotModified {
			if old, err := readMetaFile(dst); err == nil {
				zi.LastModified, zi.ETag = old.H("Last-Modified"), old.H("Etag")
			}
		}
		sums = append(sums, zi.SHA256+"  "+d.File)
		zr, err := zip.OpenReader(dst)
		if err != nil {
			zi.Entries = []string{"ERROR: " + err.Error()}
			zips = append(zips, zi)
			continue
		}
		outDir := P("raw", "unl", strings.TrimSuffix(d.File, ".zip"))
		os.MkdirAll(outDir, 0o755)
		for _, f := range zr.File {
			zi.Entries = append(zi.Entries, fmt.Sprintf("%s (%d B, %s)", f.Name, f.UncompressedSize64, f.Modified.Format(time.RFC3339)))
			if f.FileInfo().IsDir() || strings.Contains(f.Name, "..") {
				continue
			}
			target := filepath.Join(outDir, filepath.Base(f.Name))
			if err := extract(f, target); err != nil {
				return err
			}
			fi := inventoryFile(d.File, target, tables)
			fi.ModTime = f.Modified.Format(time.RFC3339)
			files = append(files, fi)
		}
		zr.Close()
		zips = append(zips, zi)
	}
	sort.Strings(sums)
	os.WriteFile(P("raw", "zip", "SHA256SUMS"), []byte(strings.Join(sums, "\n")+"\n"), 0o644)
	// documented tables without a file
	seen := map[string]bool{}
	for _, f := range files {
		seen[f.Table] = true
	}
	var missing []string
	for name := range tables {
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	var undocumented []string
	for _, f := range files {
		if !f.InSchema {
			undocumented = append(undocumented, f.Zip+"/"+f.File)
		}
	}
	return writeJSON(P("recon", "inventory.json"), map[string]any{
		"zips": zips, "files": files, "documented_tables_without_file": missing, "files_without_documentation": undocumented,
	})
}

func readMetaFile(dst string) (*metaWrap, error) {
	var m metaWrap
	return &m, readJSON(dst+".headers.json", &m)
}

type metaWrap struct {
	Header map[string][]string `json:"header"`
}

func (m *metaWrap) H(k string) string {
	for kk, v := range m.Header {
		if strings.EqualFold(kk, k) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func extract(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, io.LimitReader(rc, 4<<30))
	return err
}

func inventoryFile(zipName, path string, tables map[string]schema.Table) fileInv {
	fi := fileInv{Zip: zipName, File: filepath.Base(path), Table: tableFor(path), Delimiter: "|", ColsHist: map[int]int{}}
	st, _ := os.Stat(path)
	if st != nil {
		fi.Bytes = st.Size()
	}
	t, ok := tables[fi.Table]
	fi.InSchema = ok
	fi.DocCols = len(t.Columns)
	f, err := os.Open(path)
	if err != nil {
		fi.Anomalies = append(fi.Anomalies, err.Error())
		return fi
	}
	defer f.Close()
	r := unl.NewReader(f)
	var nulls []int
	var pats []map[string]int
	for {
		rec, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			fi.Anomalies = append(fi.Anomalies, err.Error())
			break
		}
		fi.Rows++
		fi.ColsHist[len(rec)]++
		for len(nulls) < len(rec) {
			nulls = append(nulls, 0)
			pats = append(pats, map[string]int{})
		}
		for i, v := range rec {
			if v == nil {
				nulls[i]++
			} else if fi.Rows <= 200000 {
				pats[i][classify(*v)]++
			}
		}
		if len(fi.Samples) < 3 {
			var row []string
			for i, v := range rec {
				name := ""
				if i < len(t.Columns) {
					name = t.Columns[i].Name
				}
				switch {
				case personalCols[name]:
					row = append(row, "<osobní údaj>")
				case v == nil:
					row = append(row, "NULL")
				default:
					row = append(row, *v)
				}
			}
			fi.Samples = append(fi.Samples, row)
		}
	}
	fi.Stats = r.Stats
	switch {
	case r.Stats.HighBytes == 0:
		fi.Encoding = "ASCII (cp1250-compatible)"
	case r.Stats.ValidUTF8Lines > 0 && r.Stats.ValidUTF8Lines*2 > fi.Rows:
		fi.Encoding = "probably UTF-8"
	default:
		fi.Encoding = "windows-1250"
	}
	for i := range nulls {
		cs := colStat{NullPct: round2(100 * float64(nulls[i]) / float64(max(fi.Rows, 1)))}
		if i < len(t.Columns) {
			cs.Name, cs.DocType = t.Columns[i].Name, t.Columns[i].Type
			cs.Personal = personalCols[cs.Name]
		} else {
			cs.Name = fmt.Sprintf("undocumented_col%d", i+1)
		}
		best, bn := "", 0
		for p, n := range pats[i] {
			if n > bn {
				best, bn = p, n
			}
		}
		cs.Pattern = best
		fi.Columns = append(fi.Columns, cs)
	}
	if len(fi.ColsHist) > 1 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("inconsistent column count: %v", fi.ColsHist))
	}
	if ok {
		for n := range fi.ColsHist {
			if n != fi.DocCols {
				fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("column count %d differs from documentation %d", n, fi.DocCols))
			}
		}
	}
	if r.Stats.EscapedPipes > 0 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("%d escaped '|' inside values", r.Stats.EscapedPipes))
	}
	if r.Stats.EscapedNewline > 0 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("%d escaped newlines inside values", r.Stats.EscapedNewline))
	}
	if r.Stats.UndefinedBytes > 0 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("%d bytes undefined in cp1250", r.Stats.UndefinedBytes))
	}
	if r.Stats.NoTrailingPipe > 0 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("%d records without trailing '|'", r.Stats.NoTrailingPipe))
	}
	if r.Stats.CRLF > 0 {
		fi.Anomalies = append(fi.Anomalies, fmt.Sprintf("%d CRLF line endings", r.Stats.CRLF))
	}
	return fi
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }

func runHeads(args []string) error {
	var ds dsFile
	if err := readJSON(P("recon", "datasets.json"), &ds); err != nil {
		return err
	}
	var out []map[string]any
	for _, d := range ds.Datasets {
		m, err := client.Head(d.URL)
		if err != nil {
			out = append(out, map[string]any{"file": d.File, "error": err.Error()})
			continue
		}
		out = append(out, map[string]any{"file": d.File, "status": m.Status, "last_modified": m.H("Last-Modified"), "etag": m.H("Etag"), "content_length": m.Size, "checked_at": m.FetchedAt})
	}
	return writeJSON(P("recon", "heads_"+time.Now().Format("20060102-1504")+".json"), out)
}
