package serve

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fumihumi/serve/internal/preview"
)

type excludeOption struct {
	Enabled bool
	Kinds   string
}

func (o *excludeOption) String() string {
	if o.Kinds != "" {
		return o.Kinds
	}
	return strconv.FormatBool(o.Enabled)
}
func (o *excludeOption) IsBoolFlag() bool { return true }
func (o *excludeOption) Set(value string) error {
	if value == "true" || value == "false" {
		o.Enabled = value == "true"
		return nil
	}
	if _, err := formatNames(value); err != nil {
		return err
	}
	o.Enabled = true
	o.Kinds = value
	return nil
}

type fileFilter struct {
	Include  map[string]bool
	Exclude  map[string]bool
	Patterns []string `json:",omitempty"`
}

func formatNames(value string) ([]string, error) {
	names := []string{}
	for _, name := range strings.Split(value, ",") {
		name = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), ".")
		switch name {
		case "htm":
			name = "html"
		case "markdown":
			name = "md"
		}
		switch name {
		case "html", "md", "json", "csv", "txt", "log":
			names = append(names, name)
		default:
			return nil, fmt.Errorf("形式 %q は未対応です。html, md, json, csv, txt, log を指定してください", name)
		}
	}
	return names, nil
}
func makeFileFilter(only string, onlySet bool, exclude excludeOption, flags map[string]bool) (fileFilter, error) {
	filter := fileFilter{Include: map[string]bool{}, Exclude: map[string]bool{}}
	if onlySet {
		names, err := formatNames(only)
		if err != nil {
			return filter, err
		}
		for _, name := range names {
			filter.Include[name] = true
		}
	}
	for name, on := range flags {
		if !on {
			continue
		}
		if exclude.Enabled {
			filter.Exclude[name] = true
		} else {
			filter.Include[name] = true
		}
	}
	if exclude.Kinds != "" && exclude.Enabled {
		names, err := formatNames(exclude.Kinds)
		if err != nil {
			return filter, err
		}
		for _, name := range names {
			filter.Exclude[name] = true
		}
	}
	if exclude.Enabled && len(filter.Exclude) == 0 {
		return filter, fmt.Errorf("除外する形式を --exclude --json や --exclude=json,csv のように指定してください")
	}
	return filter, nil
}
func (f *fileFilter) Ignore(value string) error {
	names, err := formatNames(value)
	if err != nil {
		return err
	}
	if f.Exclude == nil {
		f.Exclude = map[string]bool{}
	}
	for _, name := range names {
		f.Exclude[name] = true
	}
	return nil
}
func (f fileFilter) Allows(name string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	switch ext {
	case "gz":
		ext = strings.TrimPrefix(preview.DataExtension(name), ".")
	case "htm":
		ext = "html"
	case "markdown":
		ext = "md"
	}
	if (len(f.Include) != 0 && !f.Include[ext]) || f.Exclude[ext] {
		return false
	}
	if len(f.Patterns) == 0 {
		return true
	}
	base := filepath.Base(name)
	for _, pattern := range f.Patterns {
		if matchesInputPattern(pattern, base) {
			return true
		}
	}
	return false
}

func matchesInputPattern(pattern, name string) bool {
	if strings.HasPrefix(name, ".") && !strings.HasPrefix(pattern, ".") {
		return false
	}
	matched, _ := filepath.Match(pattern, name)
	return matched
}

// Accept documented options on either side of inputs, keeping values and -- intact.
func normalizeCLIArgs(args []string) []string {
	values := map[string]bool{"port": true, "idle-timeout": true, "restore": true, "as": true, "id": true, "only": true, "ignore": true, "grep": true}
	options, inputs := []string{}, []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(append(options, "--"), append(inputs, args[i+1:]...)...)
		}
		for short, long := range map[string]string{"-g": "--grep", "-j": "--json", "-p": "--port"} {
			if arg == short || strings.HasPrefix(arg, short+"=") {
				arg = long + strings.TrimPrefix(arg, short)
				break
			}
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			options = append(options, arg)
			name := strings.TrimLeft(arg, "-")
			if !strings.Contains(name, "=") && values[name] && i+1 < len(args) {
				i++
				options = append(options, args[i])
			} else if !strings.Contains(name, "=") && values[name] {
				options[len(options)-1] = arg + "="
			} else if name == "exclude" && i+1 < len(args) {
				if _, err := formatNames(args[i+1]); err == nil {
					i++
					options[len(options)-1] = "--exclude=" + args[i]
				}
			}
		} else {
			inputs = append(inputs, arg)
		}
	}
	return append(options, inputs...)
}
