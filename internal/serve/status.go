package serve

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type jsonPage struct {
	Path        string `json:"path"`
	URL         string `json:"url"`
	Route       string `json:"route"`
	ParentRoute string `json:"parent_route,omitempty"`
	Group       string `json:"group"`
	Tabs        int    `json:"tabs"`
	State       string `json:"state"`
}
type jsonGroup struct {
	ID          string `json:"id"`
	Prefix      string `json:"prefix"`
	Source      string `json:"source"`
	Files       int    `json:"files"`
	Tabs        int    `json:"tabs"`
	StopCommand string `json:"stop_command"`
}
type jsonWatch struct {
	Prefix           string   `json:"prefix"`
	Source           string   `json:"source"`
	Recursive        bool     `json:"recursive"`
	Patterns         []string `json:"patterns,omitempty"`
	Include          []string `json:"include,omitempty"`
	Exclude          []string `json:"exclude,omitempty"`
	RootFilesStopped bool     `json:"root_files_stopped,omitempty"`
}
type jsonStatus struct {
	Cached      bool        `json:"cached,omitempty"`
	Running     bool        `json:"running"`
	PID         int         `json:"pid"`
	Port        int         `json:"port"`
	ExitOnClose bool        `json:"exit_on_close"`
	Idle        string      `json:"idle_timeout"`
	Groups      []jsonGroup `json:"groups"`
	Pages       []jsonPage  `json:"pages"`
	Watches     []jsonWatch `json:"watches"`
}
type statusGroup struct {
	jsonGroup
	Pages []page
}

func pageGroup(s status, p page) (prefix, source string) {
	prefix, source = p.MountPrefix, p.Root
	if source == "" {
		for _, m := range s.Mounts {
			if strings.HasPrefix(p.Route, m.Prefix) && (prefix == "" || len(m.Prefix) > len(prefix)) {
				prefix, source = m.Prefix, m.Dir
			}
		}
	}
	if prefix == "" || prefix == "/" {
		prefix = "/"
		if i := strings.Index(strings.TrimPrefix(p.Route, "/"), "/"); i >= 0 {
			prefix = p.Route[:i+2]
			if source != "" {
				source = filepath.Join(source, strings.Trim(prefix, "/"))
			}
		}
	}
	if source == "" {
		source = filepath.Dir(p.Path)
		relativeDir := path.Dir(strings.TrimPrefix(p.Route, prefix))
		if relativeDir != "." {
			for range strings.Split(relativeDir, "/") {
				source = filepath.Dir(source)
			}
		}
	}
	return prefix, source
}
func shellWord(value string) string {
	safe := strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/_-.", r))
	}) < 0
	if safe && value != "" {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
func groupStatus(s status) []statusGroup {
	groups := make([]statusGroup, 0)
	indices := map[string]int{}
	for _, p := range s.Pages {
		prefix, source := pageGroup(s, p)
		index, exists := indices[prefix]
		if !exists {
			index = len(groups)
			indices[prefix] = index
			digest := sha256.Sum256([]byte(prefix + "\x00" + source))
			id := fmt.Sprintf("g-%x", digest[:4])
			command := "serve stop " + shellWord(strings.Trim(prefix, "/"))
			if prefix == "/" {
				command = "serve stop --id " + id
			}
			if s.Port != 8787 {
				command = fmt.Sprintf("SERVE_PORT=%d %s", s.Port, command)
			}
			groups = append(groups, statusGroup{jsonGroup: jsonGroup{ID: id, Prefix: prefix, Source: source, StopCommand: command}})
		}
		g := &groups[index]
		g.Files++
		g.Tabs += p.Tabs
		g.Pages = append(g.Pages, p)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Prefix < groups[j].Prefix })
	for i := range groups {
		sort.Slice(groups[i].Pages, func(a, b int) bool { return groups[i].Pages[a].Route < groups[i].Pages[b].Route })
	}
	return groups
}
func filterStatus(s status, query string) status {
	if query == "" {
		return s
	}
	query = strings.ToLower(query)
	pages := make([]page, 0, len(s.Pages))
	for _, p := range s.Pages {
		if strings.Contains(strings.ToLower(p.Path), query) || strings.Contains(strings.ToLower(p.URL), query) || strings.Contains(strings.ToLower(p.Route), query) {
			pages = append(pages, p)
		}
	}
	s.Pages = pages
	return s
}

func filterStatusGroup(s status, prefix string) status {
	pages := make([]page, 0)
	for _, p := range s.Pages {
		if group, _ := pageGroup(s, p); group == prefix {
			pages = append(pages, p)
		}
	}
	s.Pages = pages
	s.Mounts = slices.Clone(s.Mounts)
	named := prefix != "/" && slices.ContainsFunc(s.Mounts, func(m savedMount) bool { return m.Prefix == prefix })
	for i := range s.Mounts {
		m := &s.Mounts[i]
		if named && m.Prefix == prefix {
			continue
		}
		directories := m.Directories
		m.Directories = nil
		if named || m.Prefix != "/" {
			continue
		}
		for dir, filter := range directories {
			scope := directoryPrefix(m.Prefix, dir)
			inGroup := scope == prefix || (prefix != "/" && strings.HasPrefix(scope, prefix))
			inherited := scope == "/" && len(filter.Patterns) == 0 && len(pages) > 0
			if !inGroup && !inherited {
				continue
			}
			if m.Directories == nil {
				m.Directories = make(map[string]*fileFilter)
			}
			m.Directories[dir] = filter
		}
	}
	return s
}

func statusWatches(s status) []jsonWatch {
	watches := make([]jsonWatch, 0)
	for _, m := range s.Mounts {
		for dir, filter := range m.Directories {
			watch := jsonWatch{
				Prefix:           directoryPrefix(m.Prefix, dir),
				Source:           filepath.Join(m.Dir, filepath.FromSlash(dir)),
				Recursive:        len(filter.Patterns) == 0,
				Patterns:         filter.Patterns,
				RootFilesStopped: dir == "." && m.RootFilesStopped,
			}
			for format, enabled := range filter.Include {
				if enabled {
					watch.Include = append(watch.Include, format)
				}
			}
			for format, enabled := range filter.Exclude {
				if enabled {
					watch.Exclude = append(watch.Exclude, format)
				}
			}
			sort.Strings(watch.Include)
			sort.Strings(watch.Exclude)
			watches = append(watches, watch)
		}
	}
	sort.Slice(watches, func(i, j int) bool {
		if watches[i].Prefix == watches[j].Prefix {
			return watches[i].Source < watches[j].Source
		}
		return watches[i].Prefix < watches[j].Prefix
	})
	return watches
}

func cachedStatus(session *cachedSession) status {
	cfg := session.Config
	s := status{Port: cfg.Port, ExitOnClose: cfg.ExitOnClose, Idle: cfg.Idle.String(), Mounts: session.Mounts, Pages: session.Pages}
	for i := range s.Pages {
		s.Pages[i].State = "保存済み"
		s.Pages[i].Tabs = 0
	}
	sort.Slice(s.Pages, func(i, j int) bool { return s.Pages[i].Route < s.Pages[j].Route })
	return s
}

func printCachedStatus(w io.Writer, s status) {
	fmt.Fprintf(w, "停止中（保存済みセッション、ポート %d）\n", s.Port)
	fmt.Fprintf(w, "保存時のファイル（%d 件）\n", len(s.Pages))
	for _, g := range groupStatus(s) {
		fmt.Fprintf(w, "\n%s  %s\n", g.Prefix, g.Source)
		for _, p := range g.Pages {
			fmt.Fprintf(w, "    %s  %s\n", p.Path, p.URL)
		}
	}
	fmt.Fprintln(w)
	printWatches(w, statusWatches(s))
	fmt.Fprintf(w, "\n復元: serve restore -p %d\n", s.Port)
}

func printStatus(w io.Writer, s status, search ...string) {
	query := ""
	if len(search) > 0 {
		query = search[0]
	}
	total := len(s.Pages)
	s = filterStatus(s, query)
	fmt.Fprintf(w, "起動中 PID=%d http://localhost:%d  自動終了=%t（猶予 %s）\n", s.PID, s.Port, s.ExitOnClose, s.Idle)
	if query != "" {
		fmt.Fprintf(w, "絞り込み: %q（%d / %d ファイル）\n", query, len(s.Pages), total)
	}
	groups := groupStatus(s)
	if len(groups) == 0 {
		if query != "" {
			fmt.Fprintln(w, "\n一致するファイルはありません")
		} else {
			fmt.Fprintln(w, "\n公開ファイルはありません")
		}
	}
	for _, g := range groups {
		fmt.Fprintf(w, "\n%s  %d ファイル / %d タブ\n  公開元: %s\n", g.Prefix, g.Files, g.Tabs, g.Source)
		if g.StopCommand != "" {
			fmt.Fprintf(w, "  停止: %s\n", g.StopCommand)
		} else {
			fmt.Fprintln(w, "  ルート直下（フォルダ単位の停止対象外）")
		}
		for _, p := range g.Pages {
			name := strings.TrimPrefix(p.Route, g.Prefix)
			if name == "" {
				name = filepath.Base(p.Path)
			}
			fmt.Fprintf(w, "    %s  タブ=%d  %s  %s\n", name, p.Tabs, p.State, p.URL)
		}
	}
	fmt.Fprintln(w)
	printWatches(w, statusWatches(s))
	command := "serve stop"
	if s.Port != 8787 {
		command = fmt.Sprintf("SERVE_PORT=%d %s", s.Port, command)
	}
	fmt.Fprintf(w, "\n全体停止: %s\n", command)
}

func printWatches(w io.Writer, watches []jsonWatch) {
	if len(watches) == 0 {
		fmt.Fprintln(w, "監視設定: なし")
	} else {
		fmt.Fprintln(w, "監視設定:")
	}
	for _, watch := range watches {
		scope := "サブフォルダを含む"
		if !watch.Recursive {
			scope = "直下: " + strings.Join(watch.Patterns, ", ")
		}
		fmt.Fprintf(w, "  %s  %s（%s）\n", watch.Prefix, watch.Source, scope)
		if len(watch.Include) > 0 {
			fmt.Fprintf(w, "    対象形式: %s\n", strings.Join(watch.Include, ", "))
		}
		if len(watch.Exclude) > 0 {
			fmt.Fprintf(w, "    除外形式: %s\n", strings.Join(watch.Exclude, ", "))
		}
		if watch.RootFilesStopped {
			fmt.Fprintln(w, "    直下のファイルは公開停止中")
		}
	}
}
func printStatusJSON(s status, running bool) error {
	out := jsonStatus{Cached: !running && len(s.Mounts) > 0, Running: running, PID: s.PID, Port: s.Port, ExitOnClose: s.ExitOnClose, Idle: s.Idle, Groups: make([]jsonGroup, 0), Pages: make([]jsonPage, 0, len(s.Pages)), Watches: statusWatches(s)}
	for _, g := range groupStatus(s) {
		if !running {
			g.StopCommand = ""
		}
		out.Groups = append(out.Groups, g.jsonGroup)
	}
	for _, p := range s.Pages {
		group, _ := pageGroup(s, p)
		out.Pages = append(out.Pages, jsonPage{Path: p.Path, URL: p.URL, Route: p.Route, ParentRoute: p.ParentRoute, Group: group, Tabs: p.Tabs, State: p.State})
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(out)
}
