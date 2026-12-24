package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fumihumi/serve/internal/preview"
)

type page struct {
	Root        string
	MountPrefix string
	Path        string
	URL         string
	Route       string
	ParentRoute string
	Tabs        int
	State       string
}
type status struct {
	RootRegistration      bool
	DirectoryRegistration bool
	PatternRegistration   bool
	WatchEditing          bool
	FolderRemoval         bool
	FormatRemoval         bool
	GroupRemoval          bool
	Blocked               []string
	BlockedFiles          map[string]fileIdentity `json:",omitempty"`
	Mounts                []savedMount
	PID                   int
	Port                  int
	ExitOnClose           bool
	Idle                  string
	Pages                 []page
}
type mount struct {
	Dir              string
	Prefix           string
	Root             *os.Root
	Directories      map[string]*fileFilter
	RootFilesStopped bool
}
type subscriber struct {
	route    string
	updates  chan uint64
	pages    chan struct{}
	removed  chan struct{}
	revoked  bool
	redirect string
}
type server struct {
	sessionDir         string
	editorHost         string
	mu                 sync.Mutex
	directoryScan      sync.Mutex
	directoryChanges   chan struct{}
	cfg                config
	pages              map[string]page
	mounts             []mount
	blocked            []string
	blockedFiles       map[string]fileIdentity
	pendingUndo        map[string]closedItem
	trashConfirmations map[string]trashConfirmation
	clients            map[*subscriber]bool
	revision           uint64
	epoch              string
	lastActive         time.Time
	stop               chan struct{}
	stopOnce           sync.Once
}

func newServer(cfg config) *server {
	return &server{cfg: cfg, pages: map[string]page{}, clients: map[*subscriber]bool{}, epoch: fmt.Sprint(time.Now().UnixNano()), lastActive: time.Now(), stop: make(chan struct{}), directoryChanges: make(chan struct{}, 1)}
}
func (s *server) shutdown() { s.stopOnce.Do(func() { close(s.stop) }) }
func (s *server) closeRoots() {
	for _, m := range s.mounts {
		_ = m.Root.Close()
	}
}
func runDaemon(dir string, cfg config, restore string) error {
	s := newServer(cfg)
	defer s.closeRoots()
	if restore != "" {
		if err := s.restoreSession(restore); err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	if err != nil {
		return err
	}
	defer listener.Close()
	editListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer editListener.Close()
	s.editorHost = editListener.Addr().String()
	editor := &http.Server{Handler: http.HandlerFunc(s.editHTTP), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	socket := filepath.Join(dir, "control.sock")
	// TCP binding succeeds before stale socket cleanup: another daemon cannot be replaced.
	if err := os.Remove(socket); err != nil && !os.IsNotExist(err) {
		return err
	}
	control, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer control.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		return err
	}
	s.sessionDir = dir
	if restore != "" {
		s.saveSessionLocked()
	}
	web := &http.Server{Handler: http.HandlerFunc(s.serveHTTP), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	admin := &http.Server{Handler: http.HandlerFunc(s.controlHTTP), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second}
	failures := make(chan error, 3)
	go func() { failures <- editor.Serve(editListener) }()
	go func() { failures <- web.Serve(listener) }()
	go func() { failures <- admin.Serve(control) }()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		s.watchDirectories()
	}()
	defer func() {
		s.shutdown()
		<-watchDone
	}()
	for {
		select {
		case <-s.stop:
			return closeServers(web, admin, editor)
		case <-signals:
			s.shutdown()
			return closeServers(web, admin, editor)
		case err := <-failures:
			s.shutdown()
			_ = closeServers(web, admin, editor)
			return err
		case now := <-ticker.C:
			s.mu.Lock()
			expired := s.cfg.ExitOnClose && len(s.clients) == 0 && now.Sub(s.lastActive) >= s.cfg.Idle
			s.mu.Unlock()
			if expired {
				s.shutdown()
			}
		}
	}
}
func closeServers(servers ...*http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(ctx)
		_ = s.Close()
	}
	return nil
}
func (s *server) register(req registration) (page, error) {
	info, err := os.Stat(req.Path)
	if err != nil {
		return page{}, err
	}
	if req.Directory != nil {
		if !filepath.IsAbs(req.Path) || !info.IsDir() {
			return page{}, fmt.Errorf("公開ディレクトリの絶対パスが必要です")
		}
	} else if !filepath.IsAbs(req.Path) || !info.Mode().IsRegular() || !previewFile(req.Path) {
		return page{}, fmt.Errorf("HTML / Markdown / JSON / CSV / TXT / LOG の絶対パスが必要です")
	}
	rootDir := req.Root
	if rootDir == "" {
		rootDir = filepath.Dir(req.Path)
	}
	if !filepath.IsAbs(rootDir) {
		return page{}, fmt.Errorf("公開ディレクトリの絶対パスが必要です")
	}
	if _, ok := relativeWithin(rootDir, req.Path); !ok {
		return page{}, fmt.Errorf("公開範囲外のファイルです")
	}
	if req.Prefix != "" && (!strings.HasPrefix(req.Prefix, "/") || !strings.HasSuffix(req.Prefix, "/") || strings.HasPrefix(req.Prefix, "/__serve/")) {
		return page{}, fmt.Errorf("公開先が不正です")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var selected *mount
	for i := range s.mounts {
		m := &s.mounts[i]
		if req.Prefix != "" {
			if m.Prefix == req.Prefix {
				if m.Dir != rootDir {
					return page{}, fmt.Errorf("公開先 %s は別のディレクトリが使用中です", req.Prefix)
				}
				selected = m
				break
			}
		} else if _, ok := relativeWithin(m.Dir, rootDir); ok && (selected == nil || len(m.Dir) > len(selected.Dir)) {
			selected = m
		}
	}
	if req.Prefix == "" && req.Directory == nil {
		for _, p := range s.pages {
			if p.Path == req.Path {
				if req.ExitOnClose {
					s.cfg.ExitOnClose = true
				}
				s.lastActive = time.Now()
				return p, nil
			}
		}
	}
	if selected == nil {
		prefix := req.Prefix
		if prefix == "" {
			prefix = "/"
			used := func(candidate string) bool {
				for _, m := range s.mounts {
					if m.Prefix == candidate {
						return true
					}
				}
				return false
			}
			if used(prefix) {
				for n := 2; ; n++ {
					prefix = fmt.Sprintf("/%d/", n)
					if !used(prefix) {
						break
					}
				}
			}
		}
		root, err := os.OpenRoot(rootDir)
		if err != nil {
			return page{}, err
		}
		s.mounts = append(s.mounts, mount{Dir: rootDir, Prefix: prefix, Root: root})
		selected = &s.mounts[len(s.mounts)-1]
	}
	rel, _ := filepath.Rel(selected.Dir, req.Path)
	if req.Directory != nil {
		directories := make(map[string]*fileFilter, len(selected.Directories)+1)
		maps.Copy(directories, selected.Directories)
		dir := filepath.ToSlash(rel)
		filter := req.Directory
		if previous := directories[dir]; previous != nil && len(filter.Patterns) > 0 &&
			maps.Equal(previous.Include, filter.Include) && maps.Equal(previous.Exclude, filter.Exclude) {
			combined := *previous
			if len(previous.Patterns) > 0 {
				combined.Patterns = slices.Clone(previous.Patterns)
				for _, pattern := range filter.Patterns {
					if !slices.Contains(combined.Patterns, pattern) {
						combined.Patterns = append(combined.Patterns, pattern)
					}
				}
			}
			filter = &combined
		}
		directories[dir] = filter
		selected.Directories = directories
		if rel == "." {
			selected.RootFilesStopped = false
		}
		prefix := directoryPrefix(selected.Prefix, dir)
		s.blocked = slices.DeleteFunc(s.blocked, func(rule string) bool { return blockedRoute(prefix, rule) })
		if req.ExitOnClose {
			s.cfg.ExitOnClose = true
		}
		s.lastActive = time.Now()
		s.requestDirectoryScan()
		s.notifyPagesLocked()
		return page{}, nil
	}
	route := selected.Prefix + filepath.ToSlash(rel)
	if req.Route != "" {
		if req.Route != selected.Prefix {
			return page{}, fmt.Errorf("公開先とルートが一致しません")
		}
	}
	if existing, ok := s.pages[route]; ok {
		if existing.Path != req.Path {
			return page{}, fmt.Errorf("公開先 %s は別のファイルが使用中です", route)
		}
		if req.Prefix != "" && (existing.Root != selected.Dir || existing.MountPrefix != selected.Prefix) {
			existing.Root = selected.Dir
			existing.MountPrefix = selected.Prefix
			s.pages[route] = existing
		}
		if req.ExitOnClose {
			s.cfg.ExitOnClose = true
		}
		s.lastActive = time.Now()
		s.saveSessionLocked()
		return existing, nil
	}
	p := page{Path: req.Path, Root: selected.Dir, MountPrefix: selected.Prefix, Route: route, URL: fmt.Sprintf("http://localhost:%d%s", s.cfg.Port, (&url.URL{Path: route}).EscapedPath())}
	if req.ExitOnClose {
		s.cfg.ExitOnClose = true
	}
	s.publishLocked(p)
	return p, nil
}

func (s *server) publishLocked(p page) {
	route := p.Route
	s.pages[route] = p
	s.invalidateUndoLocked(route)
	allowed := s.blocked[:0]
	for _, prefix := range s.blocked {
		if !blockedRoute(route, prefix) {
			allowed = append(allowed, prefix)
		} else {
			delete(s.blockedFiles, prefix)
		}
	}
	s.blocked = allowed
	s.lastActive = time.Now()
	s.notifyPagesLocked()
}

func (s *server) invalidateUndoLocked(route string) {
	// Reusing a URL supersedes any earlier undo, even if it is closed again.
	for token, item := range s.pendingUndo {
		if blockedRoute(route, item.target) {
			delete(s.pendingUndo, token)
			continue
		}
		for _, closed := range item.pages {
			if route == closed.Route {
				delete(s.pendingUndo, token)
				break
			}
		}
	}
}

func (s *server) notifyPagesLocked() {
	s.saveSessionLocked()
	for c := range s.clients {
		select {
		case c.pages <- struct{}{}:
		default:
		}
	}
}

type navigationPage struct {
	Name      string
	URL       string
	ParentURL string `json:",omitempty"`
}

func (s *server) navigationPages() []navigationPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.navigationPagesLocked()
}

func (s *server) navigationPagesLocked() []navigationPage {
	pages := make([]navigationPage, 0, len(s.pages))
	for _, p := range s.pages {
		pages = append(pages, navigationPage{
			Name:      filepath.Base(p.Path),
			ParentURL: (&url.URL{Path: p.ParentRoute}).EscapedPath(),
			URL:       (&url.URL{Path: p.Route}).EscapedPath(),
		})
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].URL < pages[j].URL })
	return pages
}
func (s *server) snapshot() status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}
func (s *server) snapshotLocked() status {
	result := status{RootRegistration: true, DirectoryRegistration: true, PatternRegistration: true, WatchEditing: true, FolderRemoval: true, FormatRemoval: true, GroupRemoval: true, Blocked: append([]string{}, s.blocked...), PID: os.Getpid(), Port: s.cfg.Port, ExitOnClose: s.cfg.ExitOnClose, Idle: s.cfg.Idle.String()}
	result.BlockedFiles = maps.Clone(s.blockedFiles)
	for _, m := range s.mounts {
		result.Mounts = append(result.Mounts, savedMount{Dir: m.Dir, Prefix: m.Prefix, Directories: m.Directories, RootFilesStopped: m.RootFilesStopped})
	}
	for _, p := range s.pages {
		p.State = "公開中"
		if _, err := os.Stat(p.Path); err != nil {
			p.State = "読み込み不可"
		}
		for c := range s.clients {
			if c.route == p.Route {
				p.Tabs++
			}
		}
		result.Pages = append(result.Pages, p)
	}
	sort.Slice(result.Pages, func(i, j int) bool { return result.Pages[i].Route < result.Pages[j].Route })
	return result
}
func (s *server) controlHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET" && r.URL.Path == "/status":
		writeJSON(w, s.snapshot())
	case r.Method == "POST" && r.URL.Path == "/watch":
		var req watchRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := s.updateWatches(req); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		writeJSON(w, struct{}{})
	case r.Method == "POST" && r.URL.Path == "/register":
		var req registration
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		p, err := s.register(req)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, p)
	case r.Method == "POST" && (r.URL.Path == "/remove" || r.URL.Path == "/remove-format"):
		var req folderRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if r.URL.Path == "/remove-format" {
			prefix, err := normalizeFolder(req.Prefix)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			filter, err := makeFileFilter(req.Only, true, excludeOption{}, nil)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			writeJSON(w, s.removeFolderFormats(prefix, filter))
			return
		}
		if req.Route != "" {
			if !validPreviewRoute(req.Route) {
				http.Error(w, "公開中のファイルの URL パスを指定してください", 400)
				return
			}
			writeJSON(w, s.removeRoute(req.Route))
			return
		}
		if req.ID != "" {
			result, err := s.removeGroup(req.ID)
			if err != nil {
				http.Error(w, err.Error(), 404)
				return
			}
			writeJSON(w, result)
			return
		}
		prefix, err := normalizeFolder(req.Prefix)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, s.removeFolder(prefix))
	case r.Method == "POST" && r.URL.Path == "/reload":
		s.syncDirectories(nil)
		s.requestDirectoryScan()
		s.pruneMissing()
		s.mu.Lock()
		s.revision++
		for c := range s.clients {
			if c.revoked {
				continue
			}
			select {
			case c.updates <- s.revision:
			default:
			}
		}
		s.mu.Unlock()
		writeJSON(w, struct{}{})
	case r.Method == "POST" && r.URL.Path == "/stop":
		s.mu.Lock()
		s.sessionDir = ""
		s.mu.Unlock()
		writeJSON(w, struct{}{})
		s.shutdown()
	default:
		http.NotFound(w, r)
	}
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func (s *server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	// Reject alternate Host values, including DNS rebinding to loopback.
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || (host != "localhost" && host != "127.0.0.1") {
		http.Error(w, "localhost からアクセスしてください", 403)
		return
	}
	if r.URL.Path == "/__serve/trash" {
		if r.Method == http.MethodGet {
			s.startTrashHTTP(w, r)
		} else {
			http.Error(w, "確認ウィンドウから操作してください", http.StatusForbidden)
		}
		return
	}
	if r.URL.Path == "/__serve/linked-page" {
		s.linkedPageHTTP(w, r)
		return
	}
	if r.URL.Path == "/__serve/move" || r.URL.Path == "/__serve/move-preview" {
		s.moveHTTP(w, r)
		return
	}
	if r.URL.Path == "/__serve/rename" {
		s.renameHTTP(w, r)
		return
	}
	if r.Method == "POST" && (r.URL.Path == "/__serve/close" || r.URL.Path == "/__serve/undo") {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Close") != "1" {
			http.Error(w, "origin mismatch", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/__serve/undo" {
			if err := s.undoClose(r.Header.Get("X-Serve-Undo")); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		target := r.URL.Query().Get("page")
		if len(target) < 2 || !strings.HasPrefix(target, "/") {
			http.Error(w, "ファイルかフォルダを指定してください", 400)
			return
		}
		result := s.closeNavigationItem(target)
		if result.Undo == "" {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, result)
		return
	}
	if r.Method == "POST" && r.URL.Path == "/__serve/path" {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Copy") != "1" {
			http.Error(w, "origin mismatch", 403)
			return
		}
		s.mu.Lock()
		p, ok := s.pages[r.URL.Query().Get("page")]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(p.Path))
		return
	}
	if r.Method == "POST" && r.URL.Path == "/__serve/check" {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-Serve-Check") != "1" {
			http.Error(w, "origin mismatch", 403)
			return
		}
		s.editFile(w, r, r.URL.Query().Get("page"), nil)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "GET / HEAD only", 405)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "portal.html", time.Time{}, bytes.NewReader(portalHTML))
		return
	}
	if r.URL.Path == "/__serve/favicon.svg" {
		serveFavicon(w)
		return
	}
	if r.URL.Path == "/__serve/edit" && s.editorHost != "" {
		http.Redirect(w, r, "http://"+s.editorHost+"/?"+r.URL.Query().Encode(), http.StatusFound)
		return
	}
	if r.URL.Path == "/__serve/events" {
		s.events(w, r)
		return
	}
	if r.URL.Path == "/__serve/pages" {
		writeJSON(w, s.navigationPages())
		return
	}
	if r.URL.Path == "/__serve/navigation" {
		s.mu.Lock()
		nav := struct {
			Pages        []navigationPage
			Watches      []string
			Mounts       []string
			MovableRoots map[string]string
		}{Pages: s.navigationPagesLocked(), Watches: s.watchedPrefixesLocked(), MovableRoots: map[string]string{}}
		for _, m := range s.mounts {
			prefix := (&url.URL{Path: m.Prefix}).EscapedPath()
			nav.Mounts = append(nav.Mounts, prefix)
			if m.Directories["."] != nil && m.Prefix != "/" {
				nav.MovableRoots[prefix] = url.PathEscape(filepath.Base(m.Dir)) + "/"
			}
		}
		s.mu.Unlock()
		for i, prefix := range nav.Watches {
			nav.Watches[i] = (&url.URL{Path: prefix}).EscapedPath()
		}
		writeJSON(w, nav)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/__serve/") {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	for _, prefix := range s.blocked {
		if blockedRoute(r.URL.Path, prefix) {
			s.mu.Unlock()
			serveNotFound(w, r)
			return
		}
	}
	if _, fileAlias := s.pages[r.URL.Path]; !fileAlias {
		prefix := strings.TrimRight(r.URL.Path, "/") + "/"
		var contents []page
		for route, p := range s.pages {
			if strings.HasPrefix(route, prefix) {
				contents = append(contents, p)
			}
		}
		if len(contents) > 0 || s.folderWatchedLocked(prefix) {
			s.mu.Unlock()
			if r.URL.Path != prefix {
				target := *r.URL
				target.Path = prefix
				target.RawPath = ""
				http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
				return
			}
			serveFolderIndex(w, r, prefix, contents)
			return
		}
	}
	root, name := s.routeSourceLocked(r.URL.Path)
	registered := s.pages[r.URL.Path]
	s.mu.Unlock()
	if root == nil || !fs.ValidPath(name) || (registered.Path == "" && previewFile(name)) {
		serveNotFound(w, r)
		return
	}
	file, err := root.Open(name)
	if err != nil {
		serveNotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		serveNotFound(w, r)
		return
	}
	ext := strings.ToLower(path.Ext(name))
	if preview.DataExtension(name) != "" {
		serveDataViewer(w, r, file, info, name)
		return
	}
	if ext != ".html" && ext != ".htm" && ext != ".md" && ext != ".markdown" {
		http.ServeContent(w, r, name, info.ModTime(), file)
		return
	}
	var buf bytes.Buffer
	if _, err = buf.ReadFrom(file); err != nil {
		http.Error(w, "読み込みに失敗しました", 500)
		return
	}
	data := buf.Bytes()
	if registered.Path != "" && (ext == ".html" || ext == ".htm") && len(data) <= editLimit {
		data, _ = markChecks(data, sourceVersion(registered.Path, data))
	}
	if ext == ".md" || ext == ".markdown" {
		data, err = preview.Markdown(data, name)
		if err != nil {
			http.Error(w, "Markdown の変換に失敗しました", 500)
			return
		}
	}
	data = inject(data, sourceStamp(info))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func (s *server) routeSourceLocked(route string) (*os.Root, string) {
	selected := s.mountForRouteLocked(route)
	if selected == nil {
		return nil, ""
	}
	if p, ok := s.pages[route]; ok {
		if p.Root == "" {
			name, _ := filepath.Rel(selected.Dir, p.Path)
			return selected.Root, filepath.ToSlash(name)
		}
		for _, m := range s.mounts {
			if pageUsesMount(p, m.Dir, m.Prefix) {
				name, _ := filepath.Rel(m.Dir, p.Path)
				return m.Root, filepath.ToSlash(name)
			}
		}
	}
	return selected.Root, strings.TrimPrefix(route, selected.Prefix)
}

func (s *server) mountForRouteLocked(route string) *mount {
	// Longest prefix wins, so /2/ cannot fall back to the first directory.
	var selected *mount
	for i := range s.mounts {
		m := &s.mounts[i]
		if strings.HasPrefix(route, m.Prefix) && (selected == nil || len(m.Prefix) > len(selected.Prefix)) {
			selected = m
		}
	}
	return selected
}

func inject(data []byte, stamp string) []byte {
	lower := bytes.ToLower(data)
	pos := bytes.Index(lower, []byte("</head>"))
	if pos < 0 {
		pos = bytes.Index(lower, []byte("</body>"))
	}
	if pos < 0 {
		pos = len(data)
	}
	script := clientScript
	if stamp != "" {
		script = `<script data-serve-source="` + stamp + `">` + browserScript + "</script>"
	}
	result := make([]byte, 0, len(data)+len(script))
	result = append(result, data[:pos]...)
	result = append(result, script...)
	return append(result, data[pos:]...)
}
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "GET only", 405)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		http.Error(w, "origin mismatch", 403)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unavailable", 500)
		return
	}
	route := r.URL.Query().Get("page")
	if decoded, err := url.PathUnescape(route); err == nil {
		route = decoded
	}
	c := &subscriber{route: route, updates: make(chan uint64, 1), pages: make(chan struct{}, 1), removed: make(chan struct{}, 1)}
	s.mu.Lock()
	_, registered := s.pages[route]
	var source *os.Root
	var sourceName string
	if registered {
		source, sourceName = s.routeSourceLocked(route)
	}
	removed := !registered && validPreviewRoute(route)
	if route != "/" && strings.HasSuffix(route, "/") {
		removed = !s.folderWatchedLocked(route)
		for candidate := range s.pages {
			if strings.HasPrefix(candidate, route) {
				removed = false
				break
			}
		}
	}
	for _, prefix := range s.blocked {
		removed = removed || blockedRoute(route, prefix)
	}
	if removed {
		c.revoked = true
		c.removed <- struct{}{}
	}
	s.clients[c] = true
	revision := s.revision
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.clients, c); s.lastActive = time.Now(); s.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	sendRemoved := func() {
		data, _ := json.Marshal(struct {
			Redirect string `json:",omitempty"`
		}{c.redirect})
		_, _ = fmt.Fprintf(w, "event: removed\ndata: %s\n\n", data)
		flusher.Flush()
	}
	select {
	case <-c.removed:
		sendRemoved()
		return
	default:
	}
	if _, err := fmt.Fprintf(w, "event: revision\ndata: %s:%d\n\n", s.epoch, revision); err != nil {
		return
	}
	flusher.Flush()
	var sourceTick <-chan time.Time
	observed := r.URL.Query().Get("source")
	checkSource := func() error {
		stamp := probeSource(source, sourceName)
		if stamp == "" || stamp == observed {
			return nil
		}
		previous := observed
		observed = stamp
		if previous == "" {
			return nil
		}
		if _, err := fmt.Fprintf(w, "event: source\ndata: %s\n\n", stamp); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	if source != nil {
		// Check the published path so saves that replace the inode are visible too.
		ticker := time.NewTicker(350 * time.Millisecond)
		defer ticker.Stop()
		sourceTick = ticker.C
		if err := checkSource(); err != nil {
			return
		}
	}
	heartbeat := time.NewTicker(10 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stop:
			return
		case <-c.removed:
			sendRemoved()
			return
		case <-c.pages:
			if _, err := fmt.Fprint(w, "event: pages\ndata: {}\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case version := <-c.updates:
			if _, err := fmt.Fprintf(w, "event: revision\ndata: %s:%d\n\n", s.epoch, version); err != nil {
				return
			}
			flusher.Flush()
		case <-sourceTick:
			if err := checkSource(); err != nil {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
