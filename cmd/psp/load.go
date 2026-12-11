package main

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"pspdata/internal/schema"
	"pspdata/internal/unl"
)

func init() {
	register("load", "load every unpacked UNL file into psp.sqlite (tables named after PSP documentation)", runLoad)
}

// assumedTables maps undocumented files to documented tables by column count (assumption, see inventory).
var assumedTables = map[string]string{"li": "los_interpelaci", "p-stav": "ui_stav"}

func sqlIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func sqlType(doc string) string {
	if strings.HasPrefix(doc, "int") {
		return "INTEGER"
	}
	return "TEXT"
}

func openDB() (*sql.DB, error) { return openPSP(P("psp.sqlite")) }

func openPSP(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(OFF)&_pragma=synchronous(OFF)&_pragma=cache_size(-200000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func runLoad(args []string) error {
	var sc schemaFile
	if err := readJSON(P("recon", "schema.json"), &sc); err != nil {
		return err
	}
	tables := map[string]schema.Table{}
	for _, t := range sc.Tables {
		tables[t.Name] = t
	}
	// build next to the live mirror and swap only after success
	next := P("psp.sqlite.new")
	os.Remove(next)
	db, err := openPSP(next)
	if err != nil {
		return err
	}
	defer db.Close()
	files, _ := filepath.Glob(P("raw", "unl", "*", "*.unl"))
	sort.Strings(files)
	created := map[string]int{}
	loadedOnce := map[string]bool{}
	reYear := regexp.MustCompile(`^hl(\d{4})`)
	summary := map[string]int{}
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".unl")
		zipDir := filepath.Base(filepath.Dir(f))
		tname := tableFor(f)
		if a, ok := assumedTables[base]; ok {
			tname = a
		}
		if tname == "tisk_eklep, tz_eklep" {
			tname = base
		}
		// omluvy and zmatecne are identical copies inside every hl-*.zip
		if base == "omluvy" || base == "zmatecne" {
			if loadedOnce[base] {
				continue
			}
			loadedOnce[base] = true
		}
		doc := tables[tableFor(f)]
		if a, ok := assumedTables[base]; ok {
			doc = tables[a]
		}
		period := ""
		if m := reYear.FindStringSubmatch(base); m != nil {
			period = m[1]
		}
		in, err := os.Open(f)
		if err != nil {
			return err
		}
		r := unl.NewReader(in)
		tx, _ := db.Begin()
		var stmt *sql.Stmt
		n := 0
		t0 := time.Now()
		for {
			rec, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				in.Close()
				return fmt.Errorf("%s: %w", f, err)
			}
			if _, ok := created[tname]; !ok {
				var cols []string
				for i := 0; i < len(rec); i++ {
					name, typ := fmt.Sprintf("col%d", i+1), "TEXT"
					if i < len(doc.Columns) {
						name, typ = doc.Columns[i].Name, sqlType(doc.Columns[i].Type)
					}
					cols = append(cols, sqlIdent(name)+" "+typ)
				}
				cols = append(cols, `"_period" TEXT`, `"_src" TEXT`)
				if _, err := tx.Exec("CREATE TABLE " + sqlIdent(tname) + " (" + strings.Join(cols, ", ") + ")"); err != nil {
					return err
				}
				created[tname] = len(rec)
			}
			if stmt == nil {
				ph := strings.TrimSuffix(strings.Repeat("?,", created[tname]+2), ",")
				stmt, err = tx.Prepare("INSERT INTO " + sqlIdent(tname) + " VALUES (" + ph + ")")
				if err != nil {
					return err
				}
			}
			vals := make([]any, created[tname]+2)
			for i := 0; i < created[tname] && i < len(rec); i++ {
				if rec[i] != nil {
					vals[i] = *rec[i]
				}
			}
			vals[created[tname]] = period
			vals[created[tname]+1] = zipDir + "/" + base
			if _, err := stmt.Exec(vals...); err != nil {
				return fmt.Errorf("%s row %d: %w", f, n, err)
			}
			n++
		}
		in.Close()
		if err := tx.Commit(); err != nil {
			return err
		}
		summary[tname] += n
		fmt.Printf("%-22s %-16s %8d rows %s\n", zipDir+"/"+base, tname, n, time.Since(t0).Round(time.Millisecond))
	}
	idx := []string{
		`CREATE INDEX i_hlp ON hl_poslanec(id_hlasovani)`, `CREATE INDEX i_hlp2 ON hl_poslanec(id_poslanec)`,
		`CREATE INDEX i_hlh ON hl_hlasovani(id_hlasovani)`, `CREATE INDEX i_os ON osoby(id_osoba)`,
		`CREATE INDEX i_pos ON poslanec(id_poslanec)`, `CREATE INDEX i_zar ON zarazeni(id_osoba)`,
		`CREATE INDEX i_org ON organy(id_organ)`, `CREATE INDEX i_rec ON rec(id_steno)`, `CREATE INDEX i_steno ON steno(id_steno)`,
		`CREATE INDEX i_bod ON bod_schuze(id_bod)`, `CREATE INDEX i_tisk ON tisky(id_tisk)`, `CREATE INDEX i_schuze ON schuze(id_schuze)`,
		`CREATE INDEX i_hist ON hist(id_tisk)`, `CREATE INDEX i_funkce ON funkce(id_funkce)`,
	}
	for _, q := range idx {
		if _, err := db.Exec(q); err != nil {
			fmt.Fprintln(os.Stderr, "index:", q, err)
		}
	}
	if err := buildHelpers(db); err != nil {
		return err
	}
	db.Exec("ANALYZE")
	if err := db.Close(); err != nil {
		return err
	}
	if err := os.Rename(next, P("psp.sqlite")); err != nil {
		return fmt.Errorf("swap psp.sqlite: %w", err)
	}
	return writeJSON(P("recon", "load.json"), map[string]any{"rows_per_table": summary, "assumed_table_mapping": assumedTables,
		"note": "omluvy.unl and zmatecne.unl are identical in every hl-*.zip and loaded once; _period = period from hlXXXX file name; _src = zip/file"})
}
