//go:build darwin || linux

package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRenameUpdatesPublicationAndFolderWatch(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	root := filepath.Join(t.TempDir(), "source")
	parent := fixture(t, root, "sub/parent.md", "# Parent")
	child := fixture(t, root, "child.md", "# Child")
	fixture(t, root, "sub/stopped.md", "# Stopped")
	if _, err := s.register(registration{Path: root, Root: root, Prefix: "/docs/", Directory: &fileFilter{}}); err != nil {
		t.Fatal(err)
	}
	s.syncDirectories(nil)
	s.removeRoute("/docs/sub/stopped.md")
	publishedChild := s.pages["/docs/child.md"]
	publishedChild.ParentRoute = "/docs/sub/parent.md"
	s.pages[publishedChild.Route] = publishedChild

	renamed := func(route, name string, code int, trusted bool) {
		t.Helper()
		query := url.Values{"page": {route}, "name": {name}}
		r := httptest.NewRequest(http.MethodPost, "/__serve/rename?"+query.Encode(), nil)
		r.Host = "localhost:8787"
		if trusted {
			r.Header.Set("Origin", "http://"+r.Host)
		}
		r.Header.Set("X-Serve-Rename", "1")
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		if w.Code != code {
			t.Fatalf("rename %s to %q: got %d, want %d (%s)", route, name, w.Code, code, w.Body)
		}
	}
	renamed("/docs/sub/parent.md", "新しい.md", http.StatusForbidden, false)
	renamed("/docs/sub/parent.md", "../child.md", http.StatusBadRequest, true)
	renamed("/docs/sub/parent.md", "stopped.md", http.StatusConflict, true)
	if _, err := os.Stat(parent); err != nil {
		t.Fatal(err)
	}
	renamed("/docs/sub/parent.md", "新しい.md", http.StatusOK, true)
	if p := s.pages[publishedChild.Route]; p.ParentRoute != "/docs/sub/新しい.md" || p.Path != child {
		t.Fatalf("linked child was not retained: %+v", p)
	}

	renamed("/docs/sub/", "archive", http.StatusOK, true)
	renamed("/docs/", "renamed", http.StatusOK, true)
	movedRoot := filepath.Join(filepath.Dir(root), "renamed")
	fixture(t, movedRoot, "archive/new.md", "# New")
	s.syncDirectories(nil)
	s.pruneMissing()
	got := make([]string, 0, len(s.pages))
	for route := range s.pages {
		got = append(got, route)
	}
	slices.Sort(got)
	want := []string{"/renamed/archive/new.md", "/renamed/archive/新しい.md", "/renamed/child.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("published routes after rename and scan: %v, want %v", got, want)
	}
	if p := s.pages["/renamed/child.md"]; p.ParentRoute != "/renamed/archive/新しい.md" || p.Path != filepath.Join(movedRoot, "child.md") {
		t.Fatalf("linked child after folder rename: %+v", p)
	}
	for _, route := range want {
		if status := request(s, http.MethodGet, (&url.URL{Path: route}).EscapedPath()).Code; status != http.StatusOK {
			t.Fatalf("GET %s after rename: %d", route, status)
		}
	}
}

func TestEditorRenamePreservesVersionCheck(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	s.editorHost = "127.0.0.1:54321"
	origin := "http://" + s.editorHost
	const before, after = "/old.md", "/new.md"
	p := registerFile(t, s, fixture(t, t.TempDir(), "old.md", "# Original"))
	post := func(action, route, body, originHeader, version string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, origin+"/"+action+"?page="+url.QueryEscape(route), strings.NewReader(body))
		r.Header.Set("Origin", originHeader)
		r.Header.Set("X-Serve-Editor", "1")
		r.Header.Set("If-Match", version)
		w := httptest.NewRecorder()
		s.editHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d (%s)", action, route, w.Code, want, w.Body)
		}
		return w
	}

	version := sourceVersion(p.Path, []byte("# Original"))
	post("rename", before, "new.md", "http://localhost:8787", version, http.StatusForbidden)
	post("rename", before, "new.md", origin, "", http.StatusConflict)
	fixture(t, filepath.Dir(p.Path), "old.md", "# External edit")
	post("rename", before, "new.md", origin, version, http.StatusConflict)
	version = sourceVersion(p.Path, []byte("# External edit"))
	w := post("rename", before, "new.md", origin, version, http.StatusOK)
	var renamed renameResult
	if err := json.NewDecoder(w.Body).Decode(&renamed); err != nil || renamed.URL != after || renamed.Version == "" {
		t.Fatalf("rename response: %+v (%v)", renamed, err)
	}
	post("save", after, "# Editor draft", origin, renamed.Version, http.StatusOK)
	nextPath := filepath.Join(filepath.Dir(p.Path), "new.md")
	if got, err := os.ReadFile(nextPath); err != nil || string(got) != "# Editor draft" {
		t.Fatalf("renamed file: %q (%v)", got, err)
	}
	if _, err := os.Stat(p.Path); !os.IsNotExist(err) {
		t.Fatalf("old name remains: %v", err)
	}
}
