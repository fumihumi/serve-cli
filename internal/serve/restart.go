package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type savedMount struct {
	Dir              string
	Prefix           string
	Directories      map[string]*fileFilter `json:",omitempty"`
	RootFilesStopped bool                   `json:",omitempty"`
}
type restartState struct {
	Mounts       []savedMount
	Pages        []page
	Blocked      []string
	BlockedFiles map[string]fileIdentity `json:",omitempty"`
}

func recoverServer(dir string, client *http.Client, port int, fromCache bool) error {
	lock, err := os.OpenFile(filepath.Join(dir, "startup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	var current status
	err = call(client, "GET", "/status", nil, &current)
	if fromCache {
		if err == nil {
			return fmt.Errorf("サーバーはすでに起動しています")
		}
		if !unavailable(err) {
			return err
		}
		return restoreCached(dir, client, port)
	}
	if err != nil {
		if unavailable(err) {
			return fmt.Errorf("サーバーは停止中です。ファイルを指定して起動してください")
		}
		return err
	}
	idle, err := time.ParseDuration(current.Idle)
	if err != nil {
		return fmt.Errorf("終了猶予の取得に失敗しました: %w", err)
	}
	// Recover mount order from routes, including older servers without a restart API.
	state := restartState{Pages: current.Pages, Mounts: current.Mounts, Blocked: current.Blocked, BlockedFiles: current.BlockedFiles}
	seen := map[string]bool{}
	if len(state.Mounts) == 0 {
		for _, p := range current.Pages {
			prefix := strings.TrimSuffix(p.Route, filepath.Base(p.Path))
			if seen[prefix] {
				continue
			}
			seen[prefix] = true
			root, err := os.OpenRoot(filepath.Dir(p.Path))
			if err != nil {
				return fmt.Errorf("再起動前の公開ディレクトリ確認: %w", err)
			}
			_ = root.Close()
			state.Mounts = append(state.Mounts, savedMount{Dir: filepath.Dir(p.Path), Prefix: prefix})
		}
	}
	migrateNamedFiles(&state, current.Port)
	pruneRestartState(&state)
	for _, m := range state.Mounts {
		root, err := os.OpenRoot(m.Dir)
		if err != nil {
			return fmt.Errorf("再起動前の公開ディレクトリ確認: %w", err)
		}
		_ = root.Close()
	}
	index := func(prefix string) int {
		if prefix == "/" {
			return 1
		}
		n, _ := strconv.Atoi(strings.Trim(prefix, "/"))
		return n
	}
	if !current.RootRegistration {
		sort.Slice(state.Mounts, func(i, j int) bool { return index(state.Mounts[i].Prefix) < index(state.Mounts[j].Prefix) })
	}
	file, err := os.CreateTemp(dir, "restart-*.json")
	if err != nil {
		return err
	}
	restore := file.Name()
	if err = json.NewEncoder(file).Encode(state); err != nil {
		file.Close()
		os.Remove(restore)
		return err
	}
	if err = file.Close(); err != nil {
		os.Remove(restore)
		return err
	}
	if err = call(client, "POST", "/stop", nil, nil); err != nil {
		os.Remove(restore)
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var s status
		if call(client, "GET", "/status", nil, &s) != nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("終了待ちがタイムアウトしました（復元情報: %s）", restore)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cfg := config{Port: current.Port, ExitOnClose: current.ExitOnClose, Idle: idle}
	if err = startDaemon(dir, cfg, client, restore); err != nil {
		return fmt.Errorf("再起動失敗: %w（復元情報: %s）", err, restore)
	}
	_ = os.Remove(restore)
	fmt.Printf("再起動しました（%d ファイルを復元）\n", len(state.Pages))
	return nil
}

func (s *server) restoreSession(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	var state restartState
	if err = json.Unmarshal(data, &state); err != nil {
		return err
	}
	migrateNamedFiles(&state, s.cfg.Port)
	pruneRestartState(&state)
	s.blocked = state.Blocked
	s.blockedFiles = state.BlockedFiles
	for _, m := range state.Mounts {
		root, err := os.OpenRoot(m.Dir)
		if err != nil {
			return err
		}
		s.mounts = append(s.mounts, mount{Dir: m.Dir, Prefix: m.Prefix, Root: root, Directories: m.Directories, RootFilesStopped: m.RootFilesStopped})
	}
	for _, p := range state.Pages {
		p.Tabs = 0
		p.State = ""
		s.pages[p.Route] = p
	}
	return nil
}

// Older releases published a named single file directly at the folder URL.
func migrateNamedFiles(state *restartState, port int) {
	seen := map[string]bool{}
	pages := make([]page, 0, len(state.Pages))
	for _, p := range state.Pages {
		if p.Route != "/" && strings.HasSuffix(p.Route, "/") {
			prefix := p.Route
			root := p.Root
			if root == "" {
				for _, m := range state.Mounts {
					if m.Prefix == prefix {
						root = m.Dir
						break
					}
				}
			}
			if root == "" {
				root = filepath.Dir(p.Path)
			}
			relative, ok := relativeWithin(root, p.Path)
			if ok {
				p.Root = root
				p.MountPrefix = prefix
				p.Route = prefix + filepath.ToSlash(relative)
				p.URL = fmt.Sprintf("http://localhost:%d%s", port, (&url.URL{Path: p.Route}).EscapedPath())
			}
		}
		if !seen[p.Route] {
			pages = append(pages, p)
			seen[p.Route] = true
		}
	}
	state.Pages = pages
}
