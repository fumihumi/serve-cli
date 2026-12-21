package serve

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func registerFile(t *testing.T, s *server, p string) page {
	t.Helper()
	result, err := s.register(registration{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func request(s *server, method, target string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = "localhost:8787"
	w := httptest.NewRecorder()
	s.serveHTTP(w, r)
	return w
}

func TestServingAndMounts(t *testing.T) {
	s := newServer(config{Port: 8787, Idle: time.Second})
	defer s.closeRoots()
	first, second := t.TempDir(), t.TempDir()
	a := registerFile(t, s, fixture(t, first, "a.html", `<!doctype html><html><head></head><body><script src="app.js"></script>first</body></html>`))
	fixture(t, first, "app.js", `window.works=true;`)
	b := registerFile(t, s, fixture(t, second, "a.html", "second"))
	if a.Route != "/a.html" || b.Route != "/2/a.html" {
		t.Fatalf("unexpected routes: %s %s", a.Route, b.Route)
	}
	again := registerFile(t, s, a.Path)
	if again.URL != a.URL || len(s.pages) != 2 {
		t.Fatal("duplicate registration")
	}
	for _, tt := range []struct{ path, body string }{{"/a.html", "first"}, {"/app.js", "window.works=true"}, {"/2/a.html", "second"}} {
		w := request(s, "GET", tt.path)
		if w.Code != 200 || !strings.Contains(w.Body.String(), tt.body) {
			t.Fatalf("%s: %d %s", tt.path, w.Code, w.Body)
		}
	}
	w := request(s, "GET", "/a.html")
	if !strings.Contains(w.Body.String(), "EventSource") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing reload or cache policy")
	}
	fixture(t, first, "a.html", "updated")
	if got := request(s, "GET", "/a.html").Body.String(); !strings.Contains(got, "updated") {
		t.Fatal("file was cached")
	}
	markdown := registerFile(t, s, fixture(t, first, "日本語 space.md", "# Hello\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n<script>window.markdown=true;</script>"))
	w = request(s, "GET", markdown.URL)
	for _, want := range []string{`<h1 id="hello">Hello</h1>`, "<table>", "window.markdown=true", "EventSource"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %q: %s", want, w.Body)
		}
	}
	if err := os.Remove(b.Path); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot().Pages[0].State; got != "読み込み不可" {
		t.Fatalf("missing file status: %s", got)
	}
}

func TestConfinement(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	registerFile(t, s, fixture(t, dir, "a.html", "ok"))
	outside := fixture(t, t.TempDir(), "outside.txt", "outside")
	if err := os.Symlink(outside, filepath.Join(dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/escape.txt", "/../outside.txt", "/%2e%2e/outside.txt", "/nested/", "/__serve/status"} {
		if got := request(s, "GET", target).Code; got != 404 {
			t.Fatalf("%s: %d", target, got)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://untrusted.example:8787/a.html", nil)
	s.serveHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("unexpected Host accepted")
	}
	if got := request(s, "POST", "/a.html").Code; got != 405 {
		t.Fatalf("POST: %d", got)
	}
}

func TestPortal(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	check := func() {
		t.Helper()
		w := request(s, "GET", "/")
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("portal response: %d %v", w.Code, w.Header())
		}
		for _, want := range []string{"data-serve-portal", "ページを選択してください", "__serve-sidebar", "EventSource"} {
			if !strings.Contains(w.Body.String(), want) {
				t.Fatalf("portal missing %q", want)
			}
		}
		if strings.Contains(w.Body.String(), "file-was-opened") || w.Header().Get("Location") != "" {
			t.Fatal("portal opened a registered file")
		}
	}
	check()
	dir := t.TempDir()
	p := registerFile(t, s, fixture(t, dir, "index.html", "file-was-opened"))
	check()
	if got := request(s, "GET", p.Route); !strings.Contains(got.Body.String(), "file-was-opened") {
		t.Fatal("index.html is no longer accessible by its URL")
	}
	if w := request(s, "HEAD", "/"); w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("portal HEAD: %d %s", w.Code, w.Body)
	}
	if len(s.snapshot().Pages) != 1 {
		t.Fatal("portal changed registered files")
	}
}

func TestNavigationPages(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	first, second := t.TempDir(), t.TempDir()
	registerFile(t, s, fixture(t, first, "日本語 space.html", "first"))
	registerFile(t, s, fixture(t, second, "日本語 space.html", "second"))
	w := request(s, "GET", "/__serve/pages")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("navigation response: %d %v", w.Code, w.Header())
	}
	var pages []navigationPage
	if err := json.Unmarshal(w.Body.Bytes(), &pages); err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].URL == pages[1].URL {
		t.Fatalf("same-name pages were lost: %+v", pages)
	}
	for _, p := range pages {
		if p.Name != "日本語 space.html" || strings.Contains(p.URL, " ") {
			t.Fatalf("invalid navigation entry: %+v", p)
		}
		if got := request(s, "GET", p.URL).Code; got != http.StatusOK {
			t.Fatalf("navigation link is not usable: %s %d", p.URL, got)
		}
	}
	if strings.Contains(w.Body.String(), first) || strings.Contains(w.Body.String(), second) {
		t.Fatal("navigation exposed local filesystem paths")
	}
}

func TestReloadAndTabTracking(t *testing.T) {
	s := newServer(config{Port: 8787, Idle: time.Second})
	defer s.closeRoots()
	p := registerFile(t, s, fixture(t, t.TempDir(), "日本語.md", "# Hello"))
	srv := httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/__serve/events?page="+url.QueryEscape((&url.URL{Path: p.Route}).EscapedPath()), nil)
	req.Host = "localhost:8787"
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	readEvent := func() string {
		t.Helper()
		var event strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			event.WriteString(line)
			if line == "\n" {
				return event.String()
			}
		}
	}
	if got := readEvent(); !strings.Contains(got, "data: "+s.epoch+":0") {
		t.Fatalf("initial: %s", got)
	}
	if got := s.snapshot().Pages[0].Tabs; got != 1 {
		t.Fatalf("tabs=%d", got)
	}
	registerFile(t, s, fixture(t, filepath.Dir(p.Path), "new.html", "new page"))
	if got := readEvent(); !strings.Contains(got, "event: pages") {
		t.Fatalf("missing registration notification: %s", got)
	}
	w := httptest.NewRecorder()
	s.controlHTTP(w, httptest.NewRequest("POST", "/reload", nil))
	if got := readEvent(); !strings.Contains(got, "data: "+s.epoch+":1") {
		t.Fatalf("reload: %s", got)
	}
	_ = res.Body.Close()
	deadline := time.Now().Add(time.Second)
	for {
		tabs := 0
		for _, p := range s.snapshot().Pages {
			tabs += p.Tabs
		}
		if tabs == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tab did not disconnect")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCopyFilePath(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	p := registerFile(t, s, fixture(t, t.TempDir(), "日本 語 #1.md", "# title"))
	const origin = "http://localhost:8787"
	for _, tc := range []struct {
		route, from, header string
		code                int
	}{
		{p.Route, origin, "1", 200},
		{p.Route, origin, "", 403},
		{p.Route, "https://example.org", "1", 403},
		{"/unknown.md", origin, "1", 404},
	} {
		r := httptest.NewRequest("POST", origin+"/__serve/path?page="+url.QueryEscape(tc.route), nil)
		r.Header.Set("Origin", tc.from)
		r.Header.Set("X-Serve-Copy", tc.header)
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		if w.Code != tc.code || tc.code == 200 && w.Body.String() != p.Path {
			t.Fatalf("copy path: %d %s", w.Code, w.Body.String())
		}
	}
}

func TestNotFoundPortal(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	for _, route := range []string{"/missing.md", "/missing/", "/missing"} {
		w := request(s, "GET", route)
		if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("%s: %d %v", route, w.Code, w.Header())
		}
		for _, want := range []string{"data-serve-portal", "404 — ページが見つかりません", `href="/"`, "__serve-sidebar"} {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("%s missing %q", route, want)
			}
		}
		if head := request(s, "HEAD", route); head.Code != 404 || head.Body.Len() != 0 {
			t.Errorf("unexpected HEAD response for %s", route)
		}
	}
	if w := request(s, "GET", "/__serve/unknown"); w.Code != 404 || strings.Contains(w.Body.String(), "data-serve-portal") {
		t.Error("unexpected internal 404")
	}
}
