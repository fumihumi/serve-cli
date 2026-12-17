package serve

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

func validPreviewRoute(route string) bool {
	return strings.HasPrefix(route, "/") && !strings.HasPrefix(route, "/__serve/") &&
		fs.ValidPath(strings.TrimPrefix(route, "/")) && previewFile(route)
}

func (s *server) linkedPageHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Link") != "1" {
			http.Error(w, "origin mismatch", http.StatusForbidden)
			return
		}
	default:
		http.Error(w, "GET / POST only", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	route := r.URL.Query().Get("page")
	if !validPreviewRoute(route) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.pages[route]; exists {
		writeJSON(w, struct{ Published bool }{true})
		return
	}
	parent := r.URL.Query().Get("parent")
	if _, exists := s.pages[parent]; !exists {
		http.NotFound(w, r)
		return
	}
	m := s.mountForRouteLocked(route)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(route, m.Prefix)
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	info, err := m.Root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.publishLocked(page{
			Root: m.Dir, MountPrefix: m.Prefix, Path: filepath.Join(m.Dir, filepath.FromSlash(name)),
			Route: route, ParentRoute: parent,
			URL: fmt.Sprintf("http://localhost:%d%s", s.cfg.Port, (&url.URL{Path: route}).EscapedPath()),
		})
	}
	writeJSON(w, struct{ Published bool }{r.Method == http.MethodPost})
}

// The caller holds s.mu. Only the initial matches and their descendants are selected.
func publicationTree(pages map[string]page, matches func(string) bool) map[string]page {
	selected := make(map[string]page)
	children := make(map[string][]page)
	var queue []page
	for route, p := range pages {
		if matches(route) {
			selected[route] = p
			queue = append(queue, p)
		}
		children[p.ParentRoute] = append(children[p.ParentRoute], p)
	}
	for i := 0; i < len(queue); i++ {
		for _, child := range children[queue[i].Route] {
			if _, seen := selected[child.Route]; !seen {
				selected[child.Route] = child
				queue = append(queue, child)
			}
		}
	}
	return selected
}

func (s *server) removePublicationsLocked(selected map[string]page, blocks []string) folderResult {
	for _, route := range blocks {
		if p, exists := selected[route]; exists {
			if _, info, err := s.trashTargetLocked(p); err == nil {
				s.rememberBlockedFileLocked(route, info)
			}
		}
	}
	return s.removeMatching(func(route string) bool {
		_, included := selected[route]
		return included
	}, blocks)
}
