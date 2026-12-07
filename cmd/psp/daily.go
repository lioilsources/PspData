package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

func init() {
	register("daily", "daily: zips → load → steno fetch → parse → quality → index → align → check → agg (plan 1, §13.1; no GPU)", runDaily)
}

// dailySteps run as child processes, so a failing step can't leave the caller with a
// half-replaced mirror attached.
var dailySteps = [][]string{
	{"zips"},
	{"load"},
	{"steno", "fetch", "--obdobi", "2025ps"},
	{"parse", "--obdobi", "2025ps"},
	{"quality"},
	{"index", "passages"},
	{"index", "fts"},
	{"align"},
	{"check"},
	{"agg"},
	{"backup"},
}

func runDaily(args []string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	t0 := time.Now()
	for _, step := range dailySteps {
		ts := time.Now()
		cmd := exec.Command(self, step...)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			// a failed quality gate stops the chain: nothing new is published (plan 1, §13.2)
			return fmt.Errorf("daily step %q: %w", strings.Join(step, " "), err)
		}
		slog.Info("daily step", "step", strings.Join(step, " "), "took", time.Since(ts).Round(time.Second))
	}
	slog.Info("daily done", "took", time.Since(t0).Round(time.Second))
	return nil
}
