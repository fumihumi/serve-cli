package serve

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestNamedFileUsesFilename(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	file := fixture(t, dir, "REPORT.html", "report-content-marker")
	fixture(t, dir, "app.js", "relative-asset")
	inputs, err := collectInputs([]string{file, "--as", "examples"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.register(inputs.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	if p.Route != "/examples/REPORT.html" || p.URL != "http://localhost:8787/examples/REPORT.html" {
		t.Fatalf("named file URL: %+v", p)
	}
	for _, target := range []string{"/examples/REPORT.html", "/examples/app.js"} {
		if w := request(s, "GET", target); w.Code != 200 {
			t.Fatalf("%s: %d", target, w.Code)
		}
	}
	toc := request(s, "GET", "/examples/")
	if toc.Code != 200 || !strings.Contains(toc.Body.String(), `href="/examples/REPORT.html"`) || strings.Contains(toc.Body.String(), "report-content-marker") {
		t.Fatal("named folder is not a table of contents")
	}
	if w := request(s, "GET", "/examples"); w.Code != 308 || w.Header().Get("Location") != "/examples/" {
		t.Fatal("folder without slash failed")
	}
	// Older CLI clients may still send Route=Prefix; the server canonicalizes it too.
	legacy, err := s.register(registration{Path: p.Path, Root: p.Root, Prefix: "/examples/", Route: "/examples/"})
	if err != nil || legacy.Route != p.Route {
		t.Fatalf("legacy registration: %+v %v", legacy, err)
	}
}
func TestRestartMigratesNamedFileURL(t *testing.T) {
	for _, withRoot := range []bool{false, true} {
		t.Run(fmt.Sprint(withRoot), func(t *testing.T) {
			dir := t.TempDir()
			file := fixture(t, dir, "REPORT 日本語.html", "legacy-file-content")
			old := page{Path: file, Route: "/examples/", URL: "http://localhost:8787/examples/"}
			if withRoot {
				old.Root = dir
				old.MountPrefix = "/examples/"
			}
			before := groupStatus(status{Port: 8787, Mounts: []savedMount{{Dir: dir, Prefix: "/examples/"}}, Pages: []page{old}})[0].ID
			state := restartState{Mounts: []savedMount{{Dir: dir, Prefix: "/examples/"}}, Pages: []page{old}}
			data, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			restored := newServer(config{Port: 8787})
			defer restored.closeRoots()
			if err := restored.restoreSession(fixture(t, t.TempDir(), "restore.json", string(data))); err != nil {
				t.Fatal(err)
			}
			pages := restored.snapshot().Pages
			if len(pages) != 1 || pages[0].Route != "/examples/REPORT 日本語.html" {
				t.Fatalf("legacy alias not migrated: %+v", pages)
			}
			parsed, err := url.Parse(pages[0].URL)
			if err != nil || parsed.Path != pages[0].Route || strings.Contains(pages[0].URL, " ") {
				t.Fatalf("migrated URL encoding: %s %v", pages[0].URL, err)
			}
			if groupStatus(restored.snapshot())[0].ID != before {
				t.Fatal("public group ID changed during URL migration")
			}
			if w := request(restored, "GET", pages[0].URL); w.Code != 200 || !strings.Contains(w.Body.String(), "legacy-file-content") {
				t.Fatal("migrated file cannot be opened")
			}
			if w := request(restored, "GET", "/examples/"); !strings.Contains(w.Body.String(), `data-serve-folder="/examples/"`) {
				t.Fatal("legacy folder URL is not a TOC")
			}
			snapshot := restored.snapshot()
			again := restartState{Mounts: snapshot.Mounts, Pages: snapshot.Pages}
			migrateNamedFiles(&again, 8787)
			if len(again.Pages) != 1 || again.Pages[0].Route != pages[0].Route {
				t.Fatal("URL migration is not idempotent")
			}
		})
	}
}
