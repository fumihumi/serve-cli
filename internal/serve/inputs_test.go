package serve

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectInputs(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := fixture(t, dir, "index.html", "index")
	nested := fixture(t, dir, "guide/start.md", "guide")
	asset := fixture(t, dir, "app.js", "asset")
	outside := fixture(t, t.TempDir(), "outside.html", "outside")
	if err := os.Symlink(outside, filepath.Join(dir, "linked.html")); err != nil {
		t.Fatal(err)
	}
	collection, err := collectInputs([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.Entries) != 2 || !collection.Portal {
		t.Fatalf("directory: %+v", collection)
	}
	for _, entry := range collection.Entries {
		if entry.Root != dir || entry.Prefix != "/"+filepath.Base(dir)+"/" {
			t.Fatalf("lost source root: %+v", entry)
		}
	}
	expanded, err := collectInputs([]string{filepath.Dir(nested), a, asset})
	if err != nil {
		t.Fatal(err)
	}
	if len(expanded.Entries) != 2 || !expanded.Portal {
		t.Fatalf("expanded inputs: %+v", expanded)
	}
	for _, entry := range expanded.Entries {
		if entry.Root != dir {
			t.Fatalf("shell-expanded paths lost hierarchy: %+v", entry)
		}
	}
	alias, err := collectInputs([]string{a, "hoge/"})
	if err != nil {
		t.Fatal(err)
	}
	if alias.Portal || alias.Entries[0].Route != "" || alias.Entries[0].Prefix != "/hoge/" {
		t.Fatalf("file alias: %+v", alias)
	}
	folderAlias, err := collectInputs([]string{dir, "hoge/"})
	if err != nil {
		t.Fatal(err)
	}
	if !folderAlias.Portal || folderAlias.Entries[0].Prefix != "/hoge/" || folderAlias.Entries[0].Route != "" {
		t.Fatalf("directory alias: %+v", folderAlias)
	}
	for _, destination := range []string{"preview", "preview/"} {
		batch, err := collectInputs([]string{filepath.Dir(nested), a, asset, destination})
		if err != nil {
			t.Fatal(err)
		}
		if len(batch.Entries) != 2 || !batch.Portal {
			t.Fatalf("glob destination: %+v", batch)
		}
		for _, entry := range batch.Entries {
			if entry.Prefix != "/preview/" || entry.Root != dir || entry.Route != "" {
				t.Fatalf("lost glob path: %+v", entry)
			}
		}
	}
	left := fixture(t, dir, "left/a.html", "left")
	right := fixture(t, dir, "right/b.md", "right")
	folders, err := collectInputs([]string{filepath.Dir(left), filepath.Dir(right), "siblings/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range folders.Entries {
		if entry.Root != dir || entry.Route != "" {
			t.Fatalf("sibling folders lost structure: %+v", entry)
		}
	}
	for _, destination := range []string{filepath.Dir(nested), filepath.Dir(nested) + "/"} {
		if _, err := collectInputs([]string{a, destination}); err == nil || !strings.Contains(err.Error(), "--as") {
			t.Fatalf("ambiguous folder should require --as: %s %v", destination, err)
		}
		explicit, err := collectInputs([]string{a, "--as", destination})
		if err != nil {
			t.Fatal(err)
		}
		if explicit.Entries[0].Prefix == "" {
			t.Fatal("explicit destination was treated as source")
		}
	}
	inputOnly, err := collectInputs([]string{"--", a, filepath.Dir(nested)})
	if err != nil || len(inputOnly.Entries) != 2 {
		t.Fatalf("explicit source inputs: %+v %v", inputOnly, err)
	}
	empty, err := collectInputs([]string{t.TempDir()})
	if err != nil || len(empty.Entries) != 0 || len(empty.Directories) != 1 {
		t.Fatalf("empty directory should be watched: %+v %v", empty, err)
	}
	for _, args := range [][]string{{asset}, {dir, "../bad/"}, {dir, "/__serve/"}, {dir, "/"}, {filepath.Join(dir, "missing.html")}} {
		if _, err := collectInputs(args); err == nil {
			t.Fatalf("invalid inputs accepted: %v", args)
		}
	}
}

func TestDirectoryURLModes(t *testing.T) {
	t.Chdir(t.TempDir())
	fixture(t, ".", "docs/nested/todos/index.md", "todo")
	for _, tt := range []struct {
		args     []string
		keepPath bool
		want     string
	}{
		{args: []string{"docs/nested/todos/"}, want: "/todos/"},
		{args: []string{"docs/nested/todos/"}, keepPath: true, want: "/docs/nested/todos/"},
		{args: []string{"docs/nested/todos/", "--as", "tasks"}, want: "/tasks/"},
		{args: []string{"."}, keepPath: true, want: "/"},
	} {
		inputs, err := collectFilteredInputs(tt.args, fileFilter{}, tt.keepPath)
		if err != nil {
			t.Fatal(err)
		}
		if inputs.FolderPrefix != tt.want || inputs.Entries[0].Prefix != tt.want || inputs.Directories[0].Prefix != tt.want {
			t.Fatalf("args=%q keepPath=%v: got %+v, want prefix %q", tt.args, tt.keepPath, inputs, tt.want)
		}
	}
}

func TestGlobWatchInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	fixture(t, ".", "docs/report.html", "report")
	fixture(t, ".", "docs/todo.html", "todo")
	fixture(t, ".", "docs/one.md", "single match")
	for _, tt := range []struct {
		args    []string
		pattern string
		count   int
	}{
		{[]string{"docs/*.html", "--as", "docs"}, "*.html", 2},
		{[]string{"docs/next-*.html", "--as", "docs"}, "next-*.html", 0},
		{[]string{"docs/*.md", "--as", "docs"}, "*.md", 1},
		{[]string{"docs/report.html", "docs/todo.html", "--as", "docs"}, "*.html", 2},
		{[]string{"docs/report.html", "--as", "docs"}, "", 1},
		{[]string{"--as", "docs", "--", "docs/report.html", "docs/todo.html"}, "", 2},
	} {
		inputs, err := collectInputs(tt.args)
		if err != nil || len(inputs.Entries) != tt.count {
			t.Fatalf("inputs %q: %+v %v", tt.args, inputs, err)
		}
		if tt.pattern == "" {
			if len(inputs.Directories) != 0 {
				t.Fatalf("file input should not watch neighbors: %+v", inputs)
			}
		} else if len(inputs.Directories) != 1 || strings.Join(inputs.Directories[0].Directory.Patterns, ",") != tt.pattern {
			t.Fatalf("expected watch for %s: %+v", tt.pattern, inputs)
		}
	}
}

func TestDirectoryAndAliasServing(t *testing.T) {
	t.Chdir(t.TempDir())
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	a := fixture(t, dir, "index.html", "home")
	fixture(t, dir, "guide/start.md", "# Start")
	fixture(t, dir, "app.js", "window.relativeWorks=true;")
	entries, err := collectInputs([]string{dir, "docs/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries.Entries {
		if _, err := s.register(entry); err != nil {
			t.Fatal(err)
		}
	}
	alias, err := collectInputs([]string{a, "hoge/"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.register(alias.Entries[0]); err != nil {
		t.Fatal(err)
	}
	verify := func(s *server) {
		t.Helper()
		for _, tt := range []struct{ url, body string }{{"/docs/index.html", "home"}, {"/docs/guide/start.md", "<h1 id=\"start\">Start</h1>"}, {"/docs/app.js", "relativeWorks"}, {"/hoge/index.html", "home"}, {"/hoge/app.js", "relativeWorks"}} {
			w := request(s, "GET", tt.url)
			if w.Code != 200 || !strings.Contains(w.Body.String(), tt.body) {
				t.Fatalf("%s: %d %s", tt.url, w.Code, w.Body)
			}
		}
	}
	verify(s)
	// Restart must retain the directory roots, not infer them from nested file names.
	snapshot := s.snapshot()
	saved := restartState{Mounts: snapshot.Mounts, Pages: snapshot.Pages}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	stateFile := fixture(t, t.TempDir(), "restore.json", string(data))
	restored := newServer(config{Port: 8787})
	defer restored.closeRoots()
	if err := restored.restoreSession(stateFile); err != nil {
		t.Fatal(err)
	}
	verify(restored)
	other := fixture(t, t.TempDir(), "other.html", "other")
	conflicting, err := collectInputs([]string{other, "hoge/"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.register(conflicting.Entries[0]); err == nil {
		t.Fatal("conflicting public path accepted")
	}
	verify(s)
}
