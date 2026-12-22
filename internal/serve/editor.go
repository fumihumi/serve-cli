package serve

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fumihumi/serve/internal/preview"
)

//go:embed web/editor/index.html
var editorHTML []byte

//go:embed web/editor/editor.min.js
var editorJS []byte

const editLimit = 4 << 20

// Keep user-supplied HTML on the preview origin. Only the editor can issue
// same-origin POSTs with the custom header. Never serve mounted files here.
func (s *server) editHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; script-src 'self'; style-src 'unsafe-inline' http: https:; img-src data: http: https:; font-src data: http: https:; connect-src 'self'; frame-src 'self'; form-action 'none'")
	if r.Host != s.editorHost {
		http.Error(w, "host mismatch", 403)
		return
	}
	if r.URL.Path == "/trash" {
		// The popup posts its result to the preview tab. Keep it top-level and
		// accept destructive requests only from this origin.
		h.Del("Cross-Origin-Opener-Policy")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'")
		s.trashConfirmationHTTP(w, r)
		return
	}
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/":
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(editorHTML)
		case "/__serve/favicon.svg":
			serveFavicon(w)
		case "/editor.js":
			h.Set("Content-Type", "text/javascript")
			w.Write(editorJS)
		case "/trash-confirmation.js":
			h.Set("Content-Type", "text/javascript")
			w.Write(trashConfirmationJS)
		case "/events":
			s.events(w, r)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+s.editorHost || r.Header.Get("X-Serve-Editor") != "1" {
		http.Error(w, "編集画面から操作してください", 403)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, editLimit))
	if err != nil || !utf8.Valid(data) {
		http.Error(w, "UTF-8・4 MiB 以内のファイルに対応しています", 413)
		return
	}
	route := r.URL.Query().Get("page")
	if r.URL.Path == "/rename" {
		version := r.Header.Get("If-Match")
		s.renameRequest(w, route, string(data), &version)
		return
	}
	if r.URL.Path == "/preview" {
		ext := strings.ToLower(filepath.Ext(route))
		h.Set("Content-Type", "text/plain; charset=utf-8")
		switch ext {
		case ".html", ".htm":
			marked, ranges := markChecks(data, "")
			writeJSON(w, map[string]any{"html": string(marked), "ranges": ranges})
			return
		case ".json", ".csv", ".txt", ".log":
			theme := "dark"
			if r.URL.Query().Get("theme") == "light" {
				theme = "light"
			}
			fmt.Fprintf(w, `<!doctype html><html data-serve-theme="%s"><style>%s main{padding:16px}</style><main>%s</main></html>`, theme, preview.ViewerCSS, preview.DataFragment(data, ext))
			return
		case ".md", ".markdown":
			out, err := preview.Markdown(data, route)
			if err != nil {
				http.Error(w, "変換できません", 400)
				return
			}
			w.Write(out)
		default:
			http.NotFound(w, r)
		}
		return
	}
	s.editFile(w, r, route, data)
}

func (s *server) editFile(w http.ResponseWriter, r *http.Request, route string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[route]
	if ok && strings.EqualFold(filepath.Ext(p.Path), ".gz") {
		http.Error(w, "gzip ファイルは読み取り専用です", http.StatusForbidden)
		return
	}
	if !ok || !previewFile(p.Path) {
		http.NotFound(w, r)
		return
	}
	for _, m := range s.mounts {
		if m.Dir != p.Root || m.Prefix != p.MountPrefix {
			continue
		}
		name, ok := relativeWithin(m.Dir, p.Path)
		if !ok {
			break
		}
		dir, err := m.Root.OpenRoot(filepath.Dir(name))
		if err != nil {
			break
		}
		defer dir.Close()
		name = filepath.Base(name)
		info, err := dir.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			break
		}
		if info.Size() > editLimit {
			http.Error(w, "4 MiB を超えるファイルです", 413)
			return
		}
		raw, err := dir.ReadFile(name)
		if err != nil || !utf8.Valid(raw) {
			http.Error(w, "UTF-8 として読み込めません", 400)
			return
		}
		version := func(b []byte) string { return sourceVersion(p.Path, b) }
		if r.URL.Path == "/load" {
			writeJSON(w, map[string]string{
				"text": string(raw), "version": version(raw), "url": p.URL, "path": p.Path, "source": sourceStamp(info),
			})
			return
		}
		if r.Header.Get("If-Match") != version(raw) {
			http.Error(w, "外部で変更されました。編集内容をコピーしてから再読み込みしてください", 409)
			return
		}
		switch r.URL.Path {
		case "/__serve/check":
			ext := strings.ToLower(filepath.Ext(name))
			index, err := strconv.Atoi(r.URL.Query().Get("index"))
			boxes := checkboxes(raw)
			if (ext != ".html" && ext != ".htm") || err != nil || index < 0 || index >= len(boxes) {
				http.Error(w, "対象のチェックボックスが見つかりません", 400)
				return
			}
			box := boxes[index]
			desired, err := strconv.ParseBool(r.URL.Query().Get("checked"))
			if err != nil {
				http.Error(w, "invalid state", 400)
				return
			}
			if desired == (box.from != box.to) {
				writeJSON(w, map[string]string{"version": version(raw)})
				return
			}
			data = box.toggle(raw)
			if len(data) > editLimit {
				http.Error(w, "4 MiB を超えるファイルです", 413)
				return
			}
			fallthrough
		case "/save":
			if info.Mode().Perm()&0222 == 0 {
				http.Error(w, "保存できません。書き込み権限を確認してください", 500)
				return
			}
			stamp, err := replaceSource(dir, name, data, info.Mode().Perm())
			if err != nil {
				http.Error(w, "保存できません。書き込み権限を確認してください", 500)
				return
			}
			writeJSON(w, map[string]string{"version": version(data), "source": stamp})
		case "/vscode":
			if exec.Command("/usr/bin/open", "-a", "Visual Studio Code", p.Path).Run() != nil {
				http.Error(w, "VS Code を開けません", 500)
				return
			}
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
		return
	}
	http.Error(w, "登録済みの通常ファイルのみ編集できます", 404)
}

func replaceSource(dir *os.Root, name string, data []byte, mode os.FileMode) (string, error) {
	tmp := ".serve-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer dir.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	var info os.FileInfo
	if err == nil {
		info, err = f.Stat()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := dir.Rename(tmp, name); err != nil {
		return "", err
	}
	return sourceStamp(info), nil
}
