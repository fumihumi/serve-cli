package serve

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

var errMoveTarget = errors.New("移動先に指定できる別のフォルダを選んでください")

func validMoveRoute(route string) bool {
	if !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "/__serve/") || strings.ContainsAny(route, "\\\x00\r\n") {
		return false
	}
	name := strings.TrimSuffix(route[1:], "/")
	return route == "/" || (name != "." && fs.ValidPath(name))
}

func (s *server) moveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Move") != "1" {
		http.Error(w, "origin mismatch", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	route, dir := query.Get("page"), query.Get("directory")
	if route == "/" || !validMoveRoute(route) || !validMoveRoute(dir) || !strings.HasSuffix(dir, "/") {
		http.Error(w, "移動先が不正です", http.StatusBadRequest)
		return
	}
	if r.URL.Path == "/__serve/move-preview" {
		s.mu.Lock()
		_, source, err := s.renameSourceLocked(route, strings.HasSuffix(route, "/"))
		dest := s.mountForRouteLocked(dir)
		count := 0
		if err == nil && dest != nil {
			target := routeRename{route, dir + filepath.Base(source)}
			if strings.HasSuffix(route, "/") {
				target.to += "/"
			}
			for old := range s.pages {
				if blockedRoute(old, route) && !dest.publishAfterMove(target.apply(old)) {
					count++
				}
			}
		}
		s.mu.Unlock()
		writeJSON(w, struct{ Unpublished int }{count})
		return
	}
	result, err := s.renameItem(route, path.Base(route), strings.HasSuffix(route, "/"), nil, dir)
	switch {
	case err == nil:
		writeJSON(w, result)
	case errors.Is(err, syscall.EXDEV):
		http.Error(w, "異なるファイルシステムへの移動には対応していません", http.StatusConflict)
	case errors.Is(err, errRenameConflict), errors.Is(err, fs.ErrExist):
		http.Error(w, "移動先に同名の項目があります", http.StatusConflict)
	case errors.Is(err, errMoveTarget), errors.Is(err, errRenameTarget):
		http.Error(w, errMoveTarget.Error(), http.StatusConflict)
	default:
		http.Error(w, "移動できませんでした。フォルダと書き込み権限を確認してください", http.StatusConflict)
	}
}

// Resolve the drop folder through its own pinned root, not the source root.
func (s *server) moveParentLocked(owner, dest *mount, source, route, dir string) (*os.File, string, error) {
	if dest == nil || s.mountForRouteLocked(route) != owner || (strings.HasSuffix(route, "/") && strings.HasPrefix(dir, route)) {
		return nil, "", errMoveTarget
	}
	// A mount created for individual files does not publish its parent directory as a movable item.
	if source == owner.Dir && owner.Directories["."] == nil {
		return nil, "", errMoveTarget
	}
	if dir != dest.Prefix {
		m, _, err := s.renameSourceLocked(dir, true)
		if err != nil || m != dest {
			return nil, "", errMoveTarget
		}
	}
	rel := filepath.FromSlash(strings.TrimPrefix(dir, dest.Prefix))
	parent := filepath.Join(dest.Dir, rel)
	destination := filepath.Join(parent, filepath.Base(source))
	if _, inside := relativeWithin(source, parent); inside || destination == source || (source != owner.Dir && filepath.Base(source) != path.Base(route)) {
		return nil, "", errMoveTarget
	}
	if strings.HasPrefix(dir+filepath.Base(source)+"/", "/__serve/") {
		return nil, "", errMoveTarget
	}
	if existing := s.mountForRouteLocked(dir + filepath.Base(source) + "/"); existing != dest && !(existing == owner && source == owner.Dir) {
		return nil, "", errRenameConflict
	}
	pinned, err := dest.Root.Stat(".")
	if err != nil {
		return nil, "", errMoveTarget
	}
	currentRoot, err := os.Stat(dest.Dir)
	if err != nil || !os.SameFile(pinned, currentRoot) {
		return nil, "", errMoveTarget
	}
	for _, rule := range s.blocked {
		if blockedRoute(dir, rule) {
			return nil, "", errMoveTarget
		}
	}
	// Reject symlinks in every component, even links pointing inside the root.
	var info os.FileInfo
	current := "."
	for _, part := range strings.Split(strings.TrimSuffix(rel, "/"), "/") {
		current = filepath.Join(current, part)
		info, err = dest.Root.Lstat(current)
		if err != nil || !info.IsDir() {
			return nil, "", errMoveTarget
		}
	}
	handle, err := dest.Root.Open(current)
	if err != nil {
		return nil, "", err
	}
	opened, err := handle.Stat()
	if err != nil || !os.SameFile(info, opened) {
		handle.Close()
		return nil, "", errMoveTarget
	}
	return handle, destination, nil
}

// Find the closest recursive watch. Glob watches apply only to direct children.
func recursiveWatch(m *mount, route string) *fileFilter {
	var found *fileFilter
	longest := 0
	for dir, filter := range m.Directories {
		prefix := directoryPrefix(m.Prefix, dir)
		if len(filter.Patterns) == 0 && len(prefix) > longest && strings.HasPrefix(route, prefix) {
			found, longest = filter, len(prefix)
		}
	}
	return found
}

// Stage both maps before the filesystem operation so a failed move leaves the
// active watches untouched. Keep ancestor watches at the source.
func transferWatches(next []mount, owner, dest *mount, target routeRename) error {
	from := maps.Clone(owner.Directories)
	to := make(map[string]*fileFilter, len(dest.Directories))
	maps.Copy(to, dest.Directories)
	for dir, filter := range owner.Directories {
		prefix := directoryPrefix(owner.Prefix, dir)
		if !strings.HasPrefix(prefix, target.from) {
			continue
		}
		key := strings.TrimSuffix(strings.TrimPrefix(target.apply(prefix), dest.Prefix), "/")
		if _, exists := to[key]; exists {
			return errRenameConflict
		}
		to[key] = filter
		delete(from, dir)
	}
	// A destination registered through a single file may have no watcher.
	key := strings.TrimSuffix(strings.TrimPrefix(target.to, dest.Prefix), "/")
	if to[key] == nil && recursiveWatch(dest, target.to) == nil {
		if inherited := recursiveWatch(owner, target.from); inherited != nil {
			to[key] = inherited
		}
	}
	for i := range next {
		switch next[i].Prefix {
		case owner.Prefix:
			next[i].Directories = from
		case dest.Prefix:
			next[i].Directories = to
		}
	}
	return nil
}

// Use the destination's watches before adding any watches from the source.
// A match in any covering watch is sufficient, just as in a directory scan.
func (m *mount) publishAfterMove(route string) bool {
	covered := false
	for dir, f := range m.Directories {
		name, inside := strings.CutPrefix(route, directoryPrefix(m.Prefix, dir))
		if !inside || (len(f.Patterns) > 0 && strings.Contains(name, "/")) {
			continue
		}
		covered = true
		if f.Allows(name) {
			return true
		}
	}
	return !covered
}

// A carried watch must not republish files excluded by the destination on
// the next scan. Keep its glob and add the destination's format limits.
func constrainMovedWatches(mounts []mount, dest *mount, target string) {
	limit := recursiveWatch(dest, target)
	if limit == nil || len(limit.Include)+len(limit.Exclude) == 0 {
		return
	}
	for i, m := range mounts {
		var staged map[string]*fileFilter
		for dir, f := range m.Directories {
			if !strings.HasPrefix(directoryPrefix(m.Prefix, dir), target) {
				continue
			}
			if staged == nil {
				// Maps may still be shared with the live session.
				staged = maps.Clone(m.Directories)
				mounts[i].Directories = staged
			}
			next := *f
			next.Exclude = make(map[string]bool)
			maps.Copy(next.Exclude, f.Exclude)
			maps.Copy(next.Exclude, limit.Exclude)
			if len(limit.Include) > 0 {
				if len(f.Include) == 0 {
					next.Include = maps.Clone(limit.Include)
				} else {
					for kind := range f.Include {
						if !limit.Include[kind] {
							next.Exclude[kind] = true
						}
					}
				}
			}
			staged[dir] = &next
		}
	}
}

func hasPublishedFolder(pages map[string]page, mounts []mount, prefix string) bool {
	for route := range pages {
		if strings.HasPrefix(route, prefix) {
			return true
		}
	}
	for _, m := range mounts {
		for dir := range m.Directories {
			if strings.HasPrefix(directoryPrefix(m.Prefix, dir), prefix) {
				return true
			}
		}
	}
	return false
}
