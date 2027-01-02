package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"pspdata/internal/cite"
)

// UC35 of plan 2 (§10): clip → archive. The Go side gives the clip builder the speaker
// facts of each source window and runs the text path (quotation search) over transcripts.

func init() {
	register("clip", "clip meta|text: UC35 clip sources (dominant speaker per window) and text path over ASR transcripts (plan 2, §10)", runClip)
}

func runClip(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: psp clip meta|text")
	}
	switch args[0] {
	case "meta":
		return clipMeta(args[1:])
	case "text":
		return clipText(args[1:])
	}
	return fmt.Errorf("unknown clip subcommand %q", args[0])
}

// clipMeta writes, for every clip source window, its part and the speaker holding most of
// the part's text (share of characters). Splices need two passages of one speaker.
func clipMeta(args []string) error {
	fs := flag.NewFlagSet("clip meta", flag.ContinueOnError)
	planPath := fs.String("plan", P("audio", "plan.json"), "A0 plan")
	out := fs.String("out", P("audio", "clipsrc_meta.jsonl"), "output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var plan audioPlan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	files := map[string]audioFile{}
	for _, f := range plan.Files {
		files[f.Name] = f
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	n, withSpeaker := 0, 0
	for _, name := range plan.Clipsrc {
		af := files[name]
		var osoba sql.NullInt64
		var top, total sql.NullFloat64
		db.QueryRow(`SELECT id_osoba, max(c), (SELECT sum(chars) FROM speech WHERE id_steno = ?) FROM
			(SELECT id_osoba, sum(chars) AS c FROM speech WHERE id_steno = ? AND id_osoba IS NOT NULL GROUP BY id_osoba)`,
			af.IDSteno, af.IDSteno).Scan(&osoba, &top, &total)
		share := 0.0
		if total.Valid && total.Float64 > 0 {
			share = top.Float64 / total.Float64
		}
		rec := map[string]any{"name": name, "date": af.Date, "id_steno": af.IDSteno, "obdobi": af.Obdobi, "speaker_share": share}
		if osoba.Valid && share >= 0.9 {
			rec["speaker"] = osoba.Int64 // used only to pair splice passages, never reported
			withSpeaker++
		}
		enc.Encode(rec)
		n++
	}
	fmt.Printf("clip sources %d, one speaker ≥ 90 %% of the part %d → %s\n", n, withSpeaker, *out)
	return nil
}

// clipText runs the quotation search for every transcript and maps the matched speech to
// its part and the A0 windows that contain the part.
func clipText(args []string) error {
	fs := flag.NewFlagSet("clip text", flag.ContinueOnError)
	in := fs.String("in", P("clips", "asr.jsonl"), "transcripts {id, text}")
	out := fs.String("out", P("clips", "text.jsonl"), "output")
	planPath := fs.String("plan", P("audio", "plan.json"), "A0 plan")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var plan audioPlan
	if err := readJSON(*planPath, &plan); err != nil {
		return err
	}
	windows := map[int64][]string{}
	for _, f := range plan.Files {
		if f.IDSteno != 0 {
			windows[f.IDSteno] = append(windows[f.IDSteno], f.Name)
		}
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	b, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	for _, l := range strings.Split(string(b), "\n") {
		var c struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(l), &c) != nil || c.ID == "" {
			continue
		}
		rec := map[string]any{"id": c.ID, "match": "not_found", "score": 0.0}
		if len(strings.Fields(c.Text)) >= 5 {
			r, err := cite.Find(db, c.Text)
			if err != nil {
				return fmt.Errorf("%s: %w", c.ID, err)
			}
			rec["match"], rec["score"] = r.Match, r.Score
			if r.SpeechID != 0 {
				var idSteno int64
				db.QueryRow(`SELECT id_steno FROM speech WHERE id = ?`, r.SpeechID).Scan(&idSteno)
				rec["id_steno"], rec["speech_id"] = idSteno, r.SpeechID
				// the part plus its neighbours: a 30 s clip may start in the previous window
				var ws []string
				for _, d := range []int64{-1, 0, 1} {
					ws = append(ws, windows[idSteno+d]...)
				}
				rec["windows"] = ws
			}
		}
		enc.Encode(rec)
	}
	return nil
}
