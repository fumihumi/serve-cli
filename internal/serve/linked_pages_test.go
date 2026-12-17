package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLinkedPublicationLifecycle(t *testing.T) {
	for _, stop := range []string{"sidebar", "file", "folder", "group"} {
		t.Run(stop, func(t *testing.T) {
			s := newServer(config{Port: 8787})
			defer s.closeRoots()
			dir := t.TempDir()
			a := registerFile(t, s, fixture(t, dir, "docs/a.md", "# A"))
			b := fixture(t, dir, "docs/b.md", "# B")
			fixture(t, dir, "docs/c.md", "# C")
			fixture(t, dir, "docs/d.md", "# D")
			other := registerFile(t, s, fixture(t, dir, "other/keep.md", "# Keep"))
			// Give the root page a named mount so folder/group stop can select it
			// even though the linked descendants are published on another mount.
			parent, err := s.register(registration{Path: a.Path, Root: dir, Prefix: "/named/"})
			if err != nil {
				t.Fatal(err)
			}
			bRoute, cRoute, dRoute := "/b.md", "/c.md", "/d.md"
			link := func(method, from, to string, authorized bool) *httptest.ResponseRecorder {
				t.Helper()
				query := url.Values{"parent": {from}, "page": {to}}
				r := httptest.NewRequest(method, "http://localhost:8787/__serve/linked-page?"+query.Encode(), nil)
				if authorized {
					r.Header.Set("Origin", "http://localhost:8787")
					r.Header.Set("X-Serve-Link", "1")
				}
				w := httptest.NewRecorder()
				s.serveHTTP(w, r)
				return w
			}
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				if got := request(s, method, bRoute+"?mode=1#b").Code; got != http.StatusNotFound {
					t.Fatalf("unpublished %s returned %d", method, got)
				}
			}
			if got := link("GET", parent.Route, bRoute, false); got.Code != 200 || !strings.Contains(got.Body.String(), `"Published":false`) || len(s.navigationPages()) != 3 {
				t.Fatalf("preview changed publication state: %d %s", got.Code, got.Body)
			}
			if got := link("POST", parent.Route, bRoute, false).Code; got != http.StatusForbidden {
				t.Fatalf("unauthorized publish returned %d", got)
			}
			for _, pair := range [][2]string{
				{parent.Route, bRoute}, {parent.Route, cRoute}, {cRoute, dRoute},
				{dRoute, cRoute}, {dRoute, bRoute}, {dRoute, parent.Route},
			} {
				if got := link("POST", pair[0], pair[1], true).Code; got != 200 {
					t.Fatalf("publish %s → %s returned %d", pair[0], pair[1], got)
				}
			}
			if got := registerFile(t, s, b); got.ParentRoute != parent.Route {
				t.Fatalf("explicit registration changed parent: %+v", got)
			}
			for _, p := range s.navigationPages() {
				want := map[string]string{bRoute: parent.Route, cRoute: parent.Route, dRoute: cRoute}
				if p.ParentURL != want[p.URL] {
					t.Fatalf("unexpected navigation parent: %+v", p)
				}
			}
			if got := request(s, "GET", bRoute+"?mode=1#b"); got.Code != 200 || !strings.Contains(got.Body.String(), `id="b"`) {
				t.Fatalf("published target unavailable: %d %s", got.Code, got.Body)
			}

			var undo string
			var result folderResult
			switch stop {
			case "sidebar":
				closed := s.closeNavigationItem(parent.Route)
				result.Removed, undo = closed.Removed, closed.Undo
			case "file", "folder", "group":
				var req folderRequest
				switch stop {
				case "file":
					req.Route = parent.Route
				case "folder":
					req.Prefix = "/named/"
				case "group":
					for _, group := range groupStatus(s.snapshot()) {
						if group.Prefix == "/named/" {
							req.ID = group.ID
						}
					}
				}
				body, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				s.controlHTTP(w, httptest.NewRequest("POST", "/remove", strings.NewReader(string(body))))
				if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil {
					t.Fatalf("remove response: %d %s (%v)", w.Code, w.Body, err)
				}
			}
			if result.Removed != 4 || len(s.navigationPages()) != 2 {
				t.Fatalf("unexpected cascade: %+v, %+v", result, s.navigationPages())
			}
			for _, route := range []string{parent.Route, bRoute, cRoute, dRoute} {
				if got := request(s, "GET", route).Code; got != 404 {
					t.Fatalf("removed page %s returned %d", route, got)
				}
			}
			if got := request(s, "GET", other.Route).Code; got != 200 {
				t.Fatalf("unrelated page returned %d", got)
			}
			if got := link("POST", parent.Route, bRoute, true).Code; got != 404 {
				t.Fatalf("a closed parent published another page: %d", got)
			}
			if undo != "" {
				if err := s.undoClose(undo); err != nil {
					t.Fatal(err)
				}
				if p := s.pages[dRoute]; p.ParentRoute != cRoute || len(s.pages) != 6 {
					t.Fatalf("undo did not restore the tree: %+v", s.pages)
				}
			}
		})
	}
}
