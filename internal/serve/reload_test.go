package serve

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveReloadTracksPublishedPath(t *testing.T) {
	s := newServer(config{Port: 8787})
	defer s.closeRoots()
	dir := t.TempDir()
	p := registerFile(t, s, fixture(t, dir, "page.md", "# Original"))
	info, err := os.Stat(p.Path)
	if err != nil {
		t.Fatal(err)
	}
	initial := sourceStamp(info)
	if body := request(s, http.MethodGet, p.Route).Body.String(); !strings.Contains(body, `data-serve-source="`+initial+`"`) {
		t.Fatal("preview has no source stamp")
	}

	// Changes between serving the preview and connecting the event stream must still reload the tab.
	fixture(t, dir, "page.md", "# Before connecting")
	server := httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	defer server.Close()
	query := url.Values{"page": {p.Route}, "source": {initial}}
	req, err := http.NewRequest(http.MethodGet, server.URL+"/__serve/events?"+query.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "localhost:8787"
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	readEvent := func() string {
		t.Helper()
		var event strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			event.WriteString(line)
			if line == "\n" {
				return event.String()
			}
		}
	}
	checkSourceEvent := func() {
		t.Helper()
		info, err := os.Stat(p.Path)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("event: source\ndata: %s\n\n", sourceStamp(info))
		if got := readEvent(); got != want {
			t.Fatalf("source event: got %q, want %q", got, want)
		}
	}
	if initialEvent := readEvent(); !strings.HasPrefix(initialEvent, "event: revision\n") {
		t.Fatalf("initial event: %s", initialEvent)
	}
	checkSourceEvent()
	fixture(t, dir, "page.md", "# Saved on the same inode")
	checkSourceEvent()

	info, err = os.Stat(p.Path)
	if err != nil {
		t.Fatal(err)
	}
	tmp := fixture(t, dir, "swap.tmp", "# Saved on the next inode")
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p.Path); err != nil {
		t.Fatal(err)
	}
	checkSourceEvent()
}
