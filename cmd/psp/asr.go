package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func init() {
	register("asr", "asr longform: reference texts for the A0 long-form windows (plan 2, §6.1 set L) → asr/longform.jsonl", runASR)
}

func runASR(args []string) error {
	if len(args) == 0 || args[0] != "longform" {
		return fmt.Errorf("usage: psp asr longform [--plan P] [--out O]")
	}
	fs := flag.NewFlagSet("asr longform", flag.ContinueOnError)
	planPath := fs.String("plan", P("audio", "plan.json"), "A0 plan")
	out := fs.String("out", P("asr", "longform.jsonl"), "output")
	if err := fs.Parse(args[1:]); err != nil {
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
	byDay := map[string][]audioFile{}
	for _, n := range plan.Longform {
		f := files[n]
		byDay[f.Date] = append(byDay[f.Date], f)
	}
	db, err := openApp()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	w, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer w.Close()
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	var days []string
	for d := range byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	missing := 0
	for _, d := range days {
		fl := byDay[d]
		sort.Slice(fl, func(i, j int) bool { return fl[i].Name < fl[j].Name })
		var names, texts []string
		var parts []int64
		for _, f := range fl {
			var sb strings.Builder
			rows, err := db.Query(`SELECT text FROM speech WHERE id_steno = ? ORDER BY seq`, f.IDSteno)
			if err != nil {
				return err
			}
			for rows.Next() {
				var t string
				rows.Scan(&t)
				sb.WriteString(t)
				sb.WriteString("\n")
			}
			rows.Close()
			if sb.Len() == 0 {
				missing++
			}
			names, parts = append(names, f.Name), append(parts, f.IDSteno)
			texts = append(texts, sb.String())
		}
		if err := enc.Encode(map[string]any{"date": d, "windows": names, "id_steno": parts, "text": strings.Join(texts, "")}); err != nil {
			return err
		}
	}
	fmt.Printf("days %d, windows %d, parts without text %d → %s\n", len(days), len(plan.Longform), missing, *out)
	return nil
}
