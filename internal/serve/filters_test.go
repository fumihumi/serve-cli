package serve

import (
	"reflect"
	"testing"
)

func TestFileFilters(t *testing.T) {
	for _, tt := range []struct {
		only    string
		ignore  string
		onlySet bool
		exclude excludeOption
		flags   map[string]bool
		yes, no []string
	}{
		{only: "html,csv", onlySet: true, yes: []string{"a.html", "a.htm", "a.csv"}, no: []string{"a.json", "a.md"}},
		{flags: map[string]bool{"html": true, "csv": true}, yes: []string{"a.html", "a.csv"}, no: []string{"a.json"}},
		{exclude: excludeOption{Enabled: true}, flags: map[string]bool{"json": true}, yes: []string{"a.html", "a.csv", "a.markdown"}, no: []string{"a.json"}},
		{only: "html,csv", onlySet: true, exclude: excludeOption{Enabled: true, Kinds: "csv"}, yes: []string{"a.html"}, no: []string{"a.csv", "a.json"}},
		{only: ".markdown,JSON", onlySet: true, yes: []string{"a.MD", "a.markdown", "a.JSON"}, no: []string{"a.csv"}},
		{ignore: "json", yes: []string{"a.html", "a.md", "a.csv"}, no: []string{"a.json", "a.JSON"}},
		{only: "html,csv", onlySet: true, ignore: "csv", yes: []string{"a.html"}, no: []string{"a.csv", "a.json"}},
		{flags: map[string]bool{"html": true, "csv": true}, ignore: "json,csv", yes: []string{"a.html"}, no: []string{"a.csv", "a.md", "a.json"}},
	} {
		f, err := makeFileFilter(tt.only, tt.onlySet, tt.exclude, tt.flags)
		if err != nil {
			t.Fatal(err)
		}
		if tt.ignore != "" {
			if err := f.Ignore(tt.ignore); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range tt.yes {
			if !f.Allows(name) {
				t.Fatalf("%s excluded: %+v", name, tt)
			}
		}
		for _, name := range tt.no {
			if f.Allows(name) {
				t.Fatalf("%s included: %+v", name, tt)
			}
		}
	}
	if _, err := makeFileFilter("yaml", true, excludeOption{}, nil); err == nil {
		t.Fatal("unknown format accepted")
	}
	if _, err := makeFileFilter("", false, excludeOption{Enabled: true}, nil); err == nil {
		t.Fatal("empty exclude accepted")
	}
	for _, invalid := range []string{"", "yaml"} {
		var f fileFilter
		if err := f.Ignore(invalid); err == nil {
			t.Fatalf("invalid ignore accepted: %q", invalid)
		}
	}
}
func TestNormalizeCLIArgs(t *testing.T) {
	for _, tt := range []struct{ in, out []string }{
		{[]string{"docs/", "--html", "--csv"}, []string{"--html", "--csv", "docs/"}},
		{[]string{"status", "--json"}, []string{"--json", "status"}},
		{[]string{"status", "-g", "report", "-j", "-p", "9000"}, []string{"--grep", "report", "--json", "--port", "9000", "status"}},
		{[]string{"-p=9000", "status", "-g=report", "-j=false"}, []string{"--port=9000", "--grep=report", "--json=false", "status"}},
		{[]string{"--grep", "-j", "status"}, []string{"--grep", "-j", "status"}},
		{[]string{"--", "-g", "-j", "-p"}, []string{"--", "-g", "-j", "-p"}},
		{[]string{"stop", "--id", "g-1234"}, []string{"--id", "g-1234", "stop"}},
		{[]string{"docs/", "--only", "html,csv"}, []string{"--only", "html,csv", "docs/"}},
		{[]string{"docs/", "--ignore", "json,csv"}, []string{"--ignore", "json,csv", "docs/"}},
		{[]string{"--exclude", "json,csv", "docs/"}, []string{"--exclude=json,csv", "docs/"}},
		{[]string{"docs/", "--", "other/"}, []string{"--", "docs/", "other/"}},
		{[]string{"--as", "preview", "--", "docs/", "--json"}, []string{"--as", "preview", "--", "docs/", "--json"}},
	} {
		if got := normalizeCLIArgs(tt.in); !reflect.DeepEqual(got, tt.out) {
			t.Fatalf("%v: got %v want %v", tt.in, got, tt.out)
		}
	}
}
