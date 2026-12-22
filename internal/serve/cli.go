package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type config struct {
	Port        int
	ExitOnClose bool
	Idle        time.Duration
}
type registration struct {
	Path        string
	Root        string
	Prefix      string
	Route       string
	ExitOnClose bool
	Directory   *fileFilter `json:",omitempty"`
}

// Run executes the serve command with the supplied command-line arguments.
func Run(args []string) error {
	if len(args) > 0 && args[0] == "completion" {
		if len(args) != 2 {
			return fmt.Errorf("使い方: serve completion <bash|zsh>")
		}
		var script string
		switch args[1] {
		case "bash":
			script = bashCompletion()
		case "zsh":
			script = zshCompletion()
		default:
			return fmt.Errorf("未対応のシェル %q: bash または zsh を指定してください", args[1])
		}
		_, err := io.WriteString(os.Stdout, script)
		return err
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", 8787, "Server port (overrides SERVE_PORT)")
	auto := fs.Bool("exit-on-close", false, "Stop the server after all browser tabs disconnect")
	noOpen := fs.Bool("no-open", false, "Skip opening the browser")
	web := fs.Bool("web", false, "Open the preview in the browser, even if the server is already running")
	idle := fs.Duration("idle-timeout", 30*time.Second, "Wait this long before exiting with --exit-on-close (at server startup)")
	daemon := fs.Bool("daemon", false, "Run the background server (internal)")
	restore := fs.String("restore", "", "Restore a session from this file on restart (internal)")
	asJSON := fs.Bool("json", false, "Print status as JSON or select JSON files when serving inputs")
	grep := fs.String("grep", "", "Filter status by a substring of the filename, URL, or source path")
	publicAs := fs.String("as", "", "Serve inputs under this URL prefix (for example, preview)")
	keepPath := fs.Bool("keep-path", false, "Preserve the directory path relative to the working directory in the URL")
	stopID := fs.String("id", "", "Stop serving the group with this ID")
	only := fs.String("only", "", "Register or stop only these comma-separated formats (for example, html,csv)")
	ignore := fs.String("ignore", "", "Skip these comma-separated formats (for example, json,csv)")
	htmlOnly := fs.Bool("html", false, "Select HTML files")
	mdOnly := fs.Bool("md", false, "Select Markdown files")
	markdownOnly := fs.Bool("markdown", false, "Alias for --md")
	txtOnly := fs.Bool("txt", false, "Select .txt files")
	logOnly := fs.Bool("log", false, "Select .log files")
	csvOnly := fs.Bool("csv", false, "Select CSV files")
	exclude := &excludeOption{}
	fs.Var(exclude, "exclude", "Exclude selected formats (for example, --exclude --json or --exclude=json,csv)")
	fs.Usage = func() {
		output := fs.Output()
		fmt.Fprintln(output, `Preview local HTML, Markdown, JSON, CSV, TXT, and LOG files in your browser.
The browser opens when the server starts. Use --web to open a preview
on a running server or --no-open to skip opening the browser.

Usage:
  serve [options] <input...> [--as <prefix>]
  serve status [prefix] [--json] [--grep <text>]
  serve reload                    Reload all open tabs
  serve restore                   Restore the last saved session
  serve restart                   Restart and restore the session
  serve stop [URL path | --id <id>]
  serve stop <folder> --only <formats>
  serve completion <bash|zsh>       Print a shell completion script

Directory watches:
  serve watch <prefix> <pattern...>     Add patterns to an existing prefix
  serve watch status [prefix] [--json]  List watches
  serve watch edit [prefix]             Change or remove patterns

Examples:
  serve notes.md --web
  serve 'docs/*.md' --as docs
  serve watch docs '*.csv'
  serve status docs --json
  serve stop docs --only csv

Preview:
  Open previews reload when their source files change.
  Cmd+K  Search files       Cmd+E  Edit file (drag the divider to resize)
  Cmd+F  Filter sidebar     Ctrl+B Toggle sidebar
  Ctrl also works in place of Cmd. Right-click a filename in the preview
  header or sidebar to rename it on disk.
  Sidebar filter: ^ prefix, ! exclude, comma AND, space OR (e.g. ^report,!draft).

Options can appear before or after inputs.
Short options: -g (--grep), -j (--json), -p (--port), -h (--help).

Options:`)
		// Keep Go's default-value formatting and show long options with two dashes.
		var defaults strings.Builder
		fs.SetOutput(&defaults)
		fs.PrintDefaults()
		fs.SetOutput(output)
		for line := range strings.Lines(defaults.String()) {
			if option, ok := strings.CutPrefix(line, "  -"); ok {
				line = "  --" + option
			}
			fmt.Fprint(output, line)
		}
	}
	if err := fs.Parse(normalizeCLIArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if os.Getenv("SERVE_PORT") != "" && !flagVisited(fs, "port") {
		n, err := strconv.Atoi(os.Getenv("SERVE_PORT"))
		if err != nil {
			return fmt.Errorf("SERVE_PORT が不正です")
		}
		*port = n
	}
	if *port < 1 || *port > 65535 {
		return fmt.Errorf("ポートは 1〜65535 で指定してください")
	}
	if *idle <= 0 {
		return fmt.Errorf("idle-timeout は正の時間にしてください")
	}
	cfg := config{*port, *auto, *idle}
	dir, err := stateDir(*port)
	if err != nil {
		return err
	}
	if *daemon {
		return runDaemon(dir, cfg, *restore)
	}
	remaining := fs.Args()
	if len(remaining) == 2 && remaining[0] == "status" && remaining[1] == "--json" {
		*asJSON = true
		remaining = remaining[:1]
	}
	idRequested := flagVisited(fs, "id")
	if len(remaining) >= 2 && remaining[0] == "stop" && remaining[1] == "--id" {
		if len(remaining) != 3 || remaining[2] == "" {
			return fmt.Errorf("serve stop --id <ID> のように公開 ID を指定してください")
		}
		*stopID = remaining[2]
		idRequested = true
		remaining = remaining[:1]
	}
	if idRequested && *stopID == "" {
		return fmt.Errorf("--id に公開 ID を指定してください")
	}
	if len(remaining) == 0 {
		fs.Usage()
		return fmt.Errorf("ファイル・ディレクトリまたはコマンドを指定してください")
	}
	client := controlClient(dir)
	arg := remaining[0]
	if *web {
		if *noOpen {
			return fmt.Errorf("--web と --no-open は同時に指定できません")
		}
		if isControlCommand(arg) {
			return fmt.Errorf("--web は公開する入力に指定してください")
		}
	}
	if flagVisited(fs, "grep") && arg != "status" {
		return fmt.Errorf("--grep は serve status に指定してください")
	}
	if flagVisited(fs, "ignore") && isControlCommand(arg) {
		return fmt.Errorf("--ignore は公開する入力に指定してください")
	}
	if *stopID != "" && (arg != "stop" || len(remaining) != 1) {
		return fmt.Errorf("--id は serve stop --id <ID> で指定してください")
	}
	if *asJSON && isControlCommand(arg) && arg != "status" && !(arg == "watch" && len(remaining) > 1 && remaining[1] == "status") {
		return fmt.Errorf("--json 出力は status に指定してください")
	}
	if flagVisited(fs, "as") && isControlCommand(arg) {
		return fmt.Errorf("--as は公開する入力に指定してください")
	}
	if *keepPath && isControlCommand(arg) {
		return fmt.Errorf("--keep-path は公開するディレクトリに指定してください")
	}
	if isControlCommand(arg) && arg != "watch" && len(remaining) != 1 && !((arg == "stop" || arg == "status") && len(remaining) == 2) {
		return fmt.Errorf("コマンドに余分な引数があります")
	}
	switch arg {
	case "watch":
		return runWatch(client, remaining[1:], *asJSON)
	case "restart", "restore":
		return recoverServer(dir, client, *port, arg == "restore")
	case "status":
		prefix := ""
		if len(remaining) == 2 {
			prefix = remaining[1]
			if prefix != "/" {
				prefix, err = normalizeFolder(prefix)
				if err != nil {
					return err
				}
			}
		}
		var s status
		err = call(client, "GET", "/status", nil, &s)
		running := err == nil
		if !running {
			if !unavailable(err) {
				return err
			}
			session, err := readSession(dir, *port)
			if err != nil {
				return err
			}
			if session == nil {
				if *asJSON {
					return printStatusJSON(status{Port: *port}, false)
				}
				fmt.Println("停止中")
				return nil
			}
			s = cachedStatus(session)
		}
		if prefix != "" {
			s = filterStatusGroup(s, prefix)
		}
		if *asJSON {
			return printStatusJSON(filterStatus(s, *grep), running)
		}
		if !running {
			printCachedStatus(os.Stdout, filterStatus(s, *grep))
			return nil
		}
		printStatus(os.Stdout, s, *grep)
		return nil
	case "stop", "reload":
		if arg == "stop" && flagVisited(fs, "only") {
			if len(remaining) != 2 {
				return fmt.Errorf("serve stop <公開先> --only json のように公開先と形式を指定してください")
			}
			if _, err := formatNames(*only); err != nil {
				return err
			}
			prefix, err := normalizeFolder(remaining[1])
			if err != nil {
				return err
			}
			return stopPublication(dir, client, folderRequest{Prefix: prefix, Only: *only})
		}
		if arg == "stop" && *stopID != "" {
			return stopGroupID(dir, client, *stopID)
		}
		if arg == "stop" && len(remaining) == 2 {
			return stopFolder(dir, client, remaining[1])
		}
		if err := call(client, "POST", "/"+arg, nil, nil); err != nil {
			if unavailable(err) {
				if arg == "stop" {
					fmt.Println("停止中")
					return nil
				}
				return fmt.Errorf("サーバーは停止中です")
			}
			return err
		}
		if arg == "stop" {
			for i := 0; i < 100; i++ {
				var s status
				if call(client, "GET", "/status", nil, &s) != nil {
					fmt.Println("停止しました")
					return nil
				}
				time.Sleep(20 * time.Millisecond)
			}
			return fmt.Errorf("終了待ちがタイムアウトしました")
		}
		fmt.Println("全タブへリロードを通知しました")
		return nil
	}
	for _, arg := range args {
		if arg == "--" {
			remaining = append([]string{"--"}, remaining...)
			break
		}
	}
	if flagVisited(fs, "as") {
		remaining = append([]string{"--as", *publicAs}, remaining...)
	}
	filter, err := makeFileFilter(*only, flagVisited(fs, "only"), *exclude, map[string]bool{"html": *htmlOnly, "md": *mdOnly || *markdownOnly, "json": *asJSON, "csv": *csvOnly, "txt": *txtOnly, "log": *logOnly})
	if err != nil {
		return err
	}
	if flagVisited(fs, "ignore") {
		if err := filter.Ignore(*ignore); err != nil {
			return err
		}
	}
	inputs, err := collectFilteredInputs(remaining, filter, *keepPath)
	if err != nil {
		return err
	}
	// Serialize startup and registration across CLI invocations.
	lock, err := os.OpenFile(filepath.Join(dir, "startup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	var s status
	started := false
	if err := call(client, "GET", "/status", nil, &s); err != nil {
		if !unavailable(err) {
			return err
		}
		if err = startDaemon(dir, cfg, client, ""); err != nil {
			return err
		}
		if err = call(client, "GET", "/status", nil, &s); err != nil {
			return err
		}
		started = true
	}
	if inputs.Advanced && !s.RootRegistration {
		return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
	}
	if len(inputs.Directories) > 0 && !s.DirectoryRegistration {
		return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
	}
	if !s.PatternRegistration {
		for _, entry := range inputs.Directories {
			if len(entry.Directory.Patterns) > 0 || entry.Prefix == "/" {
				return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
			}
		}
	}
	var openURL string
	for _, entry := range inputs.Entries {
		entry.ExitOnClose = *auto
		var p page
		if err := call(client, "POST", "/register", entry, &p); err != nil {
			return err
		}
		fmt.Println(p.URL)
		openURL = p.URL
	}
	for _, entry := range inputs.Directories {
		entry.ExitOnClose = *auto
		if err := call(client, "POST", "/register", entry, nil); err != nil {
			return err
		}
	}
	if inputs.Portal {
		target := "/"
		if len(inputs.Entries) > 0 && inputs.FolderPrefix != "" {
			target = inputs.FolderPrefix
		}
		openURL = fmt.Sprintf("http://localhost:%d%s", *port, (&url.URL{Path: target}).EscapedPath())
		fmt.Println(openURL)
	}
	if *web || (started && !*noOpen) {
		if err := exec.Command("open", openURL).Run(); err != nil {
			return fmt.Errorf("URL は公開済みですがブラウザを開けません: %w", err)
		}
	}

	return nil
}

func flagVisited(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}
func stateDir(port int) (string, error) {
	base := os.Getenv("SERVE_STATE_DIR")
	if base == "" {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(base, "serve-cli")
	}
	dir := filepath.Join(base, strconv.Itoa(port))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}
func controlClient(dir string) *http.Client {
	return &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "control.sock"))
	}}}
}
func unavailable(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}
func call(c *http.Client, method, path string, input, output any) error {
	var b bytes.Buffer
	if input != nil {
		if err := json.NewEncoder(&b).Encode(input); err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, "http://unix"+path, &b)
	if err != nil {
		return err
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("%s", strings.TrimSpace(string(data)))
	}
	if output != nil {
		return json.NewDecoder(res.Body).Decode(output)
	}
	return nil
}
func startDaemon(dir string, cfg config, client *http.Client, restore string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	args := []string{"--daemon", "--port", strconv.Itoa(cfg.Port), "--idle-timeout", cfg.Idle.String()}
	if restore != "" {
		args = append(args, "--restore", restore)
	}
	if cfg.ExitOnClose {
		args = append(args, "--exit-on-close")
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for i := 0; i < 100; i++ {
		select {
		case err := <-done:
			data, _ := os.ReadFile(filepath.Join(dir, "server.log"))
			return fmt.Errorf("起動失敗: %v: %s", err, data)
		default:
		}
		var s status
		if call(client, "GET", "/status", nil, &s) == nil {
			return nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return fmt.Errorf("起動待ちがタイムアウトしました: %s", filepath.Join(dir, "server.log"))
}
