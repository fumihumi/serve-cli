//go:build darwin || linux

package serve

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestSidebarMove(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	root := t.TempDir()
	other := t.TempDir()
	s.sessionDir = t.TempDir()
	fixture(t, root, "a/sub/notes.md", "notes")
	fixture(t, root, "a/sub/hidden.bin", "hidden")
	fixture(t, root, "b/other.md", "other")
	fixture(t, root, "b/notes.md", "existing")
	fixture(t, root, "draft #1.md", "draft")
	fixture(t, root, "private/unlisted.bin", "private")
	for prefix, dir := range map[string]string{"/docs/": root, "/other/": other} {
		if _, err := s.register(registration{Path: dir, Root: dir, Prefix: prefix, Directory: &fileFilter{}}); err != nil {
			t.Fatal(err)
		}
	}
	s.syncDirectories(nil)
	move := func(from, to string, status int) {
		t.Helper()
		q := url.Values{"page": {from}, "directory": {to}}
		r := httptest.NewRequest("POST", "/__serve/move?"+q.Encode(), nil)
		r.Host = "localhost:8787"
		r.Header.Set("X-Serve-Move", "1")
		if status != 403 {
			r.Header.Set("Origin", "http://"+r.Host)
		}
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s -> %s: %d, want %d: %s", from, to, w.Code, status, w.Body)
		}
	}
	move("/docs/a/", "/docs/b/", 403)
	move("/docs/a/", "/docs/../", 400)
	move("/docs/a/", "/docs/a/sub/", 409)
	move("/docs/a/", "/docs/private/", 409)
	move("/docs/a/", "/missing/", 409)
	move("/docs/", "/docs/b/", 409)
	move("/docs/a/sub/notes.md", "/docs/b/", 409)
	if data, err := os.ReadFile(filepath.Join(root, "b/notes.md")); err != nil || string(data) != "existing" {
		t.Fatal("destination overwritten")
	}
	move("/docs/draft #1.md", "/docs/b/", 200)
	move("/docs/a/", "/docs/b/", 200)
	fixture(t, root, "b/a/sub/new.md", "new")
	s.syncDirectories(nil)
	for _, name := range []string{"b/draft #1.md", "b/a/sub/notes.md", "b/a/sub/new.md"} {
		if p := s.pages["/docs/"+name]; p.Path != filepath.Join(root, name) {
			t.Errorf("wrong publication: %s -> %s", name, p.Path)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "b/a/sub/hidden.bin")); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.pages["/docs/a/sub/notes.md"]; ok {
		t.Fatal("old route remains")
	}
	move("/docs/b/a/", "/docs/", 200)
	move("/docs/b/draft #1.md", "/docs/", 200)
	// A directory-specific watch must move, while its parent remains watched.
	if _, err := s.register(registration{Path: filepath.Join(root, "a/sub"), Root: root, Prefix: "/docs/", Directory: &fileFilter{Patterns: []string{"*.md"}}}); err != nil {
		t.Fatal(err)
	}
	fixture(t, other, "draft #1.md", "collision")
	move("/docs/draft #1.md", "/other/", 409)
	if err := os.Remove(filepath.Join(other, "draft #1.md")); err != nil {
		t.Fatal(err)
	}
	move("/docs/draft #1.md", "/other/", 200)
	move("/docs/a/", "/other/", 200)
	s.syncDirectories(nil)
	if _, ok := s.mountForRouteLocked("/docs/").Directories["a/sub"]; ok {
		t.Fatal("stale source watch")
	}
	if f := s.mountForRouteLocked("/other/").Directories["a/sub"]; f == nil || len(f.Patterns) != 1 || f.Patterns[0] != "*.md" {
		t.Fatal("watch filter lost")
	}
	for _, name := range []string{"draft #1.md", "a/sub/notes.md"} {
		p := s.pages["/other/"+name]
		if p.Root != other || p.MountPrefix != "/other/" || p.Path != filepath.Join(other, name) {
			t.Fatalf("wrong destination: %+v", p)
		}
		if _, ok := s.pages["/docs/"+name]; ok {
			t.Fatal("old registration remains")
		}
	}
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(filepath.Join(s.sessionDir, "session.json")); err != nil {
		t.Fatal(err)
	}
	fixture(t, other, "a/sub/after.md", "after")
	fixture(t, root, "still-watched.md", "after")
	restored.syncDirectories(nil)
	for _, route := range []string{"/other/a/sub/after.md", "/docs/still-watched.md", "/other/a/sub/notes.md"} {
		if w := request(restored, "GET", route); w.Code != 200 {
			t.Fatalf("restore %s: %d", route, w.Code)
		}
	}
	move("/other/draft #1.md", "/docs/", 200)
	if err := os.Rename(filepath.Join(root, "b"), filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("private", filepath.Join(root, "b")); err != nil {
		t.Fatal(err)
	}
	move("/docs/draft #1.md", "/docs/b/", 409)
}

func TestMoveIntoUnwatchedMount(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	source, dest := t.TempDir(), t.TempDir()
	fixture(t, source, "notes/first.md", "first")
	for _, r := range []registration{
		{Path: source, Root: source, Prefix: "/src/", Directory: &fileFilter{Include: map[string]bool{"md": true}}},
		{Path: fixture(t, dest, "file.txt", "anchor"), Root: dest, Prefix: "/dest/"},
	} {
		if _, err := s.register(r); err != nil {
			t.Fatal(err)
		}
	}
	s.syncDirectories(nil)
	if _, err := s.renameItem("/src/notes/", "notes", true, nil, "/dest/"); err != nil {
		t.Fatal(err)
	}
	fixture(t, dest, "notes/second.md", "second")
	fixture(t, dest, "notes/hidden.txt", "hidden")
	fixture(t, dest, "outside.md", "outside")
	s.syncDirectories(nil)
	if _, ok := s.pages["/dest/notes/second.md"]; !ok {
		t.Fatal("inherited watch lost")
	}
	for _, r := range []string{"/dest/notes/hidden.txt", "/dest/outside.md"} {
		if _, ok := s.pages[r]; ok {
			t.Fatalf("unintended publication %s", r)
		}
	}
}

func TestMoveDestinationFilter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter fileFilter
	}{
		{"ignore", fileFilter{Exclude: map[string]bool{"md": true}}},
		{"only", fileFilter{Include: map[string]bool{"html": true}}},
		{"glob", fileFilter{Patterns: []string{"*.html"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(config{Port: 8787})
			defer s.closeRoots()
			source, dest := t.TempDir(), t.TempDir()
			s.sessionDir = t.TempDir()
			fixture(t, source, "README.md", "keep on disk")
			fixture(t, source, "index.html", "index")
			fixture(t, source, "group/notes.md", "notes")
			fixture(t, source, "group/index.html", "nested")
			for _, r := range []registration{
				{Path: source, Root: source, Prefix: "/src/", Directory: &fileFilter{}},
				{Path: filepath.Join(source, "group"), Root: source, Prefix: "/src/", Directory: &fileFilter{}},
				{Path: dest, Root: dest, Prefix: "/archive/", Directory: &tc.filter},
			} {
				if _, err := s.register(r); err != nil {
					t.Fatal(err)
				}
			}
			s.syncDirectories(nil)
			preview := httptest.NewRequest("POST", "/__serve/move-preview?page=/src/README.md&directory=/archive/", nil)
			preview.Host = "localhost:8787"
			preview.Header.Set("Origin", "http://"+preview.Host)
			preview.Header.Set("X-Serve-Move", "1")
			w := httptest.NewRecorder()
			s.serveHTTP(w, preview)
			if w.Code != 200 || w.Body.String() != "{\"Unpublished\":1}\n" {
				t.Fatalf("preview: %d %s", w.Code, w.Body)
			}
			sub := &subscriber{route: "/src/README.md", removed: make(chan struct{}, 1)}
			s.clients[sub] = true
			for _, name := range []string{"README.md", "index.html"} {
				result, err := s.renameItem("/src/"+name, name, false, nil, "/archive/")
				if err != nil || (len(result.Unpublished) > 0) != (name == "README.md") {
					t.Fatalf("move %s: %+v %v", name, result, err)
				}
			}
			if sub.redirect != "/" || !sub.revoked {
				t.Fatal("excluded file tab was not redirected to portal")
			}
			if tc.name != "glob" {
				result, err := s.renameItem("/src/group/", "group", true, nil, "/archive/")
				if err != nil || len(result.Unpublished) != 1 {
					t.Fatalf("mixed folder: %+v %v", result, err)
				}
				fixture(t, dest, "group/future.md", "ignored")
			}
			s.syncDirectories(nil)
			restored := newServer(config{Port: 8787})
			defer restored.closeRoots()
			if err := restored.restoreSession(filepath.Join(s.sessionDir, "session.json")); err != nil {
				t.Fatal(err)
			}
			restored.syncDirectories(nil)
			for _, server := range []*server{s, restored} {
				for _, route := range []string{"/src/README.md", "/archive/README.md", "/archive/group/notes.md", "/archive/group/future.md"} {
					if request(server, "GET", route).Code != 404 {
						t.Errorf("unexpected publication %s", route)
					}
				}
				if request(server, "GET", "/archive/index.html").Code != 200 {
					t.Fatal("allowed file unpublished")
				}
				if tc.name != "glob" && request(server, "GET", "/archive/group/index.html").Code != 200 {
					t.Fatal("allowed nested file unpublished")
				}
			}
			if data, err := os.ReadFile(filepath.Join(dest, "README.md")); err != nil || string(data) != "keep on disk" {
				t.Fatal("excluded file missing on disk")
			}
		})
	}
}
