// Package llm talks to an OpenAI-compatible chat endpoint (vLLM on the L40S, the LLM
// gateway on SPARK) and runs resumable batches over JSONL files (plan 1, §5.1).
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"pspdata/llm_prompts"
)

// Item is one unit of work in an export file.
type Item struct {
	Key       string          `json:"key"`
	Prompt    string          `json:"prompt"` // e.g. "extract-v1"
	User      string          `json:"user"`
	MaxTokens int             `json:"max_tokens"`
	Meta      json.RawMessage `json:"meta,omitempty"`
}

// Output is one line of a run output file.
type Output struct {
	Key          string `json:"key"`
	Model        string `json:"model"`
	Content      string `json:"content"`
	FinishReason string `json:"finish_reason"`
	PromptTokens int    `json:"prompt_tokens"`
	OutTokens    int    `json:"completion_tokens"`
	LatencyMS    int64  `json:"latency_ms"`
	Retried      bool   `json:"retried,omitempty"`
	Error        string `json:"error,omitempty"`
}

// Client calls the chat completions endpoint.
type Client struct {
	URL, Model, Key string
	HTTP            *http.Client
	// ThinkingOff sends chat_template_kwargs.enable_thinking=false (Qwen3 reasoning models).
	ThinkingOff bool
	// JSONMode sends response_format json_object. Off by default: with vLLM guided decoding
	// Qwen3-30B-A3B answered every extract-v1 item with empty statements (pilot, 2026-12-07).
	JSONMode bool
}

// NewFromEnv reads PSP_LLM_URL, PSP_LLM_MODEL, PSP_LLM_KEY.
func NewFromEnv() (*Client, error) {
	c := &Client{URL: strings.TrimRight(os.Getenv("PSP_LLM_URL"), "/"), Model: os.Getenv("PSP_LLM_MODEL"), Key: os.Getenv("PSP_LLM_KEY"),
		HTTP: &http.Client{Timeout: 10 * time.Minute}, ThinkingOff: os.Getenv("PSP_LLM_THINKING") != "on",
		JSONMode: os.Getenv("PSP_LLM_JSON_MODE") == "on"}
	if c.URL == "" {
		return nil, errors.New("PSP_LLM_URL is not set")
	}
	if c.Model == "" {
		m, err := c.firstModel()
		if err != nil {
			return nil, fmt.Errorf("PSP_LLM_MODEL not set and /models failed: %w", err)
		}
		c.Model = m
	}
	return c, nil
}

func (c *Client) firstModel() (string, error) {
	req, _ := http.NewRequest("GET", c.URL+"/models", nil)
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || len(r.Data) == 0 {
		return "", fmt.Errorf("no model listed: %v", err)
	}
	return r.Data[0].ID, nil
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Chat sends one request with temperature 0.
func (c *Client) Chat(ctx context.Context, system, user string, maxTokens int, extra []message) (Output, error) {
	msgs := []message{{"system", system}, {"user", user}}
	msgs = append(msgs, extra...)
	body := map[string]any{"model": c.Model, "messages": msgs, "temperature": 0, "max_tokens": maxTokens}
	if c.JSONMode {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	if c.ThinkingOff {
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	}
	b, _ := json.Marshal(body)
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return Output{}, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 5 * time.Second):
			}
		}
		t0 := time.Now()
		req, _ := http.NewRequestWithContext(ctx, "POST", c.URL+"/chat/completions", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 500 || resp.StatusCode == 429 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
			continue
		}
		if resp.StatusCode != 200 {
			return Output{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
		}
		var r struct {
			Model   string `json:"model"`
			Choices []struct {
				Message      message `json:"message"`
				FinishReason string  `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &r); err != nil || len(r.Choices) == 0 {
			lastErr = fmt.Errorf("bad response: %v", err)
			continue
		}
		return Output{Model: r.Model, Content: r.Choices[0].Message.Content, FinishReason: r.Choices[0].FinishReason,
			PromptTokens: r.Usage.PromptTokens, OutTokens: r.Usage.CompletionTokens, LatencyMS: time.Since(t0).Milliseconds()}, nil
	}
	return Output{}, lastErr
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ExtractJSON returns the first JSON object in s (models sometimes wrap it in fences).
func ExtractJSON(s string) (json.RawMessage, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "{"); i >= 0 {
		s = s[i:]
	}
	dec := json.NewDecoder(strings.NewReader(s))
	var v json.RawMessage
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	var obj map[string]any
	if json.Unmarshal(v, &obj) != nil {
		return nil, false
	}
	return v, true
}

// RunStats summarises a batch.
type RunStats struct {
	Items, Skipped, Done, Errors, Retried, InvalidJSON int
	PromptTokens, OutTokens                            int
	Seconds                                            float64
}

// Run processes every item of in that is not in out yet, with the given concurrency.
// Output lines are appended to out as they finish, so a run can be stopped and resumed.
func Run(ctx context.Context, c *Client, in, out string, concurrency int) (RunStats, error) {
	var st RunStats
	done := map[string]bool{}
	if f, err := os.Open(out); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var o Output
			if json.Unmarshal(sc.Bytes(), &o) == nil && o.Error == "" {
				done[o.Key] = true
			}
		}
		f.Close()
	}
	fin, err := os.Open(in)
	if err != nil {
		return st, err
	}
	defer fin.Close()
	fout, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return st, err
	}
	defer fout.Close()
	w := bufio.NewWriter(fout)
	var mu sync.Mutex
	write := func(o Output) {
		b, _ := json.Marshal(o)
		mu.Lock()
		w.Write(append(b, '\n'))
		if o.Error != "" {
			st.Errors++
		} else {
			st.Done++
			st.PromptTokens += o.PromptTokens
			st.OutTokens += o.OutTokens
		}
		if o.Retried {
			st.Retried++
		}
		if (st.Done+st.Errors)%500 == 0 {
			w.Flush()
			slog.Info("llm run", "done", st.Done, "errors", st.Errors, "in_tok", st.PromptTokens, "out_tok", st.OutTokens)
		}
		mu.Unlock()
	}
	prompts := map[string]bool{}
	jobs := make(chan Item)
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				system, _ := llm_prompts.Get(it.Prompt) // validated by the feeder
				write(runItem(ctx, c, it, system))
			}
		}()
	}
	sc := bufio.NewScanner(fin)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var feedErr error
	for sc.Scan() {
		var it Item
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			feedErr = fmt.Errorf("bad input line: %w", err)
			break
		}
		st.Items++
		if done[it.Key] {
			st.Skipped++
			continue
		}
		if !prompts[it.Prompt] {
			if _, err := llm_prompts.Get(it.Prompt); err != nil {
				feedErr = err
				break
			}
			prompts[it.Prompt] = true
		}
		select {
		case jobs <- it:
		case <-ctx.Done():
			feedErr = ctx.Err()
		}
		if feedErr != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()
	w.Flush()
	st.Seconds = time.Since(t0).Seconds()
	if feedErr == nil {
		feedErr = sc.Err()
	}
	return st, feedErr
}

// runItem calls the model; when the answer is not a JSON object it retries once with a
// reminder.
func runItem(ctx context.Context, c *Client, it Item, system string) Output {
	maxTok := it.MaxTokens
	if maxTok <= 0 {
		maxTok = 900
	}
	o, err := c.Chat(ctx, system, it.User, maxTok, nil)
	if err == nil {
		// a cut-off answer would be cut off again; the importer salvages it
		if _, ok := ExtractJSON(o.Content); !ok && o.FinishReason != "length" {
			o2, err2 := c.Chat(ctx, system, it.User, maxTok, []message{{"assistant", o.Content}, {"user", "Odpověď nebyla platný JSON objekt. Vrať pouze jeden platný JSON objekt podle zadání."}})
			if err2 == nil {
				o2.PromptTokens += o.PromptTokens
				o2.OutTokens += o.OutTokens
				o = o2
				o.Retried = true
			}
		}
	}
	o.Key = it.Key
	if err != nil {
		o.Error = err.Error()
	}
	return o
}

// Salvage repairs an answer cut off by max_tokens: it keeps every array element and
// top-level member completed before the cut and closes the open brackets. It returns
// false when nothing usable remains.
func Salvage(s string) (json.RawMessage, bool) {
	if i := strings.Index(s, "{"); i >= 0 {
		s = s[i:]
	} else {
		return nil, false
	}
	var stack []byte
	inStr, esc := false, false
	lastCut, lastStack := -1, []byte(nil)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			stack = append(stack, c)
		case '}', ']':
			if len(stack) == 0 {
				return nil, false
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return json.RawMessage(s[:i+1]), true
			}
			if stack[len(stack)-1] == '[' || len(stack) == 1 {
				lastCut, lastStack = i+1, append([]byte(nil), stack...)
			}
		case ',':
			// cut only between array elements or top-level members: no half objects
			if stack[len(stack)-1] == '[' || len(stack) == 1 {
				lastCut, lastStack = i, append([]byte(nil), stack...)
			}
		}
	}
	if lastCut < 0 {
		return nil, false
	}
	out := strings.TrimRight(s[:lastCut], " \n\t,")
	for i := len(lastStack) - 1; i >= 0; i-- {
		if lastStack[i] == '{' {
			out += "}"
		} else {
			out += "]"
		}
	}
	var obj map[string]any
	if json.Unmarshal([]byte(out), &obj) != nil {
		return nil, false
	}
	return json.RawMessage(out), true
}
