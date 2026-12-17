package serve

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fswatcher/fswatcher"
)

const directoryEvents = fswatcher.Create | fswatcher.Remove | fswatcher.Rename

func directoryPrefix(prefix, dir string) string {
	if dir == "." {
		return prefix
	}
	return prefix + dir + "/"
}

func (s *server) watchedPrefixesLocked() []string {
	prefixes := make([]string, 0)
	for _, m := range s.mounts {
		for dir := range m.Directories {
			prefix := directoryPrefix(m.Prefix, dir)
			if !slices.ContainsFunc(s.blocked, func(rule string) bool { return blockedRoute(prefix, rule) }) {
				prefixes = append(prefixes, prefix)
			}
		}
	}
	slices.Sort(prefixes)
	return slices.Compact(prefixes)
}

func (s *server) folderWatchedLocked(prefix string) bool {
	return slices.ContainsFunc(s.watchedPrefixesLocked(), func(watch string) bool {
		return strings.HasPrefix(watch, prefix)
	})
}

func (m mount) watches(p page) bool {
	if !pageUsesMount(p, m.Dir, m.Prefix) {
		return false
	}
	for dir, filter := range m.Directories {
		name, inside := strings.CutPrefix(p.Route, directoryPrefix(m.Prefix, dir))
		if inside && (len(filter.Patterns) == 0 || (!strings.Contains(name, "/") && filter.Allows(name))) {
			return true
		}
	}
	return false
}

// Scan through the same pinned root used to serve requests.
func (m mount) directoryFiles(dir string, filter *fileFilter, watch func(string)) []string {
	info, err := m.Root.Stat(".")
	if err != nil {
		return nil
	}
	current, err := os.Stat(m.Dir)
	if err != nil || !os.SameFile(info, current) {
		return nil
	}
	for parent := dir; parent != "."; parent = path.Dir(parent) {
		info, err := m.Root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return nil
		}
	}
	var files []string
	_ = fs.WalkDir(m.Root.FS(), dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if name != dir && len(filter.Patterns) > 0 {
				return fs.SkipDir
			}
			if watch != nil {
				watch(filepath.Join(m.Dir, filepath.FromSlash(name)))
			}
		}
		if entry.Type().IsRegular() && previewFile(name) && filter.Allows(name) {
			files = append(files, name)
		}
		return nil
	})
	return files
}

func (s *server) watchDirectories() {
	watcher, err := fswatcher.NewWatcher()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ディレクトリの変更通知を開始できません: %v\n", err)
		return
	}
	defer watcher.Close()
	watched := make(map[string]os.FileInfo)
	var changes <-chan time.Time
	s.requestDirectoryScan()
	for {
		select {
		case <-s.stop:
			return
		case <-s.directoryChanges:
			s.scanWatchedDirectories(watcher, watched)
		case _, ok := <-watcher.Events:
			if !ok {
				return
			}
			if changes == nil {
				changes = time.After(100 * time.Millisecond)
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			fmt.Fprintf(os.Stderr, "ディレクトリの変更通知: %v\n", err)
			if changes == nil {
				changes = time.After(100 * time.Millisecond)
			}
		case <-changes:
			changes = nil
			s.scanWatchedDirectories(watcher, watched)
		}
	}
}

func (s *server) requestDirectoryScan() {
	select {
	case s.directoryChanges <- struct{}{}:
	default:
	}
}

func (s *server) scanWatchedDirectories(watcher *fswatcher.Watcher, watched map[string]os.FileInfo) {
	// Drop moved watches before adding their new paths. On Linux, both
	// paths can otherwise refer to the same inotify watch descriptor.
	for dir, previous := range watched {
		if info, err := os.Lstat(dir); err != nil || !os.SameFile(info, previous) {
			_ = watcher.Remove(dir)
			delete(watched, dir)
		}
	}
	active := make(map[string]bool)
	s.syncDirectories(func(dir string) {
		if active[dir] {
			return
		}
		active[dir] = true
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return
		}
		// The backend can drop a registration when its watched root changes.
		err = watcher.Add(dir, directoryEvents)
		if err == nil || errors.Is(err, fswatcher.ErrAlreadyAdded) {
			watched[dir] = info
		} else if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "ディレクトリ %s の変更通知を開始できません: %v\n", dir, err)
		}
	})
	for dir := range watched {
		if !active[dir] {
			_ = watcher.Remove(dir)
			delete(watched, dir)
		}
	}
}

func (s *server) syncDirectories(watch func(string)) {
	s.directoryScan.Lock()
	defer s.directoryScan.Unlock()
	s.mu.Lock()
	mounts := slices.Clone(s.mounts)
	s.mu.Unlock()

	type scan struct {
		mount
		dir   string
		files []string
	}
	var scans []scan
	for _, m := range mounts {
		for dir, filter := range m.Directories {
			scans = append(scans, scan{m, dir, m.directoryFiles(dir, filter, watch)})
		}
	}
	if len(scans) == 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, scan := range scans {
		for _, name := range scan.files {
			route := scan.Prefix + name
			if _, exists := s.pages[route]; exists || !validPreviewRoute(route) {
				continue
			}
			m := s.mountForRouteLocked(route)
			if m == nil || m.Root != scan.Root || m.Directories[scan.dir] != scan.Directories[scan.dir] {
				continue
			}
			if m.RootFilesStopped && !strings.Contains(name, "/") {
				continue
			}
			if s.discoveryBlockedLocked(route, name, m.Root) {
				continue
			}
			s.invalidateUndoLocked(route)
			s.pages[route] = page{
				Path: filepath.Join(m.Dir, filepath.FromSlash(name)), Root: m.Dir, MountPrefix: m.Prefix, Route: route,
				URL: fmt.Sprintf("http://localhost:%d%s", s.cfg.Port, (&url.URL{Path: route}).EscapedPath()),
			}
			changed = true
		}
	}
	missing := publicationTree(s.pages, func(route string) bool {
		p := s.pages[route]
		return slices.ContainsFunc(s.mounts, func(m mount) bool { return m.watches(p) }) && missingPage(p)
	})
	removed := s.removePublicationsLocked(missing, nil)
	if changed && removed.Removed == 0 {
		s.notifyPagesLocked()
	}
}

func (s *server) rememberBlockedFileLocked(route string, info os.FileInfo) {
	if id, ok := identifyFile(info); ok {
		if s.blockedFiles == nil {
			s.blockedFiles = make(map[string]fileIdentity)
		}
		s.blockedFiles[route] = id
	}
}

// An exact stop applies to the same file even after edits, while a stopped
// directory continues to block its entire URL subtree.
func (s *server) discoveryBlockedLocked(route, name string, root *os.Root) bool {
	for _, rule := range s.blocked {
		if rule != route && blockedRoute(route, rule) {
			return true
		}
	}
	index := slices.Index(s.blocked, route)
	if index < 0 {
		return false
	}
	previous, known := s.blockedFiles[route]
	if !known {
		return true
	}
	info, err := root.Lstat(filepath.FromSlash(name))
	if err != nil || !info.Mode().IsRegular() {
		return true
	}
	current, ok := identifyFile(info)
	if !ok || current == previous {
		return true
	}
	s.blocked = slices.Delete(s.blocked, index, index+1)
	delete(s.blockedFiles, route)
	return false
}
