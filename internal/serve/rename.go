package serve

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var errRenameTarget = errors.New("名前を変更できる公開元が見つかりません")
var errRenameConflict = errors.New("変更先の名前または公開先はすでに使用されています")
var errRenameVersion = errors.New("外部で変更されました。編集内容をコピーしてから再読み込みしてください")

type renameResult struct {
	URL         string
	Version     string   `json:",omitempty"`
	Unpublished []string `json:",omitempty"`
}

func (s *server) renameHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Rename") != "1" {
		http.Error(w, "origin mismatch", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	s.renameRequest(w, query.Get("page"), query.Get("name"), nil)
}

func (s *server) renameRequest(w http.ResponseWriter, route, name string, version *string) {
	folder := strings.HasSuffix(route, "/")
	if !strings.HasPrefix(route, "/") || !fs.ValidPath(strings.TrimSuffix(strings.TrimPrefix(route, "/"), "/")) ||
		route == "/" || strings.HasPrefix(route, "/__serve/") ||
		!fs.ValidPath(name) || name == "." || strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\\x00\r\n") ||
		(folder && (version != nil || name == "__serve")) || (!folder && !previewFile(name)) {
		http.Error(w, "有効な名前を指定してください（ファイルは HTML / Markdown / JSON / CSV / TXT / LOG）", http.StatusBadRequest)
		return
	}
	result, err := s.renameItem(route, name, folder, version, "")
	switch {
	case err == nil:
		writeJSON(w, result)
	case errors.Is(err, errRenameTarget):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, errRenameVersion):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, errRenameConflict), errors.Is(err, fs.ErrExist):
		http.Error(w, errRenameConflict.Error(), http.StatusConflict)
	default:
		http.Error(w, "名前を変更できませんでした。公開元と書き込み権限を確認してください", http.StatusConflict)
	}
}

func renamedSourceVersion(m *mount, source, destination, version string) (string, error) {
	rel, _ := filepath.Rel(m.Dir, source)
	file, err := m.Root.Open(rel)
	if err != nil {
		return "", errRenameVersion
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, editLimit+1))
	if err != nil || len(raw) > editLimit || sourceVersion(source, raw) != version {
		return "", errRenameVersion
	}
	return sourceVersion(destination, raw), nil
}

func (s *server) renameSourceLocked(route string, folder bool) (*mount, string, error) {
	if folder {
		published := s.folderWatchedLocked(route)
		for candidate := range s.pages {
			if strings.HasPrefix(candidate, route) {
				published = true
				break
			}
		}
		if published {
			if m := s.mountForRouteLocked(route); m != nil {
				rel := strings.TrimSuffix(strings.TrimPrefix(route, m.Prefix), "/")
				return m, filepath.Join(m.Dir, filepath.FromSlash(rel)), nil
			}
		}
	} else if p, ok := s.pages[route]; ok {
		for i := range s.mounts {
			m := &s.mounts[i]
			if pageUsesMount(p, m.Dir, m.Prefix) {
				return m, p.Path, nil
			}
		}
	}
	return nil, "", errRenameTarget
}

// Open the actual parent of a registered source and verify the entry against
// its pinned publication root before renaming it. A mount root itself can move.
func openRenameParent(m *mount, source string, folder bool) (*os.File, error) {
	rel, inside := relativeWithin(m.Dir, source)
	if !inside || source == filepath.Dir(source) {
		return nil, errRenameTarget
	}
	rootPath, err := filepath.EvalSymlinks(m.Dir)
	if err != nil {
		return nil, errRenameTarget
	}
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil || resolved != filepath.Join(rootPath, rel) {
		return nil, errRenameTarget
	}
	info, err := m.Root.Lstat(rel)
	if err != nil || (folder && !info.IsDir()) || (!folder && !info.Mode().IsRegular()) {
		return nil, errRenameTarget
	}
	parent, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	current, err := parent.Lstat(filepath.Base(resolved))
	if err != nil || !os.SameFile(info, current) {
		return nil, errRenameTarget
	}
	return parent.Open(".")
}

type routeRename struct{ from, to string }

func (move routeRename) apply(route string) string {
	if move.from != "" && blockedRoute(route, move.from) {
		return move.to + strings.TrimPrefix(route, move.from)
	}
	return route
}

func renameMounts(mounts []mount, owner, dest *mount, source, destination string, target routeRename, folder bool, movePath func(string) string) ([]mount, map[string]routeRename, error) {
	nextMounts := slices.Clone(mounts)
	moves := make(map[string]routeRename, len(mounts))
	prefixes := make(map[string]bool, len(mounts))
	transfer := owner != dest && source != owner.Dir
	for i, m := range mounts {
		next := &nextMounts[i]
		next.Dir = movePath(m.Dir)
		if folder && (next.Dir != m.Dir || m.Dir == source) {
			next.Prefix = target.apply(m.Prefix)
			moves[m.Prefix] = routeRename{m.Prefix, next.Prefix}
		} else if transfer && m.Prefix == owner.Prefix {
			moves[m.Prefix] = target
		} else if rel, inside := relativeWithin(m.Dir, source); inside {
			if _, ok := relativeWithin(m.Dir, destination); !ok {
				return nil, nil, errRenameConflict
			}
			newRel, _ := filepath.Rel(m.Dir, destination)
			move := routeRename{m.Prefix + filepath.ToSlash(rel), m.Prefix + filepath.ToSlash(newRel)}
			if folder {
				move.from += "/"
				move.to += "/"
				next.Directories = make(map[string]*fileFilter, len(m.Directories))
				for dir, filter := range m.Directories {
					key := dir
					if dir != "." {
						key = strings.TrimSuffix(strings.TrimPrefix(move.apply(directoryPrefix(m.Prefix, dir)), m.Prefix), "/")
					}
					next.Directories[key] = filter
				}
			}
			moves[m.Prefix] = move
		}
		if prefixes[next.Prefix] {
			return nil, nil, errRenameConflict
		}
		prefixes[next.Prefix] = true
	}
	if transfer && folder {
		if err := transferWatches(nextMounts, owner, dest, target); err != nil {
			return nil, nil, err
		}
	}
	return nextMounts, moves, nil
}

func (s *server) renameItem(route, name string, folder bool, version *string, moveDir string) (renameResult, error) {
	// Keep an in-flight directory scan from publishing names it saw before the move.
	s.directoryScan.Lock()
	defer s.directoryScan.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	owner, source, err := s.renameSourceLocked(route, folder)
	if err != nil {
		return renameResult{}, err
	}
	parent, err := openRenameParent(owner, source, folder)
	if err != nil {
		return renameResult{}, err
	}
	defer parent.Close()
	destination := filepath.Join(filepath.Dir(source), name)
	dest := owner
	targetParent := parent
	if moveDir != "" {
		dest = s.mountForRouteLocked(moveDir)
		name = filepath.Base(source)
		targetParent, destination, err = s.moveParentLocked(owner, dest, source, route, moveDir)
		if err != nil {
			return renameResult{}, err
		}
		defer targetParent.Close()
	}
	result := renameResult{}
	if version != nil {
		result.Version, err = renamedSourceVersion(owner, source, destination, *version)
		if err != nil {
			return renameResult{}, err
		}
	}
	if destination == source && (!folder || path.Base(route) == name) {
		result.URL = (&url.URL{Path: route}).EscapedPath()
		return result, nil
	}
	movePath := func(filename string) string {
		if filename == source {
			return destination
		}
		if folder {
			if rel, inside := relativeWithin(source, filename); inside {
				return filepath.Join(destination, rel)
			}
		}
		return filename
	}

	target := routeRename{route, path.Join(path.Dir(strings.TrimSuffix(route, "/")), name)}
	if moveDir != "" {
		target.to = moveDir + name
	}
	if folder {
		target.to += "/"
	}
	nextMounts, moves, err := renameMounts(s.mounts, owner, dest, source, destination, target, folder, movePath)
	if err != nil {
		return renameResult{}, err
	}
	if moveDir != "" && folder {
		constrainMovedWatches(nextMounts, dest, target.to)
	}
	moveRoute := func(candidate string) string {
		if m := s.mountForRouteLocked(candidate); m != nil {
			return moves[m.Prefix].apply(candidate)
		}
		return candidate
	}
	movePage := func(p page) page {
		for i, m := range s.mounts {
			if pageUsesMount(p, m.Dir, m.Prefix) {
				p.Path = movePath(p.Path)
				p.Root, p.MountPrefix = nextMounts[i].Dir, nextMounts[i].Prefix
				if nextRoute := moves[m.Prefix].apply(p.Route); nextRoute != p.Route {
					if owner != dest && m.Prefix == owner.Prefix && source != owner.Dir {
						p.Root, p.MountPrefix = dest.Dir, dest.Prefix
					}
					p.Route = nextRoute
					p.URL = fmt.Sprintf("http://localhost:%d%s", s.cfg.Port, (&url.URL{Path: nextRoute}).EscapedPath())
				}
				break
			}
		}
		return p
	}

	nextPages := make(map[string]page, len(s.pages))
	redirects := make(map[string]string)
	for oldRoute, p := range s.pages {
		next := movePage(p)
		if _, exists := nextPages[next.Route]; exists {
			return renameResult{}, errRenameConflict
		}
		if next.Route != oldRoute {
			redirects[oldRoute] = next.Route
			for _, rule := range s.blocked {
				if blockedRoute(next.Route, rule) && !blockedRoute(oldRoute, rule) && moveRoute(rule) == rule {
					return renameResult{}, errRenameConflict
				}
			}
		} else if folder && route != target.to && (strings.HasPrefix(oldRoute, route) || strings.HasPrefix(oldRoute, target.to)) {
			return renameResult{}, errRenameConflict
		}
		nextPages[next.Route] = next
	}
	if folder {
		for _, watch := range s.watchedPrefixesLocked() {
			next := moveRoute(watch)
			if route != target.to && (strings.HasPrefix(watch, route) || strings.HasPrefix(watch, target.to)) && next == watch {
				return renameResult{}, errRenameConflict
			}
			for _, rule := range s.blocked {
				if next != watch && blockedRoute(next, rule) && moveRoute(rule) == rule {
					return renameResult{}, errRenameConflict
				}
			}
		}
	}
	if moveDir != "" {
		for old := range s.pages {
			if !blockedRoute(old, route) {
				continue
			}
			next := target.apply(old)
			if !dest.publishAfterMove(next) {
				delete(nextPages, next)
				redirects[old] = "/"
				result.Unpublished = append(result.Unpublished, (&url.URL{Path: old}).EscapedPath())
			}
		}
	}
	for key, p := range nextPages {
		if nextParent, ok := redirects[p.ParentRoute]; ok {
			if nextParent == "/" {
				nextParent = ""
			}
			p.ParentRoute = nextParent
			nextPages[key] = p
		}
	}

	if destination != source {
		if err := renameExclusive(parent, filepath.Base(source), targetParent, name); err != nil {
			return renameResult{}, err
		}
	}
	nextBlockedFiles := make(map[string]fileIdentity, len(s.blockedFiles))
	for i, rule := range s.blocked {
		next := moveRoute(rule)
		s.blocked[i] = next
		if id, ok := s.blockedFiles[rule]; ok {
			nextBlockedFiles[next] = id
		}
	}
	s.blockedFiles = nextBlockedFiles
	for token, item := range s.pendingUndo {
		if moveRoute(item.target) != item.target || slices.ContainsFunc(item.pages, func(p page) bool {
			return movePage(p) != p || redirects[p.ParentRoute] != ""
		}) {
			delete(s.pendingUndo, token)
		}
	}
	for c := range s.clients {
		if c.revoked {
			continue
		}
		next := redirects[c.route]
		if next == "" && folder && strings.HasSuffix(c.route, "/") {
			next = moveRoute(c.route)
			if next != c.route && len(result.Unpublished) > 0 && !hasPublishedFolder(nextPages, nextMounts, next) {
				next = "/"
			}
		}
		if next != "" && next != c.route {
			c.redirect = (&url.URL{Path: next}).EscapedPath()
			c.revoked = true
			c.removed <- struct{}{}
		}
	}
	s.mounts, s.pages = nextMounts, nextPages
	s.lastActive = time.Now()
	s.requestDirectoryScan()
	s.notifyPagesLocked()
	result.URL = (&url.URL{Path: target.to}).EscapedPath()
	return result, nil
}
