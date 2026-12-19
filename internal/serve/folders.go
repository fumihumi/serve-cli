package serve

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type folderRequest struct {
	Prefix string
	Route  string
	ID     string
	Only   string `json:",omitempty"`
}
type folderResult struct{ Removed int }

func normalizeFolder(value string) (string, error) {
	prefix := "/" + strings.Trim(value, "/") + "/"
	if prefix == "//" || strings.ContainsAny(prefix, "?#%\\") || strings.Contains(prefix, "//") || strings.HasPrefix(prefix, "/__serve/") {
		return "", fmt.Errorf("フォルダ名は preview のような URL パスで指定してください")
	}
	for _, part := range strings.Split(prefix, "/") {
		if part == "." || part == ".." {
			return "", fmt.Errorf("フォルダ名に . や .. は指定できません")
		}
	}
	return prefix, nil
}
func blockedRoute(route, rule string) bool {
	if strings.HasSuffix(rule, "/") {
		return strings.HasPrefix(route, rule)
	}
	return route == rule
}
func stopFolder(dir string, client *http.Client, value string) error {
	route := "/" + strings.TrimPrefix(value, "/")
	if validPreviewRoute(route) {
		return stopPublication(dir, client, folderRequest{Route: route})
	}
	prefix, err := normalizeFolder(value)
	if err != nil {
		return err
	}
	return stopPublication(dir, client, folderRequest{Prefix: prefix})
}
func stopGroupID(dir string, client *http.Client, id string) error {
	return stopPublication(dir, client, folderRequest{ID: id})
}
func stopPublication(dir string, client *http.Client, req folderRequest) error {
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
	if err = call(client, "GET", "/status", nil, &current); err != nil {
		if unavailable(err) {
			fmt.Println("停止中")
			return nil
		}
		return err
	}
	if !current.FolderRemoval || (req.ID != "" && !current.GroupRemoval) {
		return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
	}
	endpoint := "/remove"
	if req.Only != "" {
		if !current.FormatRemoval {
			return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
		}
		endpoint = "/remove-format"
	}
	var result folderResult
	if err = call(client, "POST", endpoint, req, &result); err != nil {
		return err
	}
	label := req.Prefix
	if req.Route != "" {
		label = req.Route
	}
	if req.ID != "" {
		label = "ID=" + req.ID
	}
	fmt.Printf("%s の公開を解除しました（%d ファイル）\n", label, result.Removed)
	return nil
}
func (s *server) removeFolder(prefix string) folderResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected := publicationTree(s.pages, func(route string) bool { return strings.HasPrefix(route, prefix) })
	s.stopDirectoryWatchesLocked(prefix)
	return s.removePublicationsLocked(selected, []string{prefix})
}

func (s *server) removeFolderFormats(prefix string, filter fileFilter) folderResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected := make(map[string]page)
	for route, p := range s.pages {
		if strings.HasPrefix(route, prefix) && filter.Allows(p.Path) {
			selected[route] = p
		}
	}
	for route, p := range s.pages {
		if _, removedParent := selected[p.ParentRoute]; removedParent {
			p.ParentRoute = ""
			s.pages[route] = p
		}
	}
	return s.removePublicationsLocked(selected, slices.Sorted(maps.Keys(selected)))
}

// Drop scopes wholly contained in a stopped folder. A blocked URL prefix also
// prevents discovery below that folder when a wider directory remains watched.
func (s *server) stopDirectoryWatchesLocked(prefix string) {
	for i := range s.mounts {
		m := &s.mounts[i]
		directories := maps.Clone(m.Directories)
		maps.DeleteFunc(directories, func(dir string, _ *fileFilter) bool {
			return strings.HasPrefix(directoryPrefix(m.Prefix, dir), prefix)
		})
		m.Directories = directories
	}
	s.requestDirectoryScan()
}

func (s *server) removeRoute(target string) folderResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.pages[target]; !exists {
		return folderResult{}
	}
	selected := publicationTree(s.pages, func(route string) bool { return route == target })
	return s.removePublicationsLocked(selected, []string{target})
}

func (s *server) removeGroup(id string) (folderResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range groupStatus(s.snapshotLocked()) {
		if g.ID != id {
			continue
		}
		routes := map[string]bool{}
		blocks := []string{}
		for _, p := range g.Pages {
			routes[p.Route] = true
			blocks = append(blocks, p.Route)
		}
		if g.Prefix == "/" {
			if m := s.mountForRouteLocked("/"); m != nil && m.Dir == g.Source && len(m.Directories) > 0 {
				m.RootFilesStopped = true
			}
		} else {
			other := false
			for route := range s.pages {
				if strings.HasPrefix(route, g.Prefix) && !routes[route] {
					other = true
					break
				}
			}
			if !other {
				blocks = []string{g.Prefix}
				s.stopDirectoryWatchesLocked(g.Prefix)
			}
		}
		selected := publicationTree(s.pages, func(route string) bool { return routes[route] })
		return s.removePublicationsLocked(selected, blocks), nil
	}
	return folderResult{}, fmt.Errorf("公開 ID %q が見つかりません。serve status で確認してください", id)
}

// The caller holds s.mu. Exact rules revoke root files without blocking the portal.
func (s *server) removeMatching(matches func(string) bool, blocks []string) folderResult {
	result := folderResult{}
	for route := range s.pages {
		if matches(route) {
			delete(s.pages, route)
			result.Removed++
		}
	}
	if result.Removed == 0 && len(blocks) == 0 {
		return result
	}
	for _, rule := range blocks {
		if !slices.Contains(s.blocked, rule) {
			s.blocked = append(s.blocked, rule)
		}
	}
	s.closeUnusedMountsLocked()
	s.saveSessionLocked()
	for c := range s.clients {
		removed := matches(c.route)
		for _, rule := range blocks {
			if blockedRoute(c.route, rule) {
				removed = true
			}
		}
		if !removed && c.route != "/" && strings.HasSuffix(c.route, "/") {
			alive := s.folderWatchedLocked(c.route)
			for route := range s.pages {
				if strings.HasPrefix(route, c.route) {
					alive = true
					break
				}
			}
			if !alive {
				removed = true
			}
		}
		if removed {
			c.revoked = true
			select {
			case c.removed <- struct{}{}:
			default:
			}
		}
		select {
		case c.pages <- struct{}{}:
		default:
		}
	}
	return result
}

func (s *server) closeUnusedMountsLocked() {
	kept := s.mounts[:0]
	for _, m := range s.mounts {
		used := len(m.Directories) > 0
		if !used {
			for _, p := range s.pages {
				if pageUsesMount(p, m.Dir, m.Prefix) {
					used = true
					break
				}
			}
		}
		if used {
			kept = append(kept, m)
		} else {
			_ = m.Root.Close()
		}
	}
	s.mounts = kept
}
