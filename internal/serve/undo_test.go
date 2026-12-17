package serve

import (
	"os"
	"testing"
	"time"
)

func TestUndoCloseFolder(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	fixture(t, dir, "a.html", "one")
	other := fixture(t, dir, "nested/b.md", "two")
	inputs, err := collectInputs([]string{dir, "--as", "docs"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inputs.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	closed := s.closeNavigationItem("/docs/")
	if closed.Removed != 2 || len(s.mounts) != 0 || closed.Undo == "" {
		t.Fatal(closed)
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	if s.undoClose(closed.Undo) == nil || len(s.pages) != 0 || len(s.mounts) != 0 {
		t.Fatal("partial restore")
	}
	fixture(t, dir, "nested/b.md", "two")
	if err := s.undoClose(closed.Undo); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/docs/", "/docs/a.html", "/docs/nested/b.md"} {
		if request(s, "GET", route).Code != 200 {
			t.Fatal(route)
		}
	}
	if s.undoClose(closed.Undo) == nil {
		t.Fatal("reused token")
	}
}

func TestUndoIndependentClosures(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	a := registerFile(t, s, fixture(t, dir, "a.html", "a"))
	b := registerFile(t, s, fixture(t, dir, "b.html", "b"))
	first := s.closeNavigationItem(a.Route)
	second := s.closeNavigationItem(b.Route)
	if err := s.undoClose(first.Undo); err != nil {
		t.Fatal(err)
	}
	if request(s, "GET", b.Route).Code != 404 {
		t.Fatal("other removal was undone")
	}
	if err := s.undoClose(second.Undo); err != nil {
		t.Fatal(err)
	}
	stale := s.closeNavigationItem(a.Route)
	registerFile(t, s, a.Path)
	current := s.closeNavigationItem(a.Route)
	if s.undoClose(stale.Undo) == nil {
		t.Fatal("stale token restored reused URL")
	}
	s.mu.Lock()
	item := s.pendingUndo[current.Undo]
	item.expires = time.Now().Add(-time.Second)
	s.pendingUndo[current.Undo] = item
	s.mu.Unlock()
	if s.undoClose(current.Undo) == nil {
		t.Fatal("expired token accepted")
	}
}
