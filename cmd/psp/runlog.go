package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"runtime/debug"
	"time"
)

// gitCommit is the VCS revision embedded by the Go toolchain ("" when unknown).
func gitCommit() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", false
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if len(rev) > 12 {
			rev = rev[:12]
		}
		if dirty && rev != "" {
			rev += "+dirty"
		}
		return rev
	}
	return ""
}

// startRun records the start of a command in app.sqlite and returns the run id.
func startRun(db *sql.DB, kind, model, prompt string) (int64, error) {
	host, _ := os.Hostname()
	res, err := db.Exec(`INSERT INTO run (kind, started_at, model, prompt, git_commit, host) VALUES (?,?,?,?,?,?)`,
		kind, time.Now().UTC().Format(time.RFC3339), nullStr(model), nullStr(prompt), gitCommit(), host)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func finishRun(db *sql.DB, id int64, stats any) error {
	b, _ := json.Marshal(stats)
	_, err := db.Exec(`UPDATE run SET finished_at = ?, stats = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), string(b), id)
	return err
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// dbtx is the part of *sql.DB used by index builders.
type dbtx interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
	Begin() (*sql.Tx, error)
}
