package serve

import (
	"bytes"
	"compress/gzip"
	"net/http/httptest"
	"strings"
	"testing"
)

func gzipFixture(t *testing.T, text string) string {
	t.Helper()
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	if _, err := writer.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestGzipViewer(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	for _, tc := range []struct{ name, text, want string }{
		{"app.log.gz", "<script>", "&lt;script&gt;"},
		{"app.LOG.12.GZ", "エラー\n  詳細", "エラー\n  詳細"},
		{"notes.txt.gz", "<b>", "&lt;b&gt;"},
		{"data.json.gz", `{"n":1}`, "&#34;n&#34;: 1"},
		{"table.csv.gz", "x,y\n1,2", "<table>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := gzipFixture(t, tc.text)
			p := registerFile(t, s, fixture(t, dir, tc.name, raw))
			w := dataRequest(s, p.Route, "text/html")
			if w.Code != 200 || !strings.Contains(w.Body.String(), tc.want) || !strings.Contains(w.Body.String(), "GZIP · 読み取り専用") {
				t.Fatalf("unexpected preview %d, expected %q", w.Code, tc.want)
			}
			download := dataRequest(s, p.Route+"?raw=1", "text/html")
			if download.Body.String() != raw || download.Header().Get("Content-Type") != "application/gzip" {
				t.Error("gzip download changed")
			}
			edit := httptest.NewRecorder()
			s.editFile(edit, httptest.NewRequest("POST", "/", nil), p.Route, []byte("overwrite"))
			if edit.Code != 403 {
				t.Errorf("edit status %d", edit.Code)
			}
		})
	}
}

func TestGzipLimits(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	for i, raw := range []string{"bad header", gzipFixture(t, "test") + "invalid trailer"} {
		p := registerFile(t, s, fixture(t, t.TempDir(), "bad.log.gz", raw))
		if w := dataRequest(s, p.Route, "text/html"); w.Code != 422 {
			t.Errorf("bad gzip %d: %d", i, w.Code)
		}
	}
	// A malformed second member must not be reached beyond the preview limit.
	raw := gzipFixture(t, strings.Repeat("x", 2<<20)) + "bad member"
	p := registerFile(t, s, fixture(t, dir, "large.log.gz", raw))
	w := dataRequest(s, p.Route, "text/html")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "先頭部分") || strings.Contains(w.Body.String(), strings.Repeat("x", (1<<20)+1)) {
		t.Fatal("expected bounded gzip preview")
	}
}

func TestGzipFilter(t *testing.T) {
	filter, err := makeFileFilter("log", true, excludeOption{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.log", "app.log.gz", "app.LOG.1.GZ"} {
		if !previewFile(name) || !filter.Allows(name) {
			t.Errorf("missing %s", name)
		}
	}
	if filter.Allows("data.csv.gz") {
		t.Error("CSV included in log filter")
	}
	for _, name := range []string{"archive.tar.gz", "unknown.gz", "script.html.gz", "app.log.old.gz"} {
		if previewFile(name) {
			t.Errorf("unexpected support for %s", name)
		}
	}
}
