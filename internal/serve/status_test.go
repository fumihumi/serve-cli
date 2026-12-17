package serve

import (
	"bytes"
	"strings"
	"testing"
)

func TestStatusGroups(t *testing.T) {
	s := status{PID: 123, Port: 8787, Idle: "30s", Pages: []page{
		{Root: "/src/reports", MountPrefix: "/", Path: "/src/reports/REPORT.html", Route: "/REPORT.html", State: "公開中"},
		{Root: "/src/docs", MountPrefix: "/preview/", Path: "/src/docs/A.md", Route: "/preview/A.md", Tabs: 1, State: "公開中"},
		{Root: "/src/docs", MountPrefix: "/preview/", Path: "/src/docs/guide/B.md", Route: "/preview/guide/B.md", Tabs: 2, State: "公開中"},
	}}
	groups := groupStatus(s)
	if len(groups) != 2 {
		t.Fatalf("groups: %+v", groups)
	}
	if groups[0].Prefix != "/" || groups[0].ID == "" || groups[0].StopCommand != "serve stop --id "+groups[0].ID {
		t.Fatal("root group must have a safe ID stop command")
	}
	if g := groups[1]; g.Prefix != "/preview/" || g.Source != "/src/docs" || g.Files != 2 || g.Tabs != 3 || g.StopCommand != "serve stop preview" {
		t.Fatalf("folder summary: %+v", g)
	}
	var output bytes.Buffer
	printStatus(&output, s)
	for _, want := range []string{"/preview/  2 ファイル / 3 タブ", "公開元: /src/docs", "停止: serve stop preview", "guide/B.md  タブ=2", "全体停止: serve stop", "停止: serve stop --id " + groups[0].ID} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("status missing %q:\n%s", want, &output)
		}
	}
	if strings.Count(output.String(), "/src/docs") != 1 {
		t.Fatal("source directory should only be printed once per group")
	}
	s.Port = 9000
	if command := groupStatus(s)[1].StopCommand; command != "SERVE_PORT=9000 serve stop preview" {
		t.Fatalf("wrong port in stop command: %s", command)
	}
}
func TestStatusGroupSources(t *testing.T) {
	for _, tt := range []struct {
		p              page
		prefix, source string
	}{
		{page{Path: "/src/docs/guide/A.md", Route: "/preview/guide/A.md"}, "/preview/", "/src/docs"},
		{page{Root: "/src/docs", MountPrefix: "/", Path: "/src/docs/guide/A.md", Route: "/guide/A.md"}, "/guide/", "/src/docs/guide"},
		{page{Root: "/src/docs", MountPrefix: "/preview/docs/", Path: "/src/docs/A.md", Route: "/preview/docs/A.md"}, "/preview/docs/", "/src/docs"},
		{page{Path: "/src/reports/REPORT.md", Route: "/REPORT.md"}, "/", "/src/reports"},
	} {
		prefix, source := pageGroup(status{}, tt.p)
		if prefix != tt.prefix || source != tt.source {
			t.Fatalf("%+v: got %s %s", tt.p, prefix, source)
		}
	}
	s := status{Port: 8787, Pages: []page{{MountPrefix: "/foo bar/", Root: "/src", Route: "/foo bar/A.md", Path: "/src/A.md"}}}
	if command := groupStatus(s)[0].StopCommand; command != "serve stop 'foo bar'" {
		t.Fatalf("unsafe stop command: %s", command)
	}
}

func TestStatusGrepAndLinks(t *testing.T) {
	s := status{PID: 123, Port: 8787, Idle: "30s", Pages: []page{
		{Root: "/src/reports", MountPrefix: "/reports/", Path: "/src/reports/REPORT.html", Route: "/reports/REPORT.html", URL: "http://localhost:8787/reports/REPORT.html", Tabs: 1, State: "公開中"},
		{Root: "/src/reports", MountPrefix: "/reports/", Path: "/src/reports/notes.md", Route: "/reports/notes.md", URL: "http://localhost:8787/reports/notes.md", State: "公開中"},
		{Root: "/src/docs", MountPrefix: "/preview/", Path: "/src/docs/DESIGN.md", Route: "/preview/DESIGN.md", URL: "http://localhost:8787/preview/DESIGN.md", State: "公開中"},
	}}
	// Match just a filename, even though the source folder is shared with other files.
	filtered := filterStatus(s, "REPORT.HTML")
	if len(filtered.Pages) != 1 || filtered.Pages[0].Route != "/reports/REPORT.html" || len(s.Pages) != 3 {
		t.Fatalf("filter mutated state or matched wrong files: %+v", filtered)
	}
	if groupStatus(filtered)[0].ID != groupStatus(s)[1].ID {
		t.Fatal("filter changed the group ID")
	}
	var output bytes.Buffer
	printStatus(&output, s, "REPORT.HTML")
	for _, want := range []string{"公開中  http://localhost:8787/reports/REPORT.html", "1 / 3 ファイル", "停止: serve stop reports"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q:\n%s", want, &output)
		}
	}
	for _, hidden := range []string{"notes.md", "/preview/", "DESIGN.md"} {
		if strings.Contains(output.String(), hidden) {
			t.Fatalf("unmatched file/group shown: %s", hidden)
		}
	}
	for _, tt := range []struct {
		query string
		count int
	}{{"/SRC/DOCS", 1}, {"localhost:8787/preview", 1}, {"notes.md", 1}, {"", 3}, {"not-found", 0}} {
		if got := len(filterStatus(s, tt.query).Pages); got != tt.count {
			t.Fatalf("query %q: %d pages", tt.query, got)
		}
	}
	output.Reset()
	printStatus(&output, s, "not-found")
	if !strings.Contains(output.String(), "一致するファイルはありません") || strings.Contains(output.String(), "公開元:") {
		t.Fatal("no-match status is misleading")
	}
}

func TestStatusWatchesWithoutPublishedFiles(t *testing.T) {
	s := status{Port: 8787, Mounts: []savedMount{
		{Dir: "/src/docs", Prefix: "/examples/", Directories: map[string]*fileFilter{".": {Patterns: []string{"*.html"}}}},
		{Dir: "/src/docs", Prefix: "/work/", Directories: map[string]*fileFilter{"todo": {
			Include: map[string]bool{"md": true}, Exclude: map[string]bool{"json": true},
		}}},
		{Dir: "/src/standalone", Prefix: "/standalone/"},
	}}
	var output bytes.Buffer
	printStatus(&output, s)
	for _, want := range []string{
		"公開ファイルはありません", "監視設定:", "/examples/  /src/docs（直下: *.html）",
		"/work/todo/  /src/docs/todo（サブフォルダを含む）", "対象形式: md", "除外形式: json",
	} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q:\n%s", want, &output)
		}
	}
	if strings.Contains(output.String(), "/standalone/") {
		t.Fatal("standalone file mount was reported as watched")
	}
}
