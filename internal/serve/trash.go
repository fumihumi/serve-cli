package serve

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var (
	errTrashMissing = errors.New("公開中の元ファイルが見つかりません")
	errTrashChanged = errors.New("確認中に元ファイルが変更されました")
)

//go:embed web/trash_confirmation.html
var trashConfirmationHTML string

//go:embed web/trash_confirmation.js
var trashConfirmationJS []byte

var trashConfirmationTemplate = template.Must(template.New("trash").Parse(trashConfirmationHTML))

type trashConfirmation struct {
	page
	filename string
	info     os.FileInfo
	expires  time.Time
}

func (s *server) startTrashHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.editorHost == "" {
		http.NotFound(w, r)
		return
	}
	query := url.Values{
		"page":   {r.URL.Query().Get("page")},
		"return": {"http://" + r.Host},
	}
	http.Redirect(w, r, "http://"+s.editorHost+"/trash?"+query.Encode(), http.StatusSeeOther)
}

func (s *server) trashConfirmationHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		origin := r.URL.Query().Get("return")
		if origin != fmt.Sprintf("http://localhost:%d", s.cfg.Port) && origin != fmt.Sprintf("http://127.0.0.1:%d", s.cfg.Port) {
			http.Error(w, "origin mismatch", http.StatusForbidden)
			return
		}
		token, filename, err := s.prepareTrash(r.URL.Query().Get("page"))
		data := struct{ Origin, Token, Filename, Error string }{Origin: origin, Token: token, Filename: filename}
		if err != nil {
			data.Error = err.Error()
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = trashConfirmationTemplate.Execute(w, data)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+s.editorHost || r.Header.Get("X-Serve-Trash") != "1" {
		http.Error(w, "origin mismatch", http.StatusForbidden)
		return
	}
	s.mu.Lock()
	token := r.Header.Get("X-Serve-Trash-Token")
	target, ok := s.trashConfirmations[token]
	delete(s.trashConfirmations, token)
	s.mu.Unlock()
	if !ok || !time.Now().Before(target.expires) {
		http.Error(w, "確認の有効期限が切れました。もう一度操作してください。", http.StatusConflict)
		return
	}
	if err := s.trashPage(target, moveToTrash); err != nil {
		if errors.Is(err, errTrashChanged) {
			http.Error(w, err.Error(), http.StatusConflict)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) prepareTrash(route string) (token, filename string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[route]
	if !ok || !validPreviewRoute(route) {
		return "", "", errTrashMissing
	}
	filename, info, err := s.trashTargetLocked(p)
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	for id, target := range s.trashConfirmations {
		if !now.Before(target.expires) {
			delete(s.trashConfirmations, id)
		}
	}
	if len(s.trashConfirmations) >= 64 {
		return "", "", errors.New("確認を開きすぎました。少し待ってからやり直してください。")
	}
	if s.trashConfirmations == nil {
		s.trashConfirmations = make(map[string]trashConfirmation)
	}
	token = rand.Text()
	s.trashConfirmations[token] = trashConfirmation{p, filename, info, now.Add(2 * time.Minute)}
	return token, filename, nil
}

func moveToTrash(filename string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/trash", "-s", filename).Run(); err != nil {
		return errors.New("macOS のゴミ箱へ移動できませんでした")
	}
	return nil
}

// trashTargetLocked verifies the source through its mount before resolving a
// native path. The caller holds s.mu.
func (s *server) trashTargetLocked(p page) (string, os.FileInfo, error) {
	for _, m := range s.mounts {
		if !pageUsesMount(p, m.Dir, m.Prefix) {
			continue
		}
		name, inside := relativeWithin(m.Dir, p.Path)
		if !inside {
			break
		}
		info, err := m.Root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			break
		}
		filename, err := filepath.EvalSymlinks(p.Path)
		if err != nil {
			break
		}
		nativeInfo, err := os.Lstat(filename)
		if err == nil && os.SameFile(info, nativeInfo) {
			return filename, info, nil
		}
		break
	}
	return "", nil, errTrashMissing
}

func (s *server) trashPage(target trashConfirmation, move func(string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	route, filename := target.Route, target.filename
	current, exists := s.pages[route]
	if !exists || current != target.page {
		return errTrashChanged
	}
	currentName, currentInfo, err := s.trashTargetLocked(current)
	if err != nil || filename != currentName || !os.SameFile(target.info, currentInfo) {
		return errTrashChanged
	}
	selected := publicationTree(s.pages, func(candidate string) bool {
		if candidate == route {
			return true
		}
		alias, _, err := s.trashTargetLocked(s.pages[candidate])
		return err == nil && alias == filename
	})
	if err := move(filename); err != nil {
		return err
	}
	s.removePublicationsLocked(selected, []string{route})
	s.rememberBlockedFileLocked(route, target.info)
	return nil
}
