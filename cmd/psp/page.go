package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"pspdata/internal/htmlx"
)

func init() {
	register("robots", "fetch robots.txt of psp.cz → recon/robots.json", runRobots)
	register("page", "page <url> [--follow]: save raw, utf8, md, headers; --follow fetches same-host description pages one level deep", runPage)
}

type robotsRule struct {
	Agent string `json:"agent"`
	Kind  string `json:"kind"`
	Path  string `json:"path"`
}

func runRobots(args []string) error {
	dst := P("raw", "pages", "robots.txt")
	m, err := client.Get("https://www.psp.cz/robots.txt", dst, "pages", 0)
	if err != nil {
		return err
	}
	out := map[string]any{"url": m.URL, "status": m.Status, "fetched_at": m.FetchedAt, "last_modified": m.H("Last-Modified")}
	if m.Status == 404 {
		out["verdict"] = "404 → no restrictions (A3)"
		return writeJSON(P("recon", "robots.json"), out)
	}
	b, _ := os.ReadFile(dst)
	out["content"] = string(b)
	var rules []robotsRule
	agent := ""
	crawlDelay := ""
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			agent = v
		case "disallow", "allow":
			rules = append(rules, robotsRule{agent, k, v})
		case "crawl-delay":
			crawlDelay = v
		}
	}
	out["rules"] = rules
	out["crawl_delay"] = crawlDelay
	needed := []string{"/sqw/hp.sqw?k=1300", "/eknih/cdrom/opendata/poslanci.zip", "/eknih/2021ps/stenprot/001schuz/s001001.htm",
		"/eknih/2021ps/audio/2022/01/05/index.htm", "/eknih/2021ps/audio/2022/01/05/2022010509080922.mp3",
		"/sqw/text/tiskt.sqw?O=9&CT=1", "/sqw/text/orig2.sqw?idd=1", "/doc/", "/sqw/historie.sqw?o=9&t=1", "/sqw/hlasy.sqw?g=1"}
	verdict := map[string]string{}
	for _, p := range needed {
		verdict[p] = "allowed"
		for _, r := range rules {
			if (r.Agent == "*" || strings.Contains(strings.ToLower(r.Agent), "pspdata")) && r.Kind == "disallow" && r.Path != "" && robotsMatch(r.Path, p) {
				verdict[p] = "DISALLOWED by " + r.Path
			}
		}
	}
	out["needed_paths"] = verdict
	return writeJSON(P("recon", "robots.json"), out)
}

// robotsMatch implements the Google robots.txt pattern syntax (* wildcard, $ anchor).
func robotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	pattern = strings.TrimSuffix(pattern, "$")
	re := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*")
	if anchored {
		re += "$"
	}
	return regexp.MustCompile(re).MatchString(path)
}

// pageName maps a URL to a stable file stem.
func pageName(u string) string {
	pu, _ := url.Parse(u)
	s := pu.Host + pu.Path
	if pu.RawQuery != "" {
		s += "_" + pu.RawQuery
	}
	s = regexp.MustCompile(`[^A-Za-z0-9._=-]+`).ReplaceAllString(s, "_")
	if len(s) > 120 {
		h := sha1.Sum([]byte(u))
		s = s[:100] + "_" + hex.EncodeToString(h[:4])
	}
	return s
}

type savedPage struct {
	URL     string `json:"url"`
	Stem    string `json:"stem"`
	Status  int    `json:"status"`
	Charset string `json:"charset"`
	Title   string `json:"title"`
}

// savePage fetches a page and writes raw bytes, .utf8.html, .md and .headers.json.
func savePage(u, dir string) (*savedPage, []byte, error) {
	stem := pageName(u)
	raw := filepath.Join(dir, stem+".html")
	m, err := client.Get(u, raw, "pages", 0)
	if err != nil {
		return nil, nil, err
	}
	if m.Status != 200 && !m.NotModified {
		return &savedPage{URL: u, Stem: stem, Status: m.Status}, nil, nil
	}
	b, err := os.ReadFile(raw)
	if err != nil {
		return nil, nil, err
	}
	ct := m.H("Content-Type")
	if m.NotModified {
		if old, err := readMetaCT(raw); err == nil {
			ct = old
		}
	}
	u8, cs, err := htmlx.ToUTF8(b, ct)
	if err != nil {
		return nil, nil, err
	}
	os.WriteFile(filepath.Join(dir, stem+".utf8.html"), u8, 0o644)
	doc, err := htmlx.Parse(u8)
	if err != nil {
		return nil, nil, err
	}
	os.WriteFile(filepath.Join(dir, stem+".md"), []byte(htmlx.Markdown(doc, u)), 0o644)
	title := ""
	if ts := htmlx.Find(doc, "title"); len(ts) > 0 {
		title = htmlx.Text(ts[0])
	}
	return &savedPage{URL: u, Stem: stem, Status: 200, Charset: cs, Title: title}, u8, nil
}

func readMetaCT(raw string) (string, error) {
	var m struct {
		Header map[string][]string `json:"header"`
	}
	if err := readJSON(raw+".headers.json", &m); err != nil {
		return "", err
	}
	for k, v := range m.Header {
		if strings.EqualFold(k, "content-type") && len(v) > 0 {
			return v[0], nil
		}
	}
	return "", fmt.Errorf("no content-type")
}

func runPage(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("page <url> [--follow]")
	}
	u := args[0]
	follow := len(args) > 1 && args[1] == "--follow"
	dir := P("raw", "pages")
	sp, u8, err := savePage(u, dir)
	if err != nil {
		return err
	}
	fmt.Printf("%s → %s (%s, %q)\n", u, sp.Stem, sp.Charset, sp.Title)
	if !follow || u8 == nil {
		return nil
	}
	doc, _ := htmlx.Parse(u8)
	base, _ := url.Parse(u)
	seen := map[string]bool{u: true}
	var pages []*savedPage
	pages = append(pages, sp)
	for _, l := range htmlx.Links(doc, u) {
		lu, err := url.Parse(l.Abs)
		if err != nil || lu.Host != base.Host {
			continue
		}
		lu.Fragment = ""
		s := lu.String()
		// follow only description pages (HTML), not data archives or media
		low := strings.ToLower(lu.Path)
		if seen[s] || strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".mp3") || strings.HasSuffix(low, ".pdf") || strings.HasSuffix(low, ".unl") {
			continue
		}
		if !isDescriptionLink(s) {
			continue
		}
		seen[s] = true
		p, _, err := savePage(s, dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warn:", s, err)
			continue
		}
		fmt.Printf("  %s → %s (%d)\n", s, p.Stem, p.Status)
		pages = append(pages, p)
	}
	return writeJSON(P("recon", "pages.json"), pages)
}

// isDescriptionLink selects links from the open-data page that point to structure descriptions.
// psp.cz open-data descriptions live under /sqw/hp.sqw?k=13xx.
func isDescriptionLink(s string) bool {
	return regexp.MustCompile(`hp\.sqw\?k=13\d\d`).MatchString(s)
}

func init() {
	register("get", "get <url> <dst relative to data dir> [category]: single polite download", func(args []string) error {
		if len(args) < 2 {
			return fmt.Errorf("get <url> <dst> [category]")
		}
		cat := "misc"
		if len(args) > 2 {
			cat = args[2]
		}
		m, err := client.Get(args[0], P(args[1]), cat, 0)
		if err != nil {
			return err
		}
		fmt.Println(m.Status, m.Size, m.H("Last-Modified"))
		return nil
	})
}
