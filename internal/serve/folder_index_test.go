package serve

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWatchedFolderNavigationWithoutPages(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	const prefix = "/docs space/"
	const urlPrefix = "/docs%20space/"
	folder := &subscriber{route: prefix, pages: make(chan struct{}, 1), removed: make(chan struct{}, 1)}
	s.clients[folder] = true
	if _, err := s.register(registration{Path: dir, Root: dir, Prefix: prefix, Directory: &fileFilter{}}); err != nil {
		t.Fatal(err)
	}
	if len(folder.pages) != 1 {
		t.Fatal("registering an empty watch did not notify navigation")
	}
	<-folder.pages
	checkNavigation := func(count int, watches ...string) {
		t.Helper()
		w := request(s, "GET", "/__serve/navigation")
		var nav struct {
			Pages   []navigationPage
			Watches []string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &nav); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || len(nav.Pages) != count || !slices.Equal(nav.Watches, watches) || strings.Contains(w.Body.String(), dir) {
			t.Fatalf("unexpected navigation: %d %s", w.Code, w.Body)
		}
	}
	checkNavigation(0, urlPrefix)
	file := fixture(t, dir, "one.md", "# One")
	s.syncDirectories(nil)
	checkNavigation(1, urlPrefix)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	s.syncDirectories(nil)
	checkNavigation(0, urlPrefix)
	if len(folder.removed) != 0 {
		t.Fatal("folder index was revoked after the last file disappeared")
	}
	if w := request(s, "GET", urlPrefix); w.Code != 200 || !strings.Contains(w.Body.String(), "0 ファイル") {
		t.Fatalf("empty folder index: %d %s", w.Code, w.Body)
	}
	closed := s.closeNavigationItem(prefix)
	if closed.Removed != 0 || closed.Undo == "" || len(folder.removed) != 1 {
		t.Fatalf("empty folder close: %+v", closed)
	}
	checkNavigation(0)
	if err := s.undoClose(closed.Undo); err != nil {
		t.Fatal(err)
	}
	checkNavigation(0, urlPrefix)
	s.removeFolder(prefix)
	checkNavigation(0)
	if w := request(s, "GET", urlPrefix); w.Code != 404 {
		t.Fatalf("stopped folder index: %d", w.Code)
	}
}

func TestFolderIndex(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	fixture(t, dir, "index.html", "original-index-file")
	fixture(t, dir, "guide/start.md", "# Guide")
	inputs, err := collectInputs([]string{dir, "--as", "preview"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inputs.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	redirect := request(s, "GET", "/preview?x=1")
	if redirect.Code != 308 || redirect.Header().Get("Location") != "/preview/?x=1" {
		t.Fatalf("folder canonical URL: %d %v", redirect.Code, redirect.Header())
	}
	w := request(s, "GET", "/preview/")
	if w.Code != 200 {
		t.Fatalf("folder index: %d %s", w.Code, w.Body)
	}
	for _, want := range []string{`data-serve-folder="/preview/"`, "2 ファイル", `href="/preview/guide/start.md"`, "guide/start.md"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("index missing %q", want)
		}
	}
	if strings.Contains(w.Body.String(), "original-index-file") {
		t.Fatal("folder URL automatically opened index.html")
	}
	if head := request(s, "HEAD", "/preview/"); head.Code != 200 || head.Body.Len() != 0 {
		t.Fatal("folder HEAD failed")
	}
	if nested := request(s, "GET", "/preview/guide/"); nested.Code != 200 || !strings.Contains(nested.Body.String(), "1 ファイル") {
		t.Fatal("nested folder index failed")
	}
	if miss := request(s, "GET", "/preview-other/"); miss.Code != 404 {
		t.Fatal("index crossed prefix boundary")
	}
	file := fixture(t, t.TempDir(), "alias.html", "explicit-alias-file")
	alias, err := collectInputs([]string{file, "--as", "hoge"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.register(alias.Entries[0]); err != nil {
		t.Fatal(err)
	}
	if w := request(s, "GET", "/hoge/"); !strings.Contains(w.Body.String(), `data-serve-folder="/hoge/"`) || strings.Contains(w.Body.String(), "explicit-alias-file") {
		t.Fatal("named single file did not get a folder index")
	}
	if w := request(s, "GET", "/hoge/alias.html"); !strings.Contains(w.Body.String(), "explicit-alias-file") {
		t.Fatal("named file is not available by filename")
	}
}
