package serve

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/fumihumi/serve/internal/preview"
)

func wantsDataViewer(r *http.Request) bool {
	if r.URL.Query().Get("raw") == "1" {
		return false
	}
	return r.URL.Query().Get("view") == "1" || r.Header.Get("Sec-Fetch-Dest") == "document" || strings.Contains(r.Header.Get("Accept"), "text/html")
}
func serveDataViewer(w http.ResponseWriter, r *http.Request, file *os.File, info os.FileInfo, name string) {
	w.Header().Set("Vary", "Accept, Sec-Fetch-Dest")
	ext := strings.ToLower(path.Ext(name))
	if !wantsDataViewer(r) {
		switch ext {
		case ".gz":
			w.Header().Set("Content-Type", "application/gzip")
		case ".txt", ".log":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		case ".json":
			w.Header().Set("Content-Type", "application/json")
		case ".csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		}
		http.ServeContent(w, r, name, info.ModTime(), file)
		return
	}
	var source io.Reader = file
	if ext == ".gz" {
		reader, err := gzip.NewReader(file)
		if err != nil {
			http.Error(w, "gzip ファイルを展開できませんでした", http.StatusUnprocessableEntity)
			return
		}
		defer reader.Close()
		source = reader
	}
	data, err := preview.Data(source, name, info.Size(), *r.URL)
	if err != nil {
		if ext == ".gz" {
			http.Error(w, "gzip ファイルを展開できませんでした", http.StatusUnprocessableEntity)
			return
		}
		http.Error(w, "読み込みに失敗しました", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(inject(data, sourceStamp(info))))
}
