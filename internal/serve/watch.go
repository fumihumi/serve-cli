package serve

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type watchScope struct {
	Mount  string
	Source string
	Dir    string
	Before *fileFilter
}

type watchChange struct {
	watchScope
	Patterns []string
}

type watchRequest struct {
	Append  bool
	Changes []watchChange
}

func runWatch(client *http.Client, args []string, asJSON bool) error {
	if len(args) == 0 || ((args[0] == "status" || args[0] == "edit") && len(args) > 2) ||
		(args[0] != "status" && args[0] != "edit" && len(args) < 2) {
		return fmt.Errorf("使い方: serve watch <公開先> <パターン...> | watch status [公開先] | watch edit [公開先]")
	}
	action, name := args[0], args[0]
	if action == "status" || action == "edit" {
		name = ""
		if len(args) == 2 {
			name = args[1]
		}
	}
	prefix := name
	if name != "" && name != "/" {
		var err error
		prefix, err = normalizeFolder(name)
		if err != nil {
			return err
		}
	}
	var current status
	if err := call(client, "GET", "/status", nil, &current); err != nil {
		if !unavailable(err) {
			return err
		}
		if action != "status" {
			return fmt.Errorf("サーバーが停止中です。先にファイルかディレクトリを公開してください")
		}
	}
	if action == "status" {
		if prefix != "" {
			current = filterStatusGroup(current, prefix)
		}
		watches := statusWatches(current)
		if asJSON {
			return json.NewEncoder(os.Stdout).Encode(watches)
		}
		printWatches(os.Stdout, watches)
		return nil
	}
	if !current.WatchEditing {
		return fmt.Errorf("サーバーの更新が必要です。serve restart を実行してください")
	}
	scopes := editableWatchScopes(current, prefix)
	if len(scopes) == 0 {
		return fmt.Errorf("監視を設定できる公開先が見つかりません: %q", name)
	}
	if action == "edit" {
		return editWatches(client, scopes)
	}
	scope, exists := scopes[prefix]
	if !exists {
		return fmt.Errorf("公開先 %s が見つかりません", prefix)
	}
	patterns, err := watchPatterns(args[1:])
	if err != nil {
		return err
	}
	if len(patterns) == 0 {
		return fmt.Errorf("監視パターンを指定してください")
	}
	for _, pattern := range patterns {
		if !strings.ContainsAny(pattern, "*?[") {
			return fmt.Errorf("ファイル名 %q が渡されました。監視パターンは '*.md' のように引用してください", pattern)
		}
	}
	req := watchRequest{Append: true, Changes: []watchChange{{scope, patterns}}}
	if err := call(client, "POST", "/watch", req, nil); err != nil {
		return err
	}
	fmt.Printf("%s の監視設定を更新しました\n", prefix)
	return nil
}

func editableWatchScopes(s status, prefix string) map[string]watchScope {
	scopes := make(map[string]watchScope)
	for _, m := range s.Mounts {
		dirs := []string{"."}
		for dir := range m.Directories {
			if dir != "." {
				dirs = append(dirs, dir)
			}
		}
		for _, dir := range dirs {
			public := directoryPrefix(m.Prefix, dir)
			if prefix != "" && public != prefix && m.Prefix != prefix {
				continue
			}
			if previous, exists := scopes[public]; !exists || len(m.Prefix) > len(previous.Mount) {
				scopes[public] = watchScope{m.Prefix, m.Dir, dir, m.Directories[dir]}
			}
		}
	}
	return scopes
}

func watchPatterns(lines []string) ([]string, error) {
	var result []string
	for _, line := range lines {
		// A comma inside a glob character class is part of the pattern.
		start, inClass, escaped := 0, false, false
		for i := range len(line) + 1 {
			if i != len(line) {
				switch {
				case escaped:
					escaped = false
					continue
				case line[i] == '\\':
					escaped = true
					continue
				case line[i] == '[':
					inClass = true
				case line[i] == ']':
					inClass = false
				}
				if line[i] != ',' || inClass {
					continue
				}
			}
			pattern := strings.TrimSpace(line[start:i])
			start = i + 1
			if pattern == "" {
				continue
			}
			if strings.ContainsAny(pattern, "/\r\n\x00") {
				return nil, fmt.Errorf("監視パターンにはファイル名を指定してください: %q", pattern)
			}
			if _, err := filepath.Match(pattern, ""); err != nil {
				return nil, fmt.Errorf("無効な監視パターン %q: %w", pattern, err)
			}
			if !slices.Contains(result, pattern) {
				result = append(result, pattern)
			}
		}
	}
	if len(result) > 1 && slices.Contains(result, "**") {
		return nil, fmt.Errorf("再帰監視の ** は単独で指定してください")
	}
	return result, nil
}

func existingWatchPatterns(filter *fileFilter) []string {
	if filter == nil {
		return nil
	}
	if len(filter.Patterns) == 0 {
		return []string{"**"}
	}
	return filter.Patterns
}

func editWatches(client *http.Client, scopes map[string]watchScope) error {
	var original strings.Builder
	original.WriteString("# パターンは改行かカンマ区切り。** は再帰監視、空欄は監視解除です。\n")
	for _, prefix := range slices.Sorted(maps.Keys(scopes)) {
		fmt.Fprintf(&original, "\n[%s]\n", prefix)
		for _, pattern := range existingWatchPatterns(scopes[prefix].Before) {
			fmt.Fprintf(&original, "%s\n", pattern)
		}
	}
	file, err := os.CreateTemp("", "serve-watch-*.txt")
	if err != nil {
		return err
	}
	filename := file.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(filename)
		}
	}()
	_, writeErr := file.WriteString(original.String())
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command("/bin/sh", "-c", editor+` "$1"`, "serve-watch-edit", filename)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("エディターを終了しました: %w", err)
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	if string(content) == original.String() {
		return nil
	}
	changes, err := parseWatchEdit(string(content), scopes)
	if err == nil && len(changes) > 0 {
		err = call(client, "POST", "/watch", watchRequest{Changes: changes}, nil)
	}
	if err != nil {
		keep = true
		return fmt.Errorf("%w（編集内容: %s）", err, filename)
	}
	if len(changes) > 0 {
		fmt.Println("監視設定を更新しました")
	}
	return nil
}

func parseWatchEdit(content string, scopes map[string]watchScope) ([]watchChange, error) {
	rows := make(map[string][]string)
	onlyScope := ""
	if len(scopes) == 1 {
		for key := range scopes {
			onlyScope = key
		}
	}
	prefix := ""
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[/") && strings.HasSuffix(line, "]") {
			prefix = line[1 : len(line)-1]
			if _, ok := scopes[prefix]; !ok {
				return nil, fmt.Errorf("不明な公開先: %s", prefix)
			}
			if _, exists := rows[prefix]; exists {
				return nil, fmt.Errorf("公開先 %s が重複しています", prefix)
			}
			rows[prefix] = nil
		} else {
			if prefix == "" {
				if onlyScope == "" {
					return nil, fmt.Errorf("パターンの前に公開先の行を指定してください: %s", line)
				}
				prefix = onlyScope
			}
			rows[prefix] = append(rows[prefix], line)
		}
	}
	if onlyScope != "" && len(rows) == 0 {
		rows[onlyScope] = nil
	}
	var changes []watchChange
	for _, prefix := range slices.Sorted(maps.Keys(rows)) {
		patterns, err := watchPatterns(rows[prefix])
		if err != nil {
			return nil, err
		}
		scope := scopes[prefix]
		if !slices.Equal(patterns, existingWatchPatterns(scope.Before)) {
			changes = append(changes, watchChange{scope, patterns})
		}
	}
	return changes, nil
}

func watchFiltersEqual(a, b *fileFilter) bool {
	if a == nil || b == nil {
		return a == b
	}
	return slices.Equal(a.Patterns, b.Patterns) && maps.Equal(a.Include, b.Include) && maps.Equal(a.Exclude, b.Exclude)
}

func (s *server) updateWatches(req watchRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make(map[*mount]map[string]*fileFilter)
	for _, change := range req.Changes {
		m := s.mountForRouteLocked(directoryPrefix(change.Mount, change.Dir))
		if m == nil || m.Prefix != change.Mount || m.Dir != change.Source {
			return fmt.Errorf("公開先が変更されました。もう一度確認してください")
		}
		dirs, staged := updated[m]
		if !staged {
			dirs = make(map[string]*fileFilter, len(m.Directories)+1)
			maps.Copy(dirs, m.Directories)
			updated[m] = dirs
		}
		previous := dirs[change.Dir]
		if (change.Dir != "." && previous == nil) || (!req.Append && !watchFiltersEqual(previous, change.Before)) {
			return fmt.Errorf("監視設定が変更されました。もう一度確認してください")
		}
		patterns, err := watchPatterns(change.Patterns)
		if err != nil {
			return err
		}
		if len(patterns) == 0 {
			delete(dirs, change.Dir)
			continue
		}
		filter := fileFilter{}
		if previous != nil {
			filter = *previous
		}
		if patterns[0] == "**" {
			filter.Patterns = nil
		} else if !req.Append || previous == nil {
			filter.Patterns = patterns
		} else if len(previous.Patterns) > 0 {
			filter.Patterns = slices.Clone(previous.Patterns)
			for _, pattern := range patterns {
				if !slices.Contains(filter.Patterns, pattern) {
					filter.Patterns = append(filter.Patterns, pattern)
				}
			}
		}
		dirs[change.Dir] = &filter
	}
	for m, dirs := range updated {
		m.Directories = dirs
	}
	s.closeUnusedMountsLocked()
	s.requestDirectoryScan()
	s.notifyPagesLocked()
	return nil
}
