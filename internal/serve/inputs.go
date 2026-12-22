package serve

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fumihumi/serve/internal/preview"
)

type inputSet struct {
	Entries      []registration
	Directories  []registration
	FolderPrefix string
	Portal       bool
	Advanced     bool
}

func isControlCommand(s string) bool {
	switch s {
	case "status", "reload", "restart", "restore", "stop", "watch":
		return true
	}
	return false
}
func previewFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm", ".md", ".markdown":
		return true
	}
	return preview.DataExtension(name) != ""
}
func relativeWithin(root, name string) (string, bool) {
	rel, err := filepath.Rel(root, name)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func collectInputs(args []string) (inputSet, error) {
	return collectFilteredInputs(args, fileFilter{}, false)
}
func collectFilteredInputs(args []string, filter fileFilter, keepPath bool) (inputSet, error) {
	result := inputSet{}
	prefix := ""
	explicit := false
	sourcesOnly := false
	var sources []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			sourcesOnly = true
			sources = append(sources, args[i+1:]...)
			break
		}
		if arg == "--as" || strings.HasPrefix(arg, "--as=") {
			if explicit {
				return result, fmt.Errorf("--as は1回だけ指定してください")
			}
			explicit = true
			value := strings.TrimPrefix(arg, "--as=")
			if arg == "--as" {
				i++
				if i == len(args) {
					return result, fmt.Errorf("--as に公開先を指定してください")
				}
				value = args[i]
			}
			var err error
			prefix, err = normalizeFolder(value)
			if err != nil {
				return result, err
			}
		} else {
			sources = append(sources, arg)
		}
	}
	args = sources
	if !explicit && !sourcesOnly && len(args) >= 2 {
		last := strings.TrimRight(args[len(args)-1], "/")
		info, err := os.Stat(last)
		if err == nil && info.IsDir() {
			return result, fmt.Errorf("末尾の %q は実在するフォルダのため入力と公開先が曖昧です。公開先なら --as %q、入力なら serve -- <入力...> を指定してください", args[len(args)-1], last)
		}
		if os.IsNotExist(err) && filepath.Ext(last) == "" && !strings.ContainsAny(filepath.Base(last), "*?[") {
			prefix, err = normalizeFolder(last)
			if err != nil {
				return result, err
			}
			args = args[:len(args)-1]
		}
	}
	result.Portal = len(args) > 1
	result.Advanced = len(args) > 1 || prefix != ""
	var roots []string
	var paths []string
	var directories []bool
	var patterns []string
	for _, arg := range args {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return result, err
		}
		abs, err = filepath.EvalSymlinks(abs)
		if err != nil {
			pattern := filepath.Base(arg)
			if !os.IsNotExist(err) || !strings.ContainsAny(pattern, "*?[") {
				return result, err
			}
			if _, err := filepath.Match(pattern, ""); err != nil {
				return result, fmt.Errorf("パターン %q: %w", arg, err)
			}
			root, err := filepath.Abs(filepath.Dir(arg))
			if err == nil {
				root, err = filepath.EvalSymlinks(root)
			}
			if err != nil {
				return result, err
			}
			paths = append(paths, root)
			roots = append(roots, root)
			directories = append(directories, false)
			patterns = append(patterns, pattern)
			result.Portal, result.Advanced = true, true
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			return result, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return result, fmt.Errorf("通常ファイルまたはディレクトリを指定してください: %s", arg)
		}
		paths = append(paths, abs)
		directories = append(directories, info.IsDir())
		patterns = append(patterns, "")
		root := filepath.Dir(abs)
		if info.IsDir() {
			root = abs
			result.Portal = true
			result.Advanced = true
		}
		roots = append(roots, root)
	}
	singleDirectory := len(directories) == 1 && directories[0]
	if keepPath && (!singleDirectory || prefix != "") {
		return result, fmt.Errorf("--keep-path はディレクトリ1つの指定に使えます。公開先を明示する場合は --as を指定してください")
	}
	if singleDirectory {
		if prefix == "" {
			var err error
			prefix, err = directoryInputPrefix(args[0], keepPath)
			if err != nil {
				return result, err
			}
		}
		result.FolderPrefix = prefix
	}
	seen := map[string]bool{}
	watches := map[string]int{}
	addWatch := func(dir, pattern string) {
		if index, exists := watches[dir]; exists {
			watchFilter := result.Directories[index].Directory
			if pattern == "" {
				watchFilter.Patterns = nil
			} else if len(watchFilter.Patterns) > 0 {
				watchFilter.Patterns = append(watchFilter.Patterns, pattern)
			}
			return
		}
		watchFilter := filter
		if pattern != "" {
			watchFilter.Patterns = []string{pattern}
		}
		watches[dir] = len(result.Directories)
		result.Directories = append(result.Directories, registration{Path: dir, Root: dir, Prefix: prefix, Directory: &watchFilter})
	}
	add := func(name, root string) {
		if seen[name] {
			return
		}
		seen[name] = true
		result.Entries = append(result.Entries, registration{Path: name, Root: root, Prefix: prefix})
	}
	for i, name := range paths {
		if patterns[i] != "" {
			pattern := patterns[i]
			entries, err := os.ReadDir(name)
			if err != nil {
				return result, err
			}
			addWatch(name, pattern)
			for _, entry := range entries {
				if entry.Type().IsRegular() && previewFile(entry.Name()) && filter.Allows(entry.Name()) && matchesInputPattern(pattern, entry.Name()) {
					add(filepath.Join(name, entry.Name()), name)
				}
			}
		} else if directories[i] {
			addWatch(name, "")
			err := filepath.WalkDir(name, func(p string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				if entry.Type()&os.ModeSymlink != 0 || !previewFile(p) || !filter.Allows(p) {
					return nil
				}
				info, err := entry.Info()
				if err != nil {
					return err
				}
				if info.Mode().IsRegular() {
					add(p, name)
				}
				return nil
			})
			if err != nil {
				return result, err
			}
		} else if previewFile(name) {
			if filter.Allows(name) {
				add(name, filepath.Dir(name))
			}
		} else if len(args) == 1 {
			return result, fmt.Errorf("HTML / Markdown / JSON / CSV / TXT / LOG を指定してください: %s", name)
		}
	}
	if !sourcesOnly && len(result.Directories) == 0 && len(result.Entries) == len(paths) {
		if dir, pattern := expandedFilePattern(paths); pattern != "" {
			addWatch(dir, pattern)
		}
	}
	if len(result.Entries) == 0 && len(result.Directories) == 0 {
		return result, fmt.Errorf("指定条件に一致する HTML / Markdown / JSON / CSV / TXT / LOG が見つかりませんでした")
	}
	// Parent source roots absorb their descendants, keeping expanded docs/* paths together.
	for _, entries := range [][]registration{result.Entries, result.Directories} {
		for i := range entries {
			for _, root := range roots {
				if _, ok := relativeWithin(root, entries[i].Root); ok {
					entries[i].Root = root
				}
			}
		}
	}
	if prefix != "" && len(args) > 1 {
		// A shared destination needs one source root, including globs of sibling folders.
		common := roots[0]
		for _, root := range roots[1:] {
			for {
				if _, ok := relativeWithin(common, root); ok {
					break
				}
				common = filepath.Dir(common)
			}
		}
		if common == string(filepath.Separator) {
			return result, fmt.Errorf("共通の公開先には同じディレクトリ配下の入力を指定してください")
		}
		for _, entries := range [][]registration{result.Entries, result.Directories} {
			for i := range entries {
				entries[i].Root = common
			}
		}
	}
	return result, nil
}

// A shell expansion is indistinguishable from an explicit file list. Infer a
// pattern only for a complete set of same-extension siblings.
func expandedFilePattern(paths []string) (dir, pattern string) {
	if len(paths) < 2 {
		return "", ""
	}
	dir = filepath.Dir(paths[0])
	extension := filepath.Ext(paths[0])
	seen := make(map[string]bool, len(paths))
	for _, name := range paths {
		if filepath.Dir(name) != dir || filepath.Ext(name) != extension || seen[name] {
			return "", ""
		}
		seen[name] = true
	}
	pattern = "*" + extension
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	matches := 0
	for _, entry := range entries {
		if !matchesInputPattern(pattern, entry.Name()) {
			continue
		}
		if !entry.Type().IsRegular() || !seen[filepath.Join(dir, entry.Name())] {
			return "", ""
		}
		matches++
	}
	if matches != len(paths) {
		return "", ""
	}
	return dir, pattern
}

func directoryInputPrefix(input string, keepPath bool) (string, error) {
	absolute, err := filepath.Abs(input)
	if err != nil {
		return "", err
	}
	name := filepath.Base(absolute)
	if keepPath {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		relative, inside := relativeWithin(cwd, absolute)
		if !inside {
			return "", fmt.Errorf("--keep-path は現在のディレクトリ配下を指定してください。別の場所には --as で公開先を指定できます")
		}
		name = filepath.ToSlash(relative)
	}
	if name == "." || name == "/" {
		return "/", nil
	}
	return normalizeFolder(name)
}
