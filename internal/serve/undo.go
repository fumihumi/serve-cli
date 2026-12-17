package serve

import (
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
)

type closedItem struct {
	target  string
	pages   []page
	expires time.Time
}

type closeResult struct {
	Removed int
	Undo    string
}

// Only sidebar/contents actions get a short-lived undo token. The browser
// cannot supply filesystem paths or change the original URL on restore.
func (s *server) closeNavigationItem(target string) closeResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected := publicationTree(s.pages, func(route string) bool { return blockedRoute(route, target) })
	item := closedItem{target: target}
	for _, p := range selected {
		item.pages = append(item.pages, p)
	}
	if len(item.pages) == 0 && !(strings.HasSuffix(target, "/") && s.folderWatchedLocked(target)) {
		return closeResult{}
	}
	s.removePublicationsLocked(selected, []string{target})
	token := rand.Text()
	if s.pendingUndo == nil {
		s.pendingUndo = make(map[string]closedItem)
	}
	// Allow a little network latency beyond the 15-second notification.
	const ttl = 20 * time.Second
	item.expires = time.Now().Add(ttl)
	s.pendingUndo[token] = item
	time.AfterFunc(ttl, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.pendingUndo, token)
	})
	return closeResult{len(item.pages), token}
}

func (s *server) undoClose(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.pendingUndo[token]
	if !ok || !time.Now().Before(item.expires) {
		return errors.New("元に戻せる時間を過ぎました")
	}
	conflict := errors.New("公開先が変更されたため、元に戻せません")
	block := slices.Index(s.blocked, item.target)
	if block < 0 {
		return conflict
	}

	restoring := make(map[string]bool, len(item.pages))
	for _, p := range item.pages {
		restoring[p.Route] = true
	}
	for _, p := range item.pages {
		if p.ParentRoute != "" && !restoring[p.ParentRoute] {
			if _, exists := s.pages[p.ParentRoute]; !exists {
				return conflict
			}
		}
	}
	// Prepare every missing mount before publishing any of the pages.
	roots := make(map[string]mount)
	for _, m := range s.mounts {
		roots[m.Prefix] = m
	}
	var opened []mount
	defer func() {
		for _, m := range opened {
			m.Root.Close()
		}
	}()
	missing := errors.New("公開元のファイルを確認できませんでした")
	for _, p := range item.pages {
		if _, used := s.pages[p.Route]; used {
			return conflict
		}
		for i, rule := range s.blocked {
			if i != block && blockedRoute(p.Route, rule) {
				return conflict
			}
		}
		m, exists := roots[p.MountPrefix]
		if !exists {
			root, err := os.OpenRoot(p.Root)
			if err != nil {
				return missing
			}
			m = mount{Dir: p.Root, Prefix: p.MountPrefix, Root: root}
			opened = append(opened, m)
			roots[m.Prefix] = m
		}
		if m.Dir != p.Root {
			return conflict
		}
		name, inside := relativeWithin(m.Dir, p.Path)
		if !inside {
			return missing
		}
		info, err := m.Root.Stat(name)
		if err != nil || !info.Mode().IsRegular() {
			return missing
		}
	}
	s.mounts = append(s.mounts, opened...)
	opened = nil
	s.blocked = slices.Delete(s.blocked, block, block+1)
	delete(s.blockedFiles, item.target)
	for _, p := range item.pages {
		s.pages[p.Route] = p
	}
	delete(s.pendingUndo, token)
	s.requestDirectoryScan()
	s.notifyPagesLocked()
	return nil
}
