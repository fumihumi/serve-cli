package serve

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestBrowserEditor(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	s.editorHost = "127.0.0.1:54321"
	origin := "http://" + s.editorHost
	dir := t.TempDir()
	p := registerFile(t, s, fixture(t, dir, "日本 語.html", "<p>元</p>"))
	fixture(t, dir, "asset.html", "private")
	registerFile(t, s, fixture(t, dir, "data.json", "{}"))
	registerFile(t, s, fixture(t, dir, "data.csv", "id,name"))
	call := func(action, route, from, version string, code int) string {
		t.Helper()
		r := httptest.NewRequest("POST", origin+"/"+action+"?page="+url.QueryEscape(route), strings.NewReader("変更"))
		r.Header.Set("Origin", from)
		r.Header.Set("If-Match", version)
		r.Header.Set("X-Serve-Editor", "1")
		w := httptest.NewRecorder()
		s.editHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", action, route, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	var loaded struct{ Text, Version string }
	body := call("load", p.Route, origin, "", 200)
	if err := json.Unmarshal([]byte(body), &loaded); err != nil || loaded.Text != "<p>元</p>" || loaded.Version == "" {
		t.Fatal(body)
	}
	call("load", "/asset.html", origin, "", 404)
	for _, route := range []string{"/data.json", "/data.csv"} {
		var doc struct{ Version string }
		if err := json.Unmarshal([]byte(call("load", route, origin, "", 200)), &doc); err != nil {
			t.Fatal(err)
		}
		call("save", route, origin, doc.Version, 200)
		if !strings.Contains(call("preview", route, origin, "", 200), "変更") {
			t.Errorf("missing preview for %s", route)
		}
	}
	call("save", p.Route, "http://localhost:8787", loaded.Version, 403)
	call("save", p.Route, origin, "", 409)
	call("save", p.Route, origin, loaded.Version, 200)
	if data, err := os.ReadFile(p.Path); err != nil || string(data) != "変更" {
		t.Fatal(string(data), err)
	}
	call("save", p.Route, origin, loaded.Version, 409)
	if err := os.Remove(p.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("asset.html", p.Path); err != nil {
		t.Fatal(err)
	}
	call("load", p.Route, origin, "", 404)
	delete(s.pages, p.Route)
	call("save", p.Route, origin, loaded.Version, 404)
}
