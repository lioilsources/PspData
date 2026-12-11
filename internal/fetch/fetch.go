// Package fetch is a polite HTTP client for psp.cz and other public sources:
// fixed User-Agent, at most one request per second, single connection,
// retries with backoff, conditional GETs and a persisted byte budget.
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const UserAgent = "PspData/1.0 (+https://olin.now)"

// AudioCap limits audio downloads over the lifetime of budget.json (recon plan A3).
// The total recon cap no longer applies; each run is limited by Client.RunCap instead.
const AudioCap = 1 << 30

var ErrBudget = errors.New("download budget exceeded")
var ErrBackoff = errors.New("server asked to back off twice (429/503); stopping this part")

type Meta struct {
	URL         string              `json:"url"`
	Status      int                 `json:"status"`
	FetchedAt   time.Time           `json:"fetched_at"`
	Header      map[string][]string `json:"header"`
	Size        int64               `json:"size"`
	SHA256      string              `json:"sha256,omitempty"`
	NotModified bool                `json:"not_modified,omitempty"`
	ElapsedMS   int64               `json:"elapsed_ms"`
}

type budgetFile struct {
	Total int64            `json:"total_bytes"`
	ByCat map[string]int64 `json:"by_category"`
}

type Client struct {
	HC          *http.Client
	Interval    time.Duration
	BudgetPath  string
	mu          sync.Mutex
	last        time.Time
	backoffs    int
	budget      budgetFile
	BackoffWait time.Duration
	// RunCap limits bytes downloaded by this process (0 = no per-run limit).
	RunCap  int64
	runUsed int64
}

func New(budgetPath string) *Client {
	tr := &http.Transport{MaxConnsPerHost: 1, MaxIdleConnsPerHost: 1, Proxy: http.ProxyFromEnvironment}
	c := &Client{
		HC:          &http.Client{Transport: tr, Timeout: 10 * time.Minute},
		Interval:    time.Second,
		BudgetPath:  budgetPath,
		BackoffWait: 10 * time.Minute,
	}
	c.budget.ByCat = map[string]int64{}
	if b, err := os.ReadFile(budgetPath); err == nil {
		_ = json.Unmarshal(b, &c.budget)
		if c.budget.ByCat == nil {
			c.budget.ByCat = map[string]int64{}
		}
	}
	return c
}

func (c *Client) Budget() (int64, map[string]int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := map[string]int64{}
	for k, v := range c.budget.ByCat {
		m[k] = v
	}
	return c.budget.Total, m
}

func (c *Client) wait() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := time.Until(c.last.Add(c.Interval)); d > 0 {
		time.Sleep(d)
	}
	c.last = time.Now()
}

func (c *Client) account(cat string, n int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.budget.Total += n
	c.budget.ByCat[cat] += n
	c.runUsed += n
	if c.BudgetPath != "" {
		_ = os.MkdirAll(filepath.Dir(c.BudgetPath), 0o755)
		b, _ := json.MarshalIndent(c.budget, "", "  ")
		_ = os.WriteFile(c.BudgetPath, b, 0o644)
	}
	return nil
}

func (c *Client) checkBudget(cat string, expect int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.RunCap > 0 && c.runUsed+expect > c.RunCap {
		return fmt.Errorf("%w: per-run cap %d MB", ErrBudget, c.RunCap>>20)
	}
	if cat == "audio" && c.budget.ByCat["audio"]+expect > AudioCap {
		return ErrBudget
	}
	return nil
}

// do performs one request with retries (3 attempts) and 429/503 handling.
func (c *Client) do(method, url string, hdr http.Header) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		c.wait()
		req, err := http.NewRequest(method, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", UserAgent)
		for k, v := range hdr {
			req.Header[k] = v
		}
		resp, err := c.HC.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(5*(attempt+1)) * time.Second)
			continue
		}
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			resp.Body.Close()
			c.mu.Lock()
			c.backoffs++
			n := c.backoffs
			c.mu.Unlock()
			if n >= 2 {
				return nil, ErrBackoff
			}
			fmt.Fprintf(os.Stderr, "fetch: %d on %s, backing off %s\n", resp.StatusCode, url, c.BackoffWait)
			time.Sleep(c.BackoffWait)
			continue
		}
		if resp.StatusCode >= 500 {
			resp.Body.Close()
			lastErr = fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
			time.Sleep(time.Duration(10*(attempt+1)) * time.Second)
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}

// Head returns headers of a HEAD request (no body, no budget).
func (c *Client) Head(url string) (*Meta, error) {
	t0 := time.Now()
	resp, err := c.do("HEAD", url, nil)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	return &Meta{URL: url, Status: resp.StatusCode, FetchedAt: time.Now().UTC(), Header: resp.Header,
		Size: resp.ContentLength, ElapsedMS: time.Since(t0).Milliseconds()}, nil
}

// Get downloads url into dst (plus dst.headers.json). If dst already exists and the
// stored headers carry ETag/Last-Modified, a conditional GET is sent.
// cat is a budget category ("pages", "zip", "audio", ...). expect is a size hint (0 = unknown).
func (c *Client) Get(url, dst, cat string, expect int64) (*Meta, error) {
	if err := c.checkBudget(cat, expect); err != nil {
		return nil, err
	}
	hdr := http.Header{}
	metaPath := dst + ".headers.json"
	if _, err := os.Stat(dst); err == nil {
		if old, err := ReadMeta(metaPath); err == nil {
			if v := first(old.Header, "Etag"); v != "" {
				hdr.Set("If-None-Match", v)
			}
			if v := first(old.Header, "Last-Modified"); v != "" {
				hdr.Set("If-Modified-Since", v)
			}
		}
	}
	t0 := time.Now()
	resp, err := c.do("GET", url, hdr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	m := &Meta{URL: url, Status: resp.StatusCode, FetchedAt: time.Now().UTC(), Header: resp.Header}
	if resp.StatusCode == http.StatusNotModified {
		old, _ := ReadMeta(metaPath)
		m.NotModified = true
		if old != nil {
			m.Size, m.SHA256 = old.Size, old.SHA256
		}
		m.ElapsedMS = time.Since(t0).Milliseconds()
		return m, nil
	}
	if resp.ContentLength > 0 {
		if err := c.checkBudget(cat, resp.ContentLength); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), resp.Body)
	f.Close()
	c.account(cat, n)
	if err != nil {
		os.Remove(tmp)
		return nil, err
	}
	m.Size = n
	m.SHA256 = hex.EncodeToString(h.Sum(nil))
	m.ElapsedMS = time.Since(t0).Milliseconds()
	if resp.StatusCode != 200 {
		// keep error bodies under a distinct name, never as dst
		os.Rename(tmp, dst+fmt.Sprintf(".http%d", resp.StatusCode))
	} else if err := os.Rename(tmp, dst); err != nil {
		return nil, err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = os.WriteFile(metaPath, b, 0o644)
	return m, nil
}

func ReadMeta(p string) (*Meta, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var m Meta
	return &m, json.Unmarshal(b, &m)
}

func first(h map[string][]string, k string) string {
	for kk, v := range h {
		if strings.EqualFold(kk, k) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

// Header returns the first value of header k (case-insensitive).
func (m *Meta) H(k string) string { return first(m.Header, k) }

// Open performs a polite GET (UA, rate limit, retries) and returns the live response;
// the caller must close the body and report consumed bytes with Account.
func (c *Client) Open(url string, hdr http.Header, cat string) (*http.Response, error) {
	if err := c.checkBudget(cat, 0); err != nil {
		return nil, err
	}
	return c.do("GET", url, hdr)
}

// Account adds n downloaded bytes to the budget category and checks the caps.
func (c *Client) Account(cat string, n int64) error {
	c.account(cat, n)
	return c.checkBudget(cat, 0)
}
