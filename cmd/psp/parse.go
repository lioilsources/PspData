package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"pspdata/internal/fetch"
	"pspdata/internal/norm"
	"pspdata/internal/pspurl"
	"pspdata/internal/steno"
	"pspdata/internal/store"
)

func init() {
	register("parse", "parse [--obdobi 2021ps,2025ps] [--force]: steno HTML → app.sqlite part, speech (speaker, continuation, bod, tisk, club, audio window)", runParse)
}

func openApp() (*sql.DB, error) { return store.Open(P("app.sqlite"), P("psp.sqlite")) }

// partRow is one row of psp.steno in scope.
type partRow struct {
	idSteno, schuze, turn int
	date                  string
	fromMin, toMin        sql.NullInt64
}

// recRow is one row of psp.rec for a part, ordered by aname.
type recRow struct {
	aname, idOsoba, idBod, druh int
}

// parsedSpeech is a speech before resolution.
type parsedSpeech struct {
	seq      int
	aname    int // > 0 from HTML anchor, < 0 anonymous (k-th), 0 none
	idOsoba  int // from href
	source   string
	label    string
	text     string
	isCont   bool
	contName string
}

var reAudioFile = regexp.MustCompile(`(\d{16})\.mp3`)

func runParse(args []string) error {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	obd := fs.String("obdobi", "2021ps,2025ps", "periods")
	force := fs.Bool("force", false, "re-parse parts whose HTML did not change")
	if err := fs.Parse(args); err != nil {
		return err
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := startRun(db, "parse", "", "")
	if err != nil {
		return err
	}
	t0 := time.Now()
	st := map[string]int{}
	for _, o := range splitList(*obd) {
		org, ok := pspurl.OrgByPeriod[o]
		if !ok {
			return fmt.Errorf("unknown period %q", o)
		}
		if err := parsePeriod(db, o, org, *force, st); err != nil {
			return err
		}
	}
	st["seconds"] = int(time.Since(t0).Seconds())
	slog.Info("parse done", "stats", st)
	return finishRun(db, run, st)
}

func parsePeriod(db *sql.DB, obdobi string, org int, force bool, st map[string]int) error {
	rows, err := db.Query(`SELECT id_steno, schuze, turn, od_steno, od_t, do_t FROM psp.steno WHERE id_org = ? AND od_steno IS NOT NULL ORDER BY schuze, turn`, org)
	if err != nil {
		return err
	}
	var parts []partRow
	for rows.Next() {
		var p partRow
		if err := rows.Scan(&p.idSteno, &p.schuze, &p.turn, &p.date, &p.fromMin, &p.toMin); err != nil {
			rows.Close()
			return err
		}
		parts = append(parts, p)
	}
	rows.Close()
	known := map[int]string{}
	krows, err := db.Query(`SELECT id_steno, html_sha256 FROM part WHERE obdobi = ?`, obdobi)
	if err != nil {
		return err
	}
	for krows.Next() {
		var id int
		var h string
		krows.Scan(&id, &h)
		known[id] = h
	}
	krows.Close()
	audio := map[string]map[string]bool{}
	now := time.Now().UTC().Format(time.RFC3339)
	// parse changed parts, grouped by meeting so that the next part of a changed part
	// is re-parsed too (its continuation may point to a new last speech)
	var tx *sql.Tx
	prevChanged := false
	prevSchuze := -1
	for i, p := range parts {
		if p.schuze != prevSchuze {
			if tx != nil {
				if err := tx.Commit(); err != nil {
					return err
				}
			}
			if tx, err = db.Begin(); err != nil {
				return err
			}
			prevSchuze, prevChanged = p.schuze, false
		}
		name, ok := pspurl.PartFile(p.schuze, p.turn)
		if !ok {
			st["part_name_unknown"]++
			continue
		}
		path := filepath.Join(stenoDir(obdobi, p.schuze), name)
		raw, err := os.ReadFile(path)
		if err != nil {
			st["part_missing"]++
			prevChanged = false
			continue
		}
		sum := sha256.Sum256(raw)
		h := hex.EncodeToString(sum[:])
		if !force && known[p.idSteno] == h && !prevChanged {
			st["part_unchanged"]++
			continue
		}
		_ = i
		prevChanged = known[p.idSteno] != h
		speeches := parseSpeeches(raw)
		fetched := now
		if m, err := fetch.ReadMeta(path + ".headers.json"); err == nil {
			fetched = m.FetchedAt.UTC().Format(time.RFC3339)
		} else if fi, err := os.Stat(path); err == nil {
			fetched = fi.ModTime().UTC().Format(time.RFC3339)
		}
		chars := 0
		for _, s := range speeches {
			chars += utf8.RuneCountInString(s.text)
		}
		var win sql.NullString
		if p.fromMin.Valid {
			w := pspurl.AudioWindow(p.date, int(p.fromMin.Int64))
			if audioListed(audio, obdobi, p.date, w) {
				win = sql.NullString{String: w, Valid: true}
			}
		}
		if _, err := tx.Exec(`DELETE FROM speech WHERE id_steno = ?`, p.idSteno); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO part (id_steno, obdobi, id_org, schuze, turn, date, from_min, to_min, file, url, audio_window, html_sha256, chars, fetched_at, parsed_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id_steno) DO UPDATE SET date=excluded.date, from_min=excluded.from_min, to_min=excluded.to_min, file=excluded.file, url=excluded.url,
			  audio_window=excluded.audio_window, html_sha256=excluded.html_sha256, chars=excluded.chars, fetched_at=excluded.fetched_at, parsed_at=excluded.parsed_at`,
			p.idSteno, obdobi, org, p.schuze, p.turn, p.date, p.fromMin, p.toMin, name, pspurl.Part(obdobi, p.schuze, name, 0), win, h, chars, fetched, now); err != nil {
			return fmt.Errorf("part %d: %w", p.idSteno, err)
		}
		for _, s := range speeches {
			id := p.idSteno*1000 + s.seq
			var aname, osoba sql.NullInt64
			if s.aname > 0 {
				aname = sql.NullInt64{Int64: int64(s.aname), Valid: true}
			}
			if s.idOsoba > 0 {
				osoba = sql.NullInt64{Int64: int64(s.idOsoba), Valid: true}
			}
			if _, err := tx.Exec(`INSERT INTO speech (id, id_steno, seq, aname, id_osoba, id_source, label, role, utterance, text, chars)
				VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, p.idSteno, s.seq, aname, osoba, s.source, s.label, "other", id, s.text, utf8.RuneCountInString(s.text)); err != nil {
				return fmt.Errorf("speech %d: %w", id, err)
			}
			// remember anonymous order for resolution
			if s.aname < 0 {
				if _, err := tx.Exec(`UPDATE speech SET aname = ? WHERE id = ?`, s.aname, id); err != nil {
					return err
				}
			}
		}
		st["part_parsed"]++
		st["speech_parsed"] += len(speeches)
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return resolvePeriod(db, obdobi, org, st)
}

// parseSpeeches turns one part file into speeches with normalised text (N1–N4).
func parseSpeeches(raw []byte) []parsedSpeech {
	p := steno.ParsePart(raw)
	var out []parsedSpeech
	for _, s := range p.Speeches {
		text := norm.Clean(s.Text)
		label := norm.Clean(s.Label)
		if text == "" && label == "" {
			continue
		}
		ps := parsedSpeech{seq: len(out) + 1, aname: s.Aname, idOsoba: s.IDOsoba, label: label, text: text}
		switch {
		case s.Pokracuje:
			ps.source, ps.isCont, ps.contName = "continuation", true, label
		case s.IDOsoba > 0:
			ps.source = "href"
		case s.Aname > 0:
			ps.source = "aname"
		case s.Aname < 0:
			ps.source = "order"
		default:
			ps.source = "none"
		}
		out = append(out, ps)
	}
	return out
}

// audioListed reports whether the audio index page of the day lists window w.
func audioListed(cache map[string]map[string]bool, obdobi, date, w string) bool {
	if w == "" {
		return false
	}
	m, ok := cache[date]
	if !ok {
		m = map[string]bool{}
		if b, err := os.ReadFile(audioIndexPath(obdobi, date)); err == nil {
			for _, x := range reAudioFile.FindAllStringSubmatch(string(b), -1) {
				m[x[1]] = true
			}
		}
		cache[date] = m
	}
	return m[w]
}

// roleFromLabel classifies a published speaker header.
func roleFromLabel(label string) string {
	l := strings.ToLower(label)
	switch {
	case strings.HasPrefix(l, "předsedající"):
		return "chair"
	case strings.HasPrefix(l, "ministr"), strings.HasPrefix(l, "předseda vlády"), strings.HasPrefix(l, "předsedkyně vlády"),
		strings.HasPrefix(l, "místopředseda vlády"), strings.HasPrefix(l, "místopředsedkyně vlády"), strings.HasPrefix(l, "člen vlády"), strings.HasPrefix(l, "členka vlády"):
		return "government"
	case strings.HasPrefix(l, "poslan"):
		return "mp"
	case strings.HasPrefix(l, "předseda psp"), strings.HasPrefix(l, "předsedkyně psp"), strings.HasPrefix(l, "místopředseda psp"), strings.HasPrefix(l, "místopředsedkyně psp"):
		return "chair"
	}
	return "other"
}

// role combines rec.druh (2, 4 = chairing; 3, 5 = speaking) with the label.
func role(label string, druh int) string {
	r := roleFromLabel(label)
	switch druh {
	case 2, 4:
		return "chair"
	case 3, 5:
		if r == "chair" { // the Speaker or a deputy speaking from the floor
			return "mp"
		}
	}
	return r
}
