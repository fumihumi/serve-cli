package serve

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	// macOS Unix socket paths have a small length limit.
	state, err := os.MkdirTemp("/private/tmp", "serve-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(state) })
	binary := filepath.Join(dir, "serve")
	build := exec.Command("go", "build", "-o", binary, "../..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	port := freePort(t)
	openLog := filepath.Join(dir, "browser.log")
	opener := fixture(t, dir, "bin/open", "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$SERVE_TEST_OPEN_LOG\"\n")
	if err := os.Chmod(opener, 0700); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(),
		"SERVE_STATE_DIR="+state,
		"BASH_ENV=",
		fmt.Sprintf("SERVE_PORT=%d", port),
		"SERVE_TEST_OPEN_LOG="+openLog,
		"PATH="+filepath.Dir(opener)+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	cli := func(args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := cli(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	t.Cleanup(func() { _, _ = cli("stop") })
	if got := must("status"); got != "停止中" {
		t.Fatal(got)
	}
	var stopped jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &stopped); err != nil || stopped.Running || stopped.Port != port || stopped.Pages == nil {
		t.Fatalf("stopped JSON: %+v %v", stopped, err)
	}
	p := fixture(t, dir, "a.html", "<script>document.body.dataset.works='yes'</script>")
	u := must(p)
	if u != fmt.Sprintf("http://localhost:%d/a.html", port) {
		t.Fatal(u)
	}
	if opened, err := os.ReadFile(openLog); err != nil || string(opened) != u+"\n" {
		t.Fatalf("initial browser open: %q %v", opened, err)
	}
	for i := 0; i < 2; i++ {
		res, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(data), "EventSource") {
			t.Fatal(string(data))
		}
	}
	if got := must("status"); !strings.Contains(got, filepath.Dir(p)) || !strings.Contains(got, filepath.Base(p)) || !strings.Contains(got, "タブ=0") {
		t.Fatal(got)
	}
	var before jsonStatus
	if err := json.Unmarshal([]byte(must("--json", "status")), &before); err != nil || !before.Running || len(before.Pages) != 1 {
		t.Fatalf("running JSON: %+v %v", before, err)
	}
	if got := must("status", "--grep", "A.HTML"); !strings.Contains(got, "公開中  "+u) || !strings.Contains(got, "1 / 1 ファイル") {
		t.Fatalf("grep/link output: %s", got)
	}
	if got := must("status", "--grep", "not-a-registered-name"); !strings.Contains(got, "一致するファイルはありません") {
		t.Fatal(got)
	}
	var shortStatus jsonStatus
	if err := json.Unmarshal([]byte(must("status", "-g", "A.HTML", "-j", "-p", fmt.Sprint(port))), &shortStatus); err != nil || len(shortStatus.Pages) != 1 || shortStatus.Pages[0].URL != u {
		t.Fatalf("short options: %+v %v", shortStatus, err)
	}
	// The explicit short port must override SERVE_PORT, just like --port.
	shortPort := exec.Command(binary, "status", "-j", "-p="+fmt.Sprint(port))
	shortPort.Env = append(append([]string{}, env...), "SERVE_PORT=invalid")
	if out, err := shortPort.CombinedOutput(); err != nil {
		t.Fatalf("short port precedence: %v %s", err, out)
	}
	if out, err := cli("reload", "-g", "report"); err == nil || !strings.Contains(out, "--grep") {
		t.Fatalf("short grep ignored outside status: %s %v", out, err)
	}
	for _, args := range [][]string{{p, "--web", "--no-open"}, {"status", "--web"}} {
		if out, err := cli(args...); err == nil || !strings.Contains(out, "--web") {
			t.Fatalf("invalid --web invocation %v: %s %v", args, out, err)
		}
	}
	second := fixture(t, t.TempDir(), "a.html", "second directory")
	secondURL := must(second)
	if secondURL != fmt.Sprintf("http://localhost:%d/2/a.html", port) {
		t.Fatalf("registration URL: %s", secondURL)
	}
	if opened, err := os.ReadFile(openLog); err != nil || string(opened) != u+"\n" {
		t.Fatalf("registration on an active port opened the browser: %q %v", opened, err)
	}
	var grepJSON jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json", "--grep", u)), &grepJSON); err != nil || len(grepJSON.Pages) != 1 || grepJSON.Pages[0].URL != u || len(grepJSON.Groups) != 1 {
		t.Fatalf("filtered JSON: %+v %v", grepJSON, err)
	}
	missing := fixture(t, t.TempDir(), "missing.md", "deleted")
	missingURL := must("--web", missing)
	if opened, err := os.ReadFile(openLog); err != nil || string(opened) != u+"\n"+missingURL+"\n" {
		t.Fatalf("--web for a new file on an active port: %q %v", opened, err)
	}
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	must("restart")
	var after jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &after); err != nil {
		t.Fatal(err)
	}
	if !after.Running || after.PID == before.PID || len(after.Pages) != 2 || after.Idle != before.Idle {
		t.Fatalf("restart lost state: before=%+v after=%+v", before, after)
	}
	for _, tt := range []struct{ url, body string }{{u, "EventSource"}, {secondURL, "second directory"}} {
		res, err := http.Get(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(data), tt.body) {
			t.Fatalf("restart changed URL: %s %d %s", tt.url, res.StatusCode, data)
		}
	}
	foundMissing := false
	for _, p := range after.Pages {
		if p.URL == missingURL {
			foundMissing = true
		}
	}
	if foundMissing {
		t.Fatal("restart retained a deleted file")
	}
	must("reload")
	if _, err := cli("restore"); err == nil {
		t.Fatal("restore accepted a running server")
	}
	crashAndRestore := func() {
		t.Helper()
		var current jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &current); err != nil || current.PID <= 1 {
			t.Fatalf("invalid daemon status: %+v %v", current, err)
		}
		proc, err := os.FindProcess(current.PID)
		if err != nil {
			t.Fatal(err)
		}
		if err = proc.Kill(); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 100; i++ {
			if out, err := cli("status"); err == nil && strings.HasPrefix(out, "停止中") {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		must("restore")
	}
	crashAndRestore()
	var recovered jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &recovered); err != nil || !recovered.Running || recovered.PID == after.PID || !slices.Equal(recovered.Pages, after.Pages) {
		t.Fatalf("restore: %+v %v", recovered, err)
	}
	must("stop")
	must("stop") // Repeating stop while offline also preserves the session.
	must("restore")
	if err := json.Unmarshal([]byte(must("status", "--json")), &recovered); err != nil || !slices.Equal(recovered.Pages, after.Pages) {
		t.Fatalf("restore after stop: %+v %v", recovered, err)
	}
	must("stop")
	must("--no-open", p)
	must("stop")
	must("restore")
	if err := json.Unmarshal([]byte(must("status", "--json")), &recovered); err != nil || len(recovered.Pages) != 1 || recovered.Pages[0].URL != u {
		t.Fatalf("fresh session did not replace cache: %+v %v", recovered, err)
	}
	must("stop")
	if got := must("status"); !strings.HasPrefix(got, "停止中") || !strings.Contains(got, u) || !strings.Contains(got, fmt.Sprintf("serve restore -p %d", port)) {
		t.Fatal(got)
	}
	var cached jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json", "--grep", "a.html")), &cached); err != nil || cached.Running || !cached.Cached || len(cached.Pages) != 1 || cached.Pages[0].URL != u {
		t.Fatalf("cached status: %+v %v", cached, err)
	}
	if got := must("status", "--grep", "absent"); strings.Contains(got, u) {
		t.Fatal(got)
	}
	docs := filepath.Join(dir, "docs")
	fixture(t, docs, "index.html", "directory index")
	fixture(t, docs, "guide/start.md", "# Nested guide")
	fixture(t, docs, "app.js", "asset")
	// bash expands the wildcard; the CLI receives multiple concrete paths.
	glob := exec.Command("/bin/bash", "-c", `"$1" --no-open "$2"/*`, "serve-test", binary, docs)
	glob.Env = env
	if out, err := glob.CombinedOutput(); err != nil {
		t.Fatalf("shell glob: %v %s", err, out)
	}
	var globStatus jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &globStatus); err != nil || len(globStatus.Pages) != 2 {
		t.Fatalf("shell-expanded files: %+v %v", globStatus, err)
	}
	expected := fmt.Sprintf("http://localhost:%d/guide/start.md", port)
	foundNested := false
	for _, p := range globStatus.Pages {
		if p.URL == expected {
			foundNested = true
		}
	}
	if !foundNested {
		t.Fatalf("glob lost directory structure: %+v", globStatus.Pages)
	}
	must("stop")
	for _, destination := range []string{"preview", "preview/"} {
		cmd := exec.Command("/bin/bash", "-c", `"$1" --no-open "$2"/* "$3"`, "serve-test", binary, docs, destination)
		cmd.Env = env
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("glob with destination %q: %v %s", destination, err, out)
		}
		var named jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &named); err != nil || len(named.Pages) != 2 {
			t.Fatalf("glob destination state: %+v %v", named, err)
		}
		if len(named.Groups) != 1 || named.Groups[0].Prefix != "/preview/" || !strings.HasSuffix(named.Groups[0].StopCommand, "serve stop preview") {
			t.Fatalf("missing actionable folder group: %+v", named.Groups)
		}
		for _, p := range named.Pages {
			if !strings.HasPrefix(p.Route, "/preview/") || p.Route == "/preview/" {
				t.Fatalf("glob destination lost filename: %+v", p)
			}
		}
	}
	must("restart")
	for _, target := range []string{"/preview/guide/start.md", "/preview/index.html", "/preview/app.js"} {
		res, err := http.Get(fmt.Sprintf("http://localhost:%d%s", port, target))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("glob destination restart: %s %d", target, res.StatusCode)
		}
	}
	must("stop")
	htmlDir := filepath.Join(dir, "html")
	fixture(t, htmlDir, "report.html", "report")
	fixture(t, htmlDir, "todo.html", "todo")
	htmlGlob := exec.Command("/bin/bash", "-c", `"$1" --no-open "$2"/*.html examples`, "serve-test", binary, htmlDir)
	htmlGlob.Env = env
	htmlGlob.Dir = dir
	if out, err := htmlGlob.CombinedOutput(); err != nil {
		t.Fatalf("HTML glob: %v %s", err, out)
	}
	fixture(t, htmlDir, "ignore.md", "out of scope")
	fixture(t, htmlDir, "nested/excluded.html", "out of scope")
	fixture(t, htmlDir, "sample.html", "new file")
	globDeadline := time.Now().Add(5 * time.Second)
	for {
		var current jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &current); err != nil {
			t.Fatal(err)
		}
		if len(current.Pages) == 3 && current.Pages[1].Route == "/examples/sample.html" {
			if len(current.Watches) != 1 || current.Watches[0].Prefix != "/examples/" ||
				current.Watches[0].Recursive || strings.Join(current.Watches[0].Patterns, ",") != "*.html" {
				t.Fatalf("wrong watch in status JSON: %+v", current.Watches)
			}
			break
		}
		if time.Now().After(globDeadline) {
			t.Fatalf("shell glob did not discover only the matching new file: %+v", current.Pages)
		}
		time.Sleep(50 * time.Millisecond)
	}
	markdownPattern := filepath.Join(htmlDir, "*.md")
	must("--no-open", markdownPattern, "--as", "examples")
	must("--no-open", markdownPattern, "--as", "examples")
	must("restart")
	fixture(t, htmlDir, "next.md", "new Markdown")
	fixture(t, htmlDir, "next.html", "new HTML")
	globDeadline = time.Now().Add(5 * time.Second)
	for {
		var current jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &current); err != nil {
			t.Fatal(err)
		}
		if len(current.Watches) != 1 || strings.Join(current.Watches[0].Patterns, ",") != "*.html,*.md" {
			t.Fatalf("separate registrations did not preserve both patterns: %+v", current.Watches)
		}
		if len(current.Pages) == 6 && current.Pages[1].Route == "/examples/next.html" && current.Pages[2].Route == "/examples/next.md" {
			break
		}
		if time.Now().After(globDeadline) {
			t.Fatalf("both patterns should discover files after restart: %+v", current.Pages)
		}
		time.Sleep(50 * time.Millisecond)
	}
	nextTodo := filepath.Join(dir, "next-todo")
	sample := fixture(t, nextTodo, "sample.md", "another group's sample")
	must("--no-open", nextTodo)
	sampleURL := fmt.Sprintf("http://localhost:%d/next-todo/sample.md", port)
	if got := must(sample, "--web"); got != sampleURL {
		t.Fatalf("--web did not reuse the directory publication: %s", got)
	}
	if opened, err := os.ReadFile(openLog); err != nil || string(opened) != u+"\n"+missingURL+"\n"+sampleURL+"\n" {
		t.Fatalf("--web for an already published file: %q %v", opened, err)
	}
	var sampleStatus jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json", "--grep", "next-todo/sample.md")), &sampleStatus); err != nil ||
		len(sampleStatus.Pages) != 1 || sampleStatus.Pages[0].URL != sampleURL {
		t.Fatalf("--web changed the directory publication: %+v %v", sampleStatus, err)
	}
	if out := must("status", "examples"); !strings.Contains(out, "/examples/  6 ファイル") ||
		!strings.Contains(out, "直下: *.html, *.md") || strings.Contains(out, "/next-todo/") {
		t.Fatalf("status with a publication name: %s", out)
	}
	var selectedStatus jsonStatus
	if err := json.Unmarshal([]byte(must("status", "/examples/", "--json", "--grep", "sample")), &selectedStatus); err != nil ||
		len(selectedStatus.Pages) != 1 || selectedStatus.Pages[0].Route != "/examples/sample.html" ||
		len(selectedStatus.Watches) != 1 || selectedStatus.Watches[0].Prefix != "/examples/" {
		t.Fatalf("filtered publication status: %+v %v", selectedStatus, err)
	}
	if out, err := cli("status", "examples", "next-todo"); err == nil {
		t.Fatalf("extra status argument accepted: %s", out)
	}
	if out, err := cli("watch", "examples", "prompt.md"); err == nil || !strings.Contains(out, "引用") {
		t.Fatalf("literal argument was accepted as a watch pattern: %v %s", err, out)
	}
	must("watch", "examples", "*.json")
	if out := must("watch", "status", "examples"); !strings.Contains(out, "*.html, *.md, *.json") || strings.Contains(out, "/next-todo/") {
		t.Fatalf("watch addition or scoped status failed: %s", out)
	}
	editor := fixture(t, dir, "watch-editor", "#!/bin/sh\ncat > \"$1\" <<'END'\n[/examples/]\n*.md, *.json\n*.csv\n[/next-todo/]\nEND\n")
	if err := os.Chmod(editor, 0700); err != nil {
		t.Fatal(err)
	}
	edit := exec.Command(binary, "watch", "edit")
	edit.Env = append(slices.Clone(env), "VISUAL="+shellWord(editor))
	if out, err := edit.CombinedOutput(); err != nil {
		t.Fatalf("watch edit: %v %s", err, out)
	}
	crashAndRestore()
	must("restart")
	var watches []jsonWatch
	if err := json.Unmarshal([]byte(must("watch", "status", "--json")), &watches); err != nil ||
		len(watches) != 1 || watches[0].Prefix != "/examples/" || strings.Join(watches[0].Patterns, ",") != "*.md,*.json,*.csv" {
		t.Fatalf("watch edit did not replace the pattern list or clear the empty section: %+v %v", watches, err)
	}
	fixture(t, htmlDir, "later.json", "{}")
	fixture(t, htmlDir, "later.html", "not watched after the edit")
	globDeadline = time.Now().Add(5 * time.Second)
	for {
		var current jsonStatus
		if err := json.Unmarshal([]byte(must("status", "examples", "--json")), &current); err != nil {
			t.Fatal(err)
		}
		if len(current.Pages) == 7 && current.Pages[1].Route == "/examples/later.json" {
			break
		}
		if time.Now().After(globDeadline) {
			t.Fatalf("edited watch scope did not discover only the matching file: %+v", current.Pages)
		}
		time.Sleep(50 * time.Millisecond)
	}
	must("stop")
	out := must("--no-open", docs)
	if !strings.HasSuffix(out, fmt.Sprintf("http://localhost:%d/docs/", port)) {
		t.Fatalf("single directory did not open its index: %s", out)
	}
	expected = fmt.Sprintf("http://localhost:%d/docs/guide/start.md", port)
	aliasURL := must("--no-open", p, "hoge/")
	if aliasURL != fmt.Sprintf("http://localhost:%d/hoge/a.html", port) {
		t.Fatal(aliasURL)
	}
	must("restart")
	for _, target := range []string{expected, aliasURL} {
		res, err := http.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("directory/alias restart: %s %d", target, res.StatusCode)
		}
	}
	var folderBefore jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &folderBefore); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"hoge", "hoge/"} {
		must("--no-open", p, "--as", "hoge")
		must("stop", folder)
		var folderAfter jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &folderAfter); err != nil {
			t.Fatal(err)
		}
		if !folderAfter.Running || folderAfter.PID != folderBefore.PID || len(folderAfter.Pages) != 2 {
			t.Fatalf("folder stop affected server: %+v", folderAfter)
		}
		res, err := http.Get(aliasURL)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatal("folder stop did not revoke alias")
		}
	}
	// Existing destination directories need --as, with or without a trailing slash.
	for _, destination := range []string{docs, docs + "/"} {
		if out, err := cli("--no-open", p, destination); err == nil || !strings.Contains(out, "--as") {
			t.Fatalf("ambiguous destination accepted: %s %v", out, err)
		}
	}
	must("--no-open", p, "--as", "preview")
	must("--as", "another", "--no-open", p)
	must("stop", "preview/")
	must("stop", "another")
	must("restart")
	resAfter, err := http.Get(aliasURL)
	if err != nil {
		t.Fatal(err)
	}
	resAfter.Body.Close()
	if resAfter.StatusCode != 404 {
		t.Fatal("restart reopened removed alias")
	}
	rootURL := must("--no-open", p)
	var idStatus jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &idStatus); err != nil {
		t.Fatal(err)
	}
	rootID := ""
	for _, g := range idStatus.Groups {
		if g.Prefix == "/" {
			rootID = g.ID
		}
	}
	if rootID == "" {
		t.Fatal("no ID for root publication")
	}
	for _, bad := range [][]string{{"stop", "--id"}, {"stop", "--id", ""}, {"--id", "", "stop"}, {"stop", "--id", "unknown"}} {
		if out, err := cli(bad...); err == nil {
			t.Fatalf("invalid ID command succeeded: %v %s", bad, out)
		}
	}
	must("restart")
	must("stop", "--id", rootID)
	var remaining jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &remaining); err != nil || !remaining.Running || len(remaining.Pages) != 2 {
		t.Fatalf("root ID stop affected other groups: %+v %v", remaining, err)
	}
	resRoot, err := http.Get(rootURL)
	if err != nil {
		t.Fatal(err)
	}
	resRoot.Body.Close()
	if resRoot.StatusCode != 404 {
		t.Fatal("root ID stop did not remove root file")
	}
	resKept, err := http.Get(expected)
	if err != nil {
		t.Fatal(err)
	}
	resKept.Body.Close()
	if resKept.StatusCode != 200 {
		t.Fatal("root ID stop removed nested group")
	}
	must("stop")
	filterDir := t.TempDir()
	for name, body := range map[string]string{"a.html": "html", "b.md": "# Markdown", "c.json": `{"json":true}`, "d.csv": "name,value\nrow,1\n"} {
		fixture(t, filterDir, name, body)
	}
	for _, tt := range []struct {
		args  []string
		count int
	}{
		{[]string{"--only", "html", filterDir}, 1},
		{[]string{filterDir, "--html", "--csv"}, 2},
		{[]string{filterDir, "--exclude", "--json"}, 3},
		{[]string{filterDir, "--only", "html,csv", "--exclude", "--csv"}, 1},
		{[]string{"--json", filterDir}, 1},
		{[]string{filterDir, "--exclude=json,csv"}, 2},
		{[]string{filterDir, "--ignore", "json"}, 3},
		{[]string{"--ignore=json,csv", filterDir}, 2},
		{[]string{filterDir, "--only", "html,csv", "--ignore", "csv"}, 1},
		{[]string{filterDir, "--html", "--csv", "--ignore", "json"}, 2},
	} {
		args := append([]string{"--no-open"}, tt.args...)
		must(args...)
		var filtered jsonStatus
		if err := json.Unmarshal([]byte(must("status", "--json")), &filtered); err != nil || len(filtered.Pages) != tt.count {
			t.Fatalf("filter %v: %d pages, err=%v", tt.args, len(filtered.Pages), err)
		}
		must("stop")
	}
	must("--no-open", filterDir, "--as", "docs")
	otherDir := t.TempDir()
	fixture(t, otherDir, "keep.json", "{}")
	must("--no-open", otherDir, "--as", "docs-other")
	for _, bad := range [][]string{{"stop", "--only", "json"}, {"stop", "docs", "--only", "unknown"}} {
		if out, err := cli(bad...); err == nil {
			t.Fatalf("invalid format stop succeeded: %v %s", bad, out)
		}
	}
	if out := must("stop", "docs", "--only", "json"); !strings.Contains(out, "1 ファイル") {
		t.Fatalf("format stop: %s", out)
	}
	fixture(t, filterDir, "new.JSON", "{}")
	must("reload")
	var formattedStop jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &formattedStop); err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, p := range formattedStop.Pages {
		routes = append(routes, p.Route)
	}
	want := []string{"/docs-other/keep.json", "/docs/a.html", "/docs/b.md", "/docs/d.csv", "/docs/new.JSON"}
	if !formattedStop.Running || !slices.Equal(routes, want) {
		t.Fatalf("format stop removed other pages or disabled the watch: %v", routes)
	}
	if _, err := os.Stat(filepath.Join(filterDir, "c.json")); err != nil {
		t.Fatal(err)
	}
	must("stop")
	// Restart and auto exit after an SSE client disconnects. Keep the client connected
	// past the timeout first, then prove closing it starts a fresh grace period.
	must("--no-open", "--exit-on-close", "--idle-timeout", "750ms", p)
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(fmt.Sprintf("http://localhost:%d/__serve/events?page=/a.html", port))
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(res.Body)
	if _, err = reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if got := must("status"); !strings.Contains(got, "タブ=1") {
		t.Fatal(got)
	}
	must("restart")
	var autoRestarted jsonStatus
	if err := json.Unmarshal([]byte(must("status", "--json")), &autoRestarted); err != nil || !autoRestarted.ExitOnClose || autoRestarted.Idle != "750ms" {
		t.Fatalf("restart lost auto-exit configuration: %+v %v", autoRestarted, err)
	}
	_ = res.Body.Close()
	if got := must("status"); strings.HasPrefix(got, "停止中") {
		t.Fatal("stopped without grace period")
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		out, err := cli("status")
		if err == nil && strings.HasPrefix(out, "停止中") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("auto exit failed: %s %v", out, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// An unrelated occupied port must fail without taking over that service.
	occupied, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	if out, err := cli("--no-open", p); err == nil || !strings.Contains(out, "起動失敗") {
		t.Fatalf("occupied port: %s %v", out, err)
	}
}
