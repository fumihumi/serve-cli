package serve

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashPage(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	source := fixture(t, dir, "parent.md", "# Parent")
	parent := registerFile(t, s, source)
	child := registerFile(t, s, fixture(t, dir, "child.md", "# Child"))
	child.ParentRoute = parent.Route
	s.pages[child.Route] = child
	alias, err := s.register(registration{Path: source, Root: dir, Prefix: "/alias/"})
	if err != nil {
		t.Fatal(err)
	}

	target := confirmationForTest(t, s, parent.Route)
	moveError := errors.New("move failed")
	if err := s.trashPage(target, func(string) error { return moveError }); !errors.Is(err, moveError) {
		t.Fatalf("failed move: %v", err)
	}
	if len(s.navigationPages()) != 3 {
		t.Fatal("a cancelled or failed move changed publications")
	}

	trash := t.TempDir()
	err = s.trashPage(target, func(filename string) error {
		if filepath.Base(filename) != "parent.md" {
			t.Fatalf("wrong file was selected: %q", filename)
		}
		return os.Rename(filename, filepath.Join(trash, filepath.Base(filename)))
	})
	if err != nil || len(s.navigationPages()) != 0 {
		t.Fatalf("successful move: err=%v, pages=%v", err, s.navigationPages())
	}
	for _, route := range []string{parent.Route, child.Route, alias.Route} {
		if got := request(s, http.MethodGet, route).Code; got != 404 {
			t.Fatalf("removed route %s returned %d", route, got)
		}
	}
	if _, err := os.Stat(child.Path); err != nil {
		t.Fatalf("child source should remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(trash, "parent.md")); err != nil {
		t.Fatal(err)
	}
}

func confirmationForTest(t *testing.T, s *server, route string) trashConfirmation {
	t.Helper()
	token, _, err := s.prepareTrash(route)
	if err != nil {
		t.Fatal(err)
	}
	return s.trashConfirmations[token]
}

func TestTrashRejectsChangedSourceAndUnauthorizedRequests(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	parent := registerFile(t, s, fixture(t, t.TempDir(), "parent.md", "# Parent"))
	url := "http://localhost:8787/__serve/trash?page=/parent.md"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := httptest.NewRequest(method, url, nil)
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		want := http.StatusForbidden
		if method == http.MethodGet {
			want = http.StatusNotFound
		}
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", method, w.Code, want)
		}
	}
	target := confirmationForTest(t, s, parent.Route)
	if err := os.Rename(parent.Path, parent.Path+".old"); err != nil {
		t.Fatal(err)
	}
	fixture(t, filepath.Dir(parent.Path), filepath.Base(parent.Path), "# Replacement")
	err := s.trashPage(target, func(string) error { t.Fatal("replacement was moved"); return nil })
	if !errors.Is(err, errTrashChanged) || len(s.navigationPages()) != 1 {
		t.Fatalf("changed file: err=%v", err)
	}
}

func TestWebTrashRequiresConfirmationOrigin(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	s.editorHost = "127.0.0.1:54321"
	p := registerFile(t, s, fixture(t, t.TempDir(), "page.md", "page"))
	origin := "http://" + s.editorHost
	w := httptest.NewRecorder()
	s.editHTTP(w, httptest.NewRequest("GET", origin+"/trash?page=/page.md&return=http://localhost:8787", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ゴミ箱へ移動") ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("confirmation response: %d %s", w.Code, w.Body)
	}
	for token := range s.trashConfirmations {
		r := httptest.NewRequest("POST", origin+"/trash", nil)
		r.Header.Set("Origin", "http://localhost:8787")
		r.Header.Set("X-Serve-Trash", "1")
		r.Header.Set("X-Serve-Trash-Token", token)
		response := httptest.NewRecorder()
		s.editHTTP(response, r)
		if response.Code != 403 {
			t.Fatalf("preview origin could use trash token: %d", response.Code)
		}
	}
	if _, err := os.Stat(p.Path); err != nil || len(s.navigationPages()) != 1 {
		t.Fatalf("the original changed before confirmation: %v", err)
	}
}
