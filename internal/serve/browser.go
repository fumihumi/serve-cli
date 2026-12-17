package serve

import (
	_ "embed"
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
var portalHTML []byte

var clientScript = "<script>" + browserScript + "</script>"
