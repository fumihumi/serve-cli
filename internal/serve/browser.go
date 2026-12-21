package serve

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/http"
)

//go:embed web/favicon.svg
var favicon []byte

func serveFavicon(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(favicon)
}

//go:embed web/client.js
var browserScript string

//go:embed web/portal.html
var portalSource string

var clientScript = "<script>" + browserScript + "</script>"

var portalTemplate = template.Must(template.New("portal").Parse(portalSource))
var portalHTML = renderPortal(false)
var notFoundHTML = renderPortal(true)

func renderPortal(notFound bool) []byte {
	var buf bytes.Buffer
	if err := portalTemplate.Execute(&buf, notFound); err != nil {
		panic(err)
	}
	return inject(buf.Bytes(), "")
}

func serveNotFound(w http.ResponseWriter, r *http.Request) {
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "iframe" && dest != "frame" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		w.Write(notFoundHTML)
	}
}
