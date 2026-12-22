package preview

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxPreviewBytes = 1 << 20
	maxJSONText     = 256 << 10
	maxCSVRows      = 500
	maxCSVColumns   = 50
	maxCellBytes    = 4096
	maxTableBytes   = 2 << 20
)

var rotatedLog = regexp.MustCompile(`\.log\.[0-9]+$`)

// DataExtension returns the viewer format, including supported gzip wrappers.
func DataExtension(name string) string {
	name = strings.ToLower(path.Base(name))
	if strings.HasSuffix(name, ".gz") {
		name = strings.TrimSuffix(name, ".gz")
		if rotatedLog.MatchString(name) {
			return ".log"
		}
	}
	switch ext := path.Ext(name); ext {
	case ".txt", ".log", ".json", ".csv":
		return ext
	}
	return ""
}

// Data renders a bounded JSON, CSV, or plain text preview with a link to the original file.
func Data(file io.Reader, name string, size int64, pageURL url.URL) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxPreviewBytes+1))
	if err != nil {
		return nil, err
	}
	ext := DataExtension(name)
	kind := strings.ToUpper(strings.TrimPrefix(ext, "."))
	if strings.EqualFold(path.Ext(name), ".gz") {
		kind += " · GZIP · 読み取り専用"
	}
	rawURL := pageURL
	q := rawURL.Query()
	q.Set("raw", "1")
	q.Del("view")
	rawURL.RawQuery = q.Encode()
	var out strings.Builder
	fmt.Fprintf(&out, "<!doctype html><html lang=\"ja\" data-serve-viewer><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title><style>%s</style></head><body><main><header><div><span class=\"kind\">%s</span><h1>%s</h1><p class=\"meta\">%s · %d bytes</p></div><a href=\"%s\" download=\"%s\">元ファイルを保存</a></header>", html.EscapeString(path.Base(name)), ViewerCSS, kind, html.EscapeString(path.Base(name)), html.EscapeString(pageURL.Path), size, html.EscapeString(rawURL.String()), html.EscapeString(path.Base(name)))
	out.WriteString(DataFragment(data, ext))
	out.WriteString("</main></body></html>")
	return []byte(out.String()), nil
}

// DataFragment renders the preview body shared by the viewer and editor.
func DataFragment(data []byte, ext string) string {
	truncated := len(data) > maxPreviewBytes
	if truncated {
		end := maxPreviewBytes
		for end > 0 && !utf8.RuneStart(data[end]) {
			end--
		}
		data = data[:end]
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var content string
	var notices []string
	switch ext {
	case ".json":
		content, notices = jsonPreview(data, truncated)
	case ".txt", ".log":
		if truncated {
			notices = append(notices, "サイズが大きいため、先頭部分のみ表示しています。全体は元ファイルを保存して確認できます。")
		}
		if !utf8.Valid(data) {
			notices = append(notices, "UTF-8 として読み取れない文字があります。")
		}
		content = `<pre class="txt"><code>` + html.EscapeString(string(data)) + "</code></pre>"
	case ".csv":
		content, notices = csvPreview(data, truncated)
	}
	var out strings.Builder
	for _, notice := range notices {
		fmt.Fprintf(&out, "<p class=\"notice\">%s</p>", html.EscapeString(notice))
	}
	out.WriteString(content)
	return out.String()
}

// Bound indentation expansion as well as input size, including unusually deep JSON.
func canIndentJSON(data []byte) bool {
	estimate, depth := len(data), 0
	quoted, escaped := false, false
	for _, c := range data {
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			estimate += 2*depth + 1
		case '}', ']':
			depth--
			estimate += 2*max(depth, 0) + 1
		case ',':
			estimate += 2*depth + 1
		case ':':
			estimate++
		}
		if depth > 64 || estimate > maxJSONText {
			return false
		}
	}
	return estimate <= maxJSONText
}
func shortText(value string, limit int) (string, bool) {
	if len(value) <= limit {
		return value, false
	}
	end := limit
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + "…", true
}
func jsonPreview(data []byte, truncated bool) (string, []string) {
	var notices []string
	text := string(data)
	if truncated {
		notices = append(notices, "サイズが大きいため、先頭部分のみ表示しています。全体は元ファイルを保存して確認できます。")
	} else if !json.Valid(data) {
		notices = append(notices, "JSON の形式が不正なため、元の内容を表示しています。")
	} else if canIndentJSON(data) {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, data, "", "  "); err == nil {
			text = pretty.String()
		}
	} else {
		notices = append(notices, "表示量を抑えるため、整形せず元の内容を表示しています。")
	}
	text, cut := shortText(text, maxJSONText)
	if cut && !truncated {
		notices = append(notices, "プレビューは先頭 256 KiB までです。")
	}
	return "<pre class=\"json\"><code>" + html.EscapeString(text) + "</code></pre>", notices
}
func csvPreview(data []byte, truncated bool) (string, []string) {
	notices := []string{}
	if truncated {
		notices = append(notices, "ファイルの先頭 1 MiB を読み取って表示しています。")
	}
	if !truncated && !utf8.Valid(data) {
		return "", []string{"CSV は UTF-8 に対応しています。元ファイルを保存して確認してください。"}
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = true
	// Include a header and one extra row to detect a clipped table without reading the full file.
	records := make([][]string, 0)
	columns := 0
	limitedColumns, limitedCells := false, false
	for len(records) < maxCSVRows+2 {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if !truncated {
				notices = append(notices, "CSV を読み取れませんでした: "+err.Error())
			}
			break
		}
		if len(row) > maxCSVColumns {
			row = row[:maxCSVColumns]
			limitedColumns = true
		}
		copyRow := make([]string, len(row))
		for i, cell := range row {
			var cut bool
			copyRow[i], cut = shortText(cell, maxCellBytes)
			limitedCells = limitedCells || cut
		}
		records = append(records, copyRow)
		columns = max(columns, len(copyRow))
	}
	if len(records) == 0 {
		return "<p class=\"meta\">表示できる行がありません。</p>", notices
	}
	limitedRows := len(records) > maxCSVRows+1
	if limitedRows {
		records = records[:maxCSVRows+1]
	}
	var table strings.Builder
	table.WriteString("<div class=\"table-wrap\"><table><thead><tr><th scope=\"col\" class=\"number\">#</th>")
	for i := 0; i < columns; i++ {
		label := fmt.Sprintf("列 %d", i+1)
		if i < len(records[0]) && records[0][i] != "" {
			label = records[0][i]
		}
		fmt.Fprintf(&table, "<th scope=\"col\">%s</th>", html.EscapeString(label))
	}
	table.WriteString("</tr></thead><tbody>")
	count := 0
	for i, row := range records[1:] {
		var cells strings.Builder
		fmt.Fprintf(&cells, "<tr><th scope=\"row\" class=\"number\">%d</th>", i+1)
		for j := 0; j < columns; j++ {
			value := ""
			if j < len(row) {
				value = row[j]
			}
			fmt.Fprintf(&cells, "<td>%s</td>", html.EscapeString(value))
		}
		cells.WriteString("</tr>")
		if table.Len()+cells.Len() > maxTableBytes {
			limitedRows = true
			break
		}
		table.WriteString(cells.String())
		count++
	}
	table.WriteString("</tbody></table></div>")
	fmt.Fprintf(&table, "<p class=\"meta\">%d 行 × %d 列 · 先頭行をヘッダーとして表示</p>", count, columns)
	if truncated || limitedRows || limitedColumns || limitedCells {
		notices = append(notices, "プレビューのみ表示しています（最大 1 MiB・500 行・50 列、長いセルは省略）。全体は元ファイルを保存して確認できます。")
	}
	return table.String(), notices
}

// ViewerCSS is shared by the data viewer, editor preview, and folder index.
const ViewerCSS = `:root{color-scheme:dark;--bg:#101319;--text:#e5eaf2;--muted:#a5b1c2;--surface:#181c24;--border:#343b48;--accent:#a8c7ff}:root[data-serve-theme="light"]{color-scheme:light;--bg:#fff;--text:#182230;--muted:#64748b;--surface:#f8fafc;--border:#dce2eb;--accent:#174baf}*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font:14px/1.6 system-ui,sans-serif}main{padding:56px 32px 28px;min-width:0}header{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;flex-wrap:wrap;margin-bottom:24px}h1{font-size:24px;line-height:1.4;margin:4px 0;overflow-wrap:anywhere}.kind{color:var(--muted);font-size:11px;letter-spacing:.12em}.meta{font-size:12px;color:var(--muted);overflow-wrap:anywhere;margin:8px 0}a{color:var(--accent);text-decoration:none;border:1px solid var(--border);border-radius:6px;padding:6px 10px}.notice{border-left:3px solid var(--accent);background:var(--surface);padding:12px 16px;font-size:13px}pre.txt{white-space:pre-wrap;overflow-wrap:anywhere}.txt,.json{font:13px/1.7 ui-monospace,monospace;white-space:pre;overflow:auto;max-height:75vh;background:var(--surface);border:1px solid var(--border);border-radius:8px;padding:20px;tab-size:2}.table-wrap{overflow:auto;max-height:72vh;border:1px solid var(--border);border-radius:8px}table{border-collapse:separate;border-spacing:0;width:100%;font-size:13px}th,td{text-align:left;vertical-align:top;padding:8px 12px;border-right:1px solid var(--border);border-bottom:1px solid var(--border);max-width:420px;min-width:100px;white-space:pre-wrap;overflow-wrap:anywhere}thead th{position:sticky;top:0;z-index:1;background:var(--surface)}tbody tr:nth-child(even){background:var(--surface)}.number{min-width:48px;color:var(--muted);font-weight:400;font-variant-numeric:tabular-nums}tbody th{background:var(--bg)}@media(max-width:700px){main{padding:56px 20px 20px}}`
