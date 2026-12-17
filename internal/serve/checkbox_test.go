package serve

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCheckboxSource(t *testing.T) {
	prefix := "日本語🍁\n" + `<!-- <input type=checkbox> --><script>"<input type=checkbox>"</script><input disabled type=checkbox><input type=text value="checkbox">`
	first := `<INPUT title="a>b checked" TYPE='CHECKBOX' />`
	second := `<input type=checkbox CHECKED = "checked">`
	data := []byte(prefix + first + second)
	boxes := checkboxes(data)
	if len(boxes) != 2 {
		t.Fatal(boxes)
	}
	if got := string(boxes[0].toggle(data)); got != prefix+strings.Replace(first, "INPUT", "INPUT checked", 1)+second {
		t.Fatal(got)
	}
	if got := string(boxes[1].toggle(data)); got != prefix+first+"<input type=checkbox>" {
		t.Fatal(got)
	}
	marked, ranges := markChecks(data, "")
	if len(ranges) != 2 || ranges[0].From != len([]rune(prefix))+1+len("<INPUT") || strings.Count(string(marked), "data-serve-check=") != 2 {
		t.Fatal(ranges)
	}
}

func TestCheckboxSave(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	original := `<input type="checkbox">`
	p := registerFile(t, s, fixture(t, t.TempDir(), "tasks.html", original))
	version := sourceVersion(p.Path, []byte(original))
	if !strings.Contains(request(s, "GET", p.Route).Body.String(), version) {
		t.Fatal("missing version")
	}
	post := func(origin, route, index string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost:8787/__serve/check?page="+route+"&index="+index+"&checked=true", strings.NewReader("ignored"))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Serve-Check", "1")
		r.Header.Set("If-Match", version)
		w := httptest.NewRecorder()
		s.serveHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	const origin = "http://localhost:8787"
	post("https://example.org", p.Route, "0", 403)
	post(origin, "/else.html", "0", 404)
	post(origin, p.Route, "1", 400)
	post(origin, p.Route, "0", 200)
	post(origin, p.Route, "0", 409)
	got, err := os.ReadFile(p.Path)
	if err != nil || string(got) != `<input checked type="checkbox">` {
		t.Fatal(err, string(got))
	}
}
