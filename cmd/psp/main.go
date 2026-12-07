// Command psp mirrors and analyses the open data of the Czech Chamber of Deputies (psp.cz).
// Every subcommand is idempotent and writes only under $PSP_DATA (default /cold/datasets/psp).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"pspdata/internal/fetch"
)

var (
	dataDir = envOr("PSP_DATA", "/cold/datasets/psp")
	client  *fetch.Client
)

type cmd struct {
	run  func(args []string) error
	help string
}

var cmds = map[string]cmd{}

func register(name, help string, run func([]string) error) { cmds[name] = cmd{run, help} }

func main() {
	if len(os.Args) < 2 || cmds[os.Args[1]].run == nil {
		fmt.Fprintln(os.Stderr, "usage: psp <subcommand> [args]")
		var names []string
		for k := range cmds {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			fmt.Fprintf(os.Stderr, "  %-10s %s\n", k, cmds[k].help)
		}
		os.Exit(2)
	}
	client = fetch.New(filepath.Join(dataDir, "recon", "budget.json"))
	client.RunCap = int64(envInt("PSP_FETCH_BUDGET_MB", 500)) << 20
	t0 := time.Now()
	name := os.Args[1]
	err := cmds[name].run(os.Args[2:])
	status := "ok"
	if err != nil {
		status = "ERROR: " + err.Error()
		fmt.Fprintln(os.Stderr, "psp", name+":", err)
	}
	total, _ := client.Budget()
	logLine(fmt.Sprintf("`psp %s` %s — %s, budget total %.1f MB", strings.Join(os.Args[1:], " "), status, time.Since(t0).Round(time.Second), float64(total)/1e6))
	if err != nil {
		os.Exit(1)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return d
}

func P(parts ...string) string { return filepath.Join(append([]string{dataDir}, parts...)...) }

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func logLine(s string) {
	p := P("recon", "log.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "- %s %s\n", time.Now().Format("2006-01-02 15:04"), s)
}
