package serve

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDirectoryDiscoveryPreservesScopeAndFilter(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "todos")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	manual := fixture(t, dir, "manual.html", "manual")
	filter := fileFilter{Include: map[string]bool{"md": true}}
	inputs, err := collectFilteredInputs([]string{manual, source, "--as=docs"}, filter, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inputs.Directories {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	file := fixture(t, dir, "todos/sub/a.md", "first")
	fixture(t, dir, "todos/excluded.html", "excluded")
	fixture(t, dir, "outside.md", "outside")
	s.syncDirectories(nil)
	const route = "/docs/todos/sub/a.md"
	if pages := s.navigationPages(); len(pages) != 1 || pages[0].URL != route {
		t.Fatalf("unexpected pages: %+v", pages)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	s.syncDirectories(nil)
	if pages := s.navigationPages(); len(pages) != 0 {
		t.Fatalf("deleted file remains: %+v", pages)
	}

	snapshot := s.snapshot()
	data, err := json.Marshal(restartState{Mounts: snapshot.Mounts, Pages: snapshot.Pages, Blocked: snapshot.Blocked})
	if err != nil {
		t.Fatal(err)
	}
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(fixture(t, t.TempDir(), "restore.json", string(data))); err != nil {
		t.Fatal(err)
	}
	fixture(t, dir, "todos/sub/a.md", "second")
	restored.syncDirectories(nil)
	if pages := restored.navigationPages(); len(pages) != 1 || pages[0].URL != route {
		t.Fatalf("recreated file not discovered after restart: %+v", pages)
	}
	restored.removeRoute(route)
	restored.syncDirectories(nil)
	if pages := restored.navigationPages(); len(pages) != 0 {
		t.Fatalf("explicitly stopped file was republished: %+v", pages)
	}
	original := filepath.Join(dir, "todos", "sub", "a.md")
	fixture(t, dir, "todos/sub/a.md", "edited in place")
	restored.syncDirectories(nil)
	if pages := restored.navigationPages(); len(pages) != 0 {
		t.Fatalf("editing the stopped file republished it: %+v", pages)
	}
	snapshot = restored.snapshot()
	data, err = json.Marshal(restartState{Mounts: snapshot.Mounts, Pages: snapshot.Pages, Blocked: snapshot.Blocked, BlockedFiles: snapshot.BlockedFiles})
	if err != nil {
		t.Fatal(err)
	}
	restarted := newServer(config{Port: 8787})
	defer restarted.closeRoots()
	if err := restarted.restoreSession(fixture(t, t.TempDir(), "restore.json", string(data))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, original+".old"); err != nil {
		t.Fatal(err)
	}
	fixture(t, dir, "todos/sub/a.md", "replacement")
	restarted.syncDirectories(nil)
	if pages := restarted.navigationPages(); len(pages) != 1 || pages[0].URL != route {
		t.Fatalf("replacement file was not discovered after restart: %+v", pages)
	}
	restored.removeFolder("/docs/")
	fixture(t, dir, "todos/new.md", "new")
	restored.syncDirectories(nil)
	if snapshot := restored.snapshot(); len(snapshot.Pages) != 0 || len(snapshot.Mounts) != 0 {
		t.Fatalf("stopped directory is still published: %+v", snapshot)
	}
}

func TestDirectoryWatcherTracksMovedAndRecreatedDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "old/first.md", "first")
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	if _, err := s.register(registration{Path: root, Root: root, Prefix: "/docs/", Directory: &fileFilter{}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.watchDirectories()
	}()
	defer func() {
		s.shutdown()
		<-done
	}()
	waitRoutes := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var routes []string
			for _, page := range s.navigationPages() {
				routes = append(routes, page.URL)
			}
			slices.Sort(routes)
			if slices.Equal(routes, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("published routes = %v, want %v", routes, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitRoutes("/docs/old/first.md")
	if err := os.Rename(filepath.Join(root, "old"), filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "old/recreated.md", "recreated")
	waitRoutes("/docs/moved/first.md", "/docs/old/recreated.md")
	fixture(t, root, "moved/second.md", "second")
	waitRoutes("/docs/moved/first.md", "/docs/moved/second.md", "/docs/old/recreated.md")
	fixture(t, root, "old/third.md", "third")
	waitRoutes("/docs/moved/first.md", "/docs/moved/second.md", "/docs/old/recreated.md", "/docs/old/third.md")
}
