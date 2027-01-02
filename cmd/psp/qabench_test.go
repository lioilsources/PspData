package main

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestParseLabel(t *testing.T) {
	cases := map[string]string{
		`{"label": "true"}`:                     "true",
		"```json\n{\"label\":\"Unknown\"}\n```": "unknown",
		`{"label": "maybe"}`:                    "invalid",
		`nevím`:                                 "invalid",
	}
	for in, want := range cases {
		if got := parseLabel(in); got != want {
			t.Errorf("parseLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunReadOnly(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE t(a INTEGER, b TEXT); INSERT INTO t VALUES (1,'x'),(2,NULL)`); err != nil {
		t.Fatal(err)
	}
	out, err := runReadOnly(context.Background(), db, "SELECT a, b FROM t ORDER BY a;")
	if err != nil {
		t.Fatal(err)
	}
	if out != "a\tb\n1\tx\n2\t\n" {
		t.Fatalf("got %q", out)
	}
	for _, q := range []string{"DELETE FROM t", "SELECT 1; DROP TABLE t", "", "WITH x AS (SELECT 1) DELETE FROM t"} {
		if _, err := runReadOnly(context.Background(), db, q); err == nil {
			t.Errorf("%q must be refused", q)
		}
	}
}

func TestPageText(t *testing.T) {
	h := `<html><head><style>p{}</style></head><body><nav>x</nav><main><h1>Hlasování 5</h1><p>Pro &amp; proti:  <b>10</b></p><script>1</script></main></body></html>`
	got := pageText(h)
	if !strings.Contains(got, "Hlasování 5") || !strings.Contains(got, "Pro & proti:") || strings.Contains(got, "p{}") {
		t.Fatalf("got %q", got)
	}
}
