package serve

import (
	"os"
	"path/filepath"
	"strings"
)

func missingPage(p page) bool {
	info, err := os.Stat(p.Path)
	return os.IsNotExist(err) || (err == nil && !info.Mode().IsRegular())
}
func pageUsesMount(p page, dir, prefix string) bool {
	if p.Root != "" {
		return p.Root == dir && p.MountPrefix == prefix
	}
	return filepath.Dir(p.Path) == dir && strings.HasPrefix(p.Route, prefix)
}
func (s *server) pruneMissing() {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected := publicationTree(s.pages, func(route string) bool { return missingPage(s.pages[route]) })
	s.removePublicationsLocked(selected, nil)
}
func pruneRestartState(state *restartState) {
	pages := make(map[string]page, len(state.Pages))
	for _, p := range state.Pages {
		pages[p.Route] = p
	}
	selected := publicationTree(pages, func(route string) bool { return missingPage(pages[route]) })
	kept := make([]page, 0, len(state.Pages))
	for _, p := range state.Pages {
		if _, drop := selected[p.Route]; !drop {
			kept = append(kept, p)
		}
	}
	state.Pages = kept
	mounts := state.Mounts[:0]
	for _, m := range state.Mounts {
		if info, err := os.Stat(m.Dir); len(m.Directories) > 0 && err == nil && info.IsDir() {
			mounts = append(mounts, m)
			continue
		}
		for _, p := range state.Pages {
			if pageUsesMount(p, m.Dir, m.Prefix) {
				mounts = append(mounts, m)
				break
			}
		}
	}
	state.Mounts = mounts
}
