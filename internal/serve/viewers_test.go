package serve

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func dataRequest(s *server, target, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	r.Host = "localhost:8787"
	if accept != "" {
		r.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	s.serveHTTP(w, r)
	return w
}
func TestDataViewers(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	raw := `{"name":"<script>alert(1)</script>","big":9007199254740993,"items":[1,2]}`
	jsonFile := fixture(t, dir, "data.json", raw)
	csvFile := fixture(t, dir, "table.csv", "\ufeffname,note\r\n日本語,\"line 1\nline 2\"\r\ncomma,\"a,b\"\r\n")
	for _, file := range []string{jsonFile, csvFile} {
		if _, err := s.register(registration{Path: file}); err != nil {
			t.Fatal(err)
		}
	}
	viewer := dataRequest(s, "/data.json", "text/html")
	if viewer.Code != 200 || viewer.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("JSON viewer: %d %v", viewer.Code, viewer.Header())
	}
	for _, want := range []string{"data-serve-viewer", `&#34;big&#34;: 9007199254740993`, "&lt;script&gt;alert(1)&lt;/script&gt;", "raw=1", "EventSource"} {
		if !strings.Contains(viewer.Body.String(), want) {
			t.Fatalf("JSON viewer missing %q", want)
		}
	}
	for _, tt := range []struct{ url, accept string }{{"/data.json", "application/json"}, {"/data.json", "*/*"}, {"/data.json?raw=1", "text/html"}} {
		w := dataRequest(s, tt.url, tt.accept)
		if w.Body.String() != raw || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("raw JSON changed: %s %v", w.Body, w.Header())
		}
	}
	csvViewer := dataRequest(s, "/table.csv", "text/html")
	for _, want := range []string{"<table>", "日本語", "line 1\nline 2", "a,b", "2 行 × 2 列"} {
		if !strings.Contains(csvViewer.Body.String(), want) {
			t.Fatalf("CSV missing %q: %s", want, csvViewer.Body)
		}
	}
	original := dataRequest(s, "/table.csv?raw=1", "text/html")
	if !strings.HasPrefix(original.Body.String(), "\ufeffname,note\r\n") || strings.Contains(original.Body.String(), "<table>") {
		t.Fatal("raw CSV changed")
	}
	forced := dataRequest(s, "/data.json?view=1", "*/*")
	if !strings.Contains(forced.Body.String(), "data-serve-viewer") {
		t.Fatal("explicit viewer failed")
	}
}
func TestLargeJSONViewer(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	p := fixture(t, t.TempDir(), "large.json", `{"data":"`+strings.Repeat("x", 2<<20)+`"}`)
	registerFile(t, s, p)
	w := dataRequest(s, "/large.json", "text/html")
	if w.Body.Len() > (256<<10)+len(clientScript)+20000 || !strings.Contains(w.Body.String(), "先頭部分") {
		t.Fatalf("large JSON not bounded: %d", w.Body.Len())
	}
}

func TestPlainTextViewer(t *testing.T) {
	for _, name := range []string{"notes.TXT", "app.log", "server.LOG"} {
		t.Run(name, func(t *testing.T) { testPlainTextViewer(t, name) })
	}
}
func testPlainTextViewer(t *testing.T, name string) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	raw := "日本語\n  # heading\n\t<script>alert(1)</script>&"
	p := registerFile(t, s, fixture(t, t.TempDir(), name, raw))
	viewer := dataRequest(s, p.Route, "text/html")
	for _, want := range []string{"data-serve-viewer", "__serve-sidebar", "日本語\n  # heading\n\t&lt;script&gt;alert(1)&lt;/script&gt;&amp;", "raw=1"} {
		if !strings.Contains(viewer.Body.String(), want) {
			t.Errorf("plain text preview missing %q", want)
		}
	}
	for _, r := range []*httptest.ResponseRecorder{dataRequest(s, p.Route, "*/*"), dataRequest(s, p.Route+"?raw=1", "text/html")} {
		if r.Code != 200 || r.Header().Get("Content-Type") != "text/plain; charset=utf-8" || r.Body.String() != raw {
			t.Error("raw text changed")
		}
	}
}
