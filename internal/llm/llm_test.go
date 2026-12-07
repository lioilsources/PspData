package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExtractJSON(t *testing.T) {
	if _, ok := ExtractJSON("```json\n{\"a\": 1}\n```"); !ok {
		t.Fatal("fenced JSON not found")
	}
	if _, ok := ExtractJSON("[1,2]"); ok {
		t.Fatal("array accepted")
	}
}

// fake server: first answer per key is invalid JSON, the retry is valid
func TestRunResumesAndRetries(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		atomic.AddInt32(&calls, 1)
		content := `{"ok": true}`
		if len(req.Messages) == 2 && strings.Contains(req.Messages[1].Content, "bad") {
			content = "not json"
		}
		json.NewEncoder(w).Encode(map[string]any{"model": "fake", "choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}},
			"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 3}})
	}))
	defer srv.Close()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.jsonl")
	out := filepath.Join(dir, "out.jsonl")
	lines := `{"key":"a","prompt":"extract-v1","user":"good"}` + "\n" + `{"key":"b","prompt":"extract-v1","user":"bad"}` + "\n"
	os.WriteFile(in, []byte(lines), 0o644)
	c := &Client{URL: srv.URL, Model: "fake", HTTP: srv.Client()}
	st, err := Run(context.Background(), c, in, out, 2)
	if err != nil || st.Done != 2 || st.Retried != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	st, err = Run(context.Background(), c, in, out, 2)
	if err != nil || st.Skipped != 2 || st.Done != 0 {
		t.Fatalf("resume: %+v %v", st, err)
	}
	if calls != 3 {
		t.Fatalf("calls %d", calls)
	}
}

func TestSalvage(t *testing.T) {
	cut := `{"stance": {"label": "for", "quote": "a", "confidence": 0.9}, "statements": [{"quote": "q1", "claim": "c1"}, {"quote": "q2", "cla`
	raw, ok := Salvage(cut)
	if !ok {
		t.Fatal("not salvaged")
	}
	var v struct {
		Stance     map[string]any   `json:"stance"`
		Statements []map[string]any `json:"statements"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Statements) != 1 || v.Stance["label"] != "for" {
		t.Fatalf("%s %v", raw, err)
	}
	if _, ok := Salvage(`{"stance": {"lab`); ok {
		t.Fatal("salvaged nothing usable")
	}
}
