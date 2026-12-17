package serve

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReloadPrunesDeletedFiles(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := fixture(t, dir, "root.md", "root")
	nested := fixture(t, dir, "guide/start.md", "# Guide")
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
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	reload := func() {
		w := httptest.NewRecorder()
		s.controlHTTP(w, httptest.NewRequest("POST", "/reload", nil))
		if w.Code != 200 {
			t.Fatalf("reload: %d %s", w.Code, w.Body)
		}
	}
	reload()
	if len(s.snapshot().Pages) != 1 || s.snapshot().Pages[0].Path != nested {
		t.Fatalf("deleted file remains: %+v", s.snapshot().Pages)
	}
	if w := request(s, "GET", "/guide/"); w.Code != 200 {
		t.Fatal("remaining folder lost")
	}
	if err := os.RemoveAll(filepath.Dir(nested)); err != nil {
		t.Fatal(err)
	}
	reload()
	if len(s.navigationPages()) != 0 {
		t.Fatal("deleted folder remains in navigation")
	}
	if w := request(s, "GET", "/__serve/events?page=/guide/"); !strings.Contains(w.Body.String(), "event: removed") {
		t.Fatal("removed folder index will not return to portal")
	}
	if w := request(s, "GET", "/"); w.Code != 200 {
		t.Fatal("portal lost after deleting all files")
	}
}
func TestRestartPrunesMissingDirectory(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	registerFile(t, s, fixture(t, dir, "gone.md", "gone"))
	other := fixture(t, t.TempDir(), "keep.md", "keep")
	registerFile(t, s, other)
	snap := s.snapshot()
	saved := restartState{Mounts: snap.Mounts, Pages: snap.Pages}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	file := fixture(t, t.TempDir(), "restore.json", string(data))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(file); err != nil {
		t.Fatal(err)
	}
	if pages := restored.snapshot().Pages; len(pages) != 1 || pages[0].Path != other {
		t.Fatalf("restart did not prune missing directory: %+v", pages)
	}
}
