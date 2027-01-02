package store

import (
	"path/filepath"
	"testing"
)

func TestOpenMigratesTwice(t *testing.T) {
	p := filepath.Join(t.TempDir(), "app.sqlite")
	for i := 0; i < 2; i++ {
		db, err := Open(p, "")
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n < 1 {
			t.Fatalf("no migration recorded")
		}
		// FTS5 must be available in modernc sqlite (O6)
		if _, err := db.Exec(`INSERT INTO passage_fts(rowid, stems) VALUES (1, 'zakon rozpocet')`); err != nil {
			t.Fatalf("fts5: %v", err)
		}
		var id int
		if err := db.QueryRow(`SELECT rowid FROM passage_fts WHERE passage_fts MATCH 'rozpocet'`).Scan(&id); err != nil || id != 1 {
			t.Fatalf("fts5 match: %v %d", err, id)
		}
		if _, err := db.Exec(`DELETE FROM passage_fts`); err != nil {
			t.Fatalf("fts5 delete: %v", err)
		}
		db.Close()
	}
}
