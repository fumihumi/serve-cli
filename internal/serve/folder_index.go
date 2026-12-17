package serve

import (
	"bytes"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fumihumi/serve/internal/preview"
)

func serveFolderIndex(w http.ResponseWriter, r *http.Request, prefix string, pages []page) {
	sort.Slice(pages, func(i, j int) bool { return pages[i].Route < pages[j].Route })
	escapedPrefix := (&url.URL{Path: prefix}).EscapedPath()
	var out strings.Builder
	fmt.Fprintf(&out, "<!doctype html><html lang=\"ja\" data-serve-folder=\"%s\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s — 目次</title><style>%s%s</style></head><body><main><header><div><span class=\"kind\">FOLDER</span><h1>%s</h1><p id=\"folder-count\" class=\"meta\">%d ファイル</p></div><a href=\"/\">ポータルへ</a></header><ul id=\"folder-pages\" class=\"contents\">", html.EscapeString(escapedPrefix), html.EscapeString(prefix), preview.ViewerCSS, indexCSS, html.EscapeString(strings.TrimPrefix(prefix, "/")), len(pages))
	for _, p := range pages {
		label := strings.TrimPrefix(p.Route, prefix)
		if label == "" {
			label = "/"
		}
		href := (&url.URL{Path: p.Route}).EscapedPath()
		fmt.Fprintf(&out, "<li><a href=\"%s\">%s</a></li>", html.EscapeString(href), html.EscapeString(label))
	}
	out.WriteString("</ul></main></body></html>")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(inject([]byte(out.String()), "")))
}

const indexCSS = `main{max-width:1100px;margin:auto}.contents{margin:0;padding:0;list-style:none;border:1px solid var(--border);border-radius:8px;overflow:hidden}.contents li+li{border-top:1px solid var(--border)}.contents li{display:flex;align-items:center}.contents a{flex:1;min-width:0;display:block;border:0;border-radius:0;padding:12px 16px;overflow-wrap:anywhere}.contents li:hover{background:var(--surface)}.contents :is(.unpublish,.trash){width:32px;height:32px;margin:0 10px;flex:none;border:0;border-radius:6px;background:transparent;color:var(--muted);cursor:pointer;font:20px/1 system-ui}.contents .trash{font-size:16px;margin-left:0}.contents :is(.unpublish,.trash):is(:hover,:focus-visible){background:#f8717126;color:#f87171}`
