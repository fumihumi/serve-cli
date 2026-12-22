// Package preview renders local Markdown, JSON, CSV, and plain text as HTML.
package preview

import (
	"bytes"
	"html"
	"path"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	htmlrenderer "github.com/yuin/goldmark/renderer/html"
)

const markdownCSS = `:root{color-scheme:light dark}body{font:16px/1.75 system-ui,sans-serif;margin:0;padding:32px 24px}main{max-width:880px;margin:auto}pre{padding:16px;overflow:auto;background:light-dark(#f3f4f6,#20242a);border-radius:8px}code{font-family:ui-monospace,monospace}img{max-width:100%}table{border-collapse:collapse}th,td{border:1px solid #888;padding:6px 12px}blockquote{border-left:4px solid #888;margin-left:0;padding-left:16px}a{color:light-dark(#0969da,#79b8ff)}`

// Markdown renders a Markdown document, preserving embedded HTML.
func Markdown(data []byte, name string) ([]byte, error) {
	var out bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()), goldmark.WithRendererOptions(htmlrenderer.WithUnsafe()))
	if err := md.Convert(data, &out); err != nil {
		return nil, err
	}
	return []byte("<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>" + html.EscapeString(path.Base(name)) + "</title><style>" + markdownCSS + "</style></head><body><main>" + out.String() + "</main></body></html>"), nil
}
