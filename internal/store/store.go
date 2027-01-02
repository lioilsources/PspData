// Package store opens app.sqlite (derived data, migrated) with psp.sqlite (the mirror)
// attached read-only as schema "psp".
package store

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open opens (and migrates) app.sqlite at appPath. If pspPath is not empty, the mirror is
// attached read-only as "psp".
func Open(appPath, pspPath string) (*sql.DB, error) {
	dsn := appPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(OFF)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", appPath, err)
	}
	// one connection keeps ATTACH and temp tables visible to every statement
	db.SetMaxOpenConns(1)
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	if pspPath != "" {
		u := "file:" + (&url.URL{Path: pspPath}).EscapedPath() + "?mode=ro&immutable=1"
		if _, err := db.Exec(`ATTACH DATABASE ? AS psp`, u); err != nil {
			db.Close()
			return nil, fmt.Errorf("attach %s: %w", pspPath, err)
		}
	}
	return db, nil
}

// Migrate applies embedded migrations not yet recorded in schema_migrations.
func Migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY)`); err != nil {
		return fmt.Errorf("migrations table: %w", err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, n := range names {
		base := strings.TrimPrefix(n, "migrations/")
		var x int
		if err := db.QueryRow(`SELECT count(*) FROM schema_migrations WHERE name = ?`, base).Scan(&x); err != nil {
			return err
		}
		if x > 0 {
			continue
		}
		b, err := migrations.ReadFile(n)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(b)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", base, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(name) VALUES (?)`, base); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s: %w", base, err)
		}
	}
	return nil
}
