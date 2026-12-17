package serve

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestRemoveFolder(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	fixture(t, dir, "preview/guide/a.md", "# A")
	fixture(t, dir, "preview/app.js", "secret asset")
	fixture(t, dir, "preview-other/b.html", "other group")
	fixture(t, dir, "root.html", "root")
	t.Chdir(dir)
	inputs, err := collectFilteredInputs([]string{"."}, fileFilter{}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inputs.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	prefix, err := normalizeFolder("preview")
	if err != nil {
		t.Fatal(err)
	}
	withSlash, err := normalizeFolder("preview/")
	if err != nil || withSlash != prefix {
		t.Fatal("slash normalization failed")
	}
	if result := s.removeFolder(prefix); result.Removed != 1 {
		t.Fatalf("removed=%d", result.Removed)
	}
	verify := func(s *server) {
		t.Helper()
		for _, target := range []string{"/preview/guide/a.md", "/preview/app.js"} {
			if w := request(s, "GET", target); w.Code != 404 {
				t.Fatalf("removed subtree still accessible: %s %d", target, w.Code)
			}
		}
		for _, target := range []string{"/root.html", "/preview-other/b.html", "/"} {
			if w := request(s, "GET", target); w.Code != 200 {
				t.Fatalf("unrelated route removed: %s %d", target, w.Code)
			}
		}
		for _, p := range s.navigationPages() {
			if strings.HasPrefix(p.URL, "/preview/") {
				t.Fatal("removed group remains in navigation")
			}
		}
	}
	verify(s)
	if w := request(s, "GET", "/__serve/events?page=/preview/guide/a.md"); !strings.Contains(w.Body.String(), "event: removed") || strings.Contains(w.Body.String(), "event: revision") {
		t.Fatal("a removed page must return to the portal before receiving a reload event")
	}
	snapshot := s.snapshot()
	data, err := json.Marshal(restartState{Mounts: snapshot.Mounts, Pages: snapshot.Pages, Blocked: snapshot.Blocked})
	if err != nil {
		t.Fatal(err)
	}
	saved := fixture(t, t.TempDir(), "state.json", string(data))
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(saved); err != nil {
		t.Fatal(err)
	}
	verify(restored)
	if result := s.removeFolder(prefix); result.Removed != 0 {
		t.Fatal("second stop is not idempotent")
	}
	for _, entry := range inputs.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	if w := request(s, "GET", "/preview/guide/a.md"); w.Code != 200 {
		t.Fatal("re-registration did not reopen folder")
	}
	for _, invalid := range []string{"", "/", "../preview", "/__serve/", "foo?bar"} {
		if _, err := normalizeFolder(invalid); err == nil {
			t.Fatalf("invalid folder accepted: %q", invalid)
		}
	}
}

func TestRemoveRootByID(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	fixture(t, dir, "REPORT.md", "root report")
	fixture(t, dir, "prompt.md", "prompt")
	fixture(t, dir, "guide/keep.md", "keep")
	t.Chdir(dir)
	entries, err := collectFilteredInputs([]string{"."}, fileFilter{}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	groups := groupStatus(s.snapshot())
	var rootID string
	for _, g := range groups {
		if g.Prefix == "/" {
			rootID = g.ID
		}
	}
	if rootID == "" {
		t.Fatal("root has no ID")
	}
	// IDs depend on the public group identity and survive a daemon restart.
	snap := s.snapshot()
	state, err := json.Marshal(restartState{Mounts: snap.Mounts, Pages: snap.Pages, Blocked: snap.Blocked})
	if err != nil {
		t.Fatal(err)
	}
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(fixture(t, t.TempDir(), "restore.json", string(state))); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range groupStatus(restored.snapshot()) {
		if g.ID == rootID && g.Prefix == "/" {
			found = true
		}
	}
	if !found {
		t.Fatal("group ID changed on restart")
	}
	result, err := restored.removeGroup(rootID)
	if err != nil || result.Removed != 2 {
		t.Fatalf("remove root: %+v %v", result, err)
	}
	for _, target := range []string{"/REPORT.md", "/prompt.md"} {
		if w := request(restored, "GET", target); w.Code != 404 {
			t.Fatalf("root file still accessible: %s %d", target, w.Code)
		}
	}
	for _, target := range []string{"/", "/guide/keep.md"} {
		if w := request(restored, "GET", target); w.Code != 200 {
			t.Fatalf("other route removed: %s %d", target, w.Code)
		}
	}
	if _, err := restored.removeGroup("missing-id"); err == nil {
		t.Fatal("unknown ID accepted")
	}
}

func TestCloseFromSidebar(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	a := fixture(t, dir, "group/日本 語.html", "original")
	fixture(t, dir, "group/sub/b.md", "# B")
	fixture(t, dir, "group-other/c.html", "other")
	t.Chdir(dir)
	inputs, err := collectFilteredInputs([]string{"."}, fileFilter{}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inputs.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "http://localhost:8787"
	post := func(target, from, header string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", origin+"/__serve/close?page="+url.QueryEscape(target), nil)
		r.Header.Set("Origin", from)
		r.Header.Set("X-Serve-Close", header)
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
		}
	}
	const route = "/group/日本 語.html"
	post("/", origin, "1", 400)
	post("", origin, "1", 400)
	post("/group/", "https://example.org", "1", 403)
	post("/group/", origin, "", 403)
	post(route, origin, "1", 200)
	post(route, origin, "1", 404)
	if got := request(s, "GET", (&url.URL{Path: route}).EscapedPath()).Code; got != 404 {
		t.Fatal(got)
	}
	if got := request(s, "GET", "/group/sub/b.md").Code; got != 200 {
		t.Fatal(got)
	}
	post("/group/", origin, "1", 200)
	if got := request(s, "GET", "/group/sub/b.md").Code; got != 404 {
		t.Fatal(got)
	}
	if got := request(s, "GET", "/group-other/c.html").Code; got != 200 {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(a); err != nil || string(data) != "original" {
		t.Fatal(string(data), err)
	}
}
