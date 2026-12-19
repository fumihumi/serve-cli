package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

type cachedSession struct {
	Config config
	restartState
}

func clearSession(dir string) error {
	if dir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(dir, "session.json"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Serialize writes with publication changes so an older snapshot cannot win.
func (s *server) saveSessionLocked() {
	if s.sessionDir == "" {
		return
	}
	if err := s.writeSessionLocked(); err != nil {
		fmt.Fprintln(os.Stderr, "セッション保存失敗:", err)
	}
}

func (s *server) writeSessionLocked() error {
	if len(s.mounts) == 0 {
		return clearSession(s.sessionDir)
	}
	state := cachedSession{Config: s.cfg}
	state.Blocked, state.BlockedFiles = s.blocked, s.blockedFiles
	for _, m := range s.mounts {
		state.Mounts = append(state.Mounts, savedMount{Dir: m.Dir, Prefix: m.Prefix, Directories: m.Directories, RootFilesStopped: m.RootFilesStopped})
	}
	for _, p := range s.pages {
		state.Pages = append(state.Pages, p)
	}
	f, err := os.CreateTemp(s.sessionDir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(state)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.sessionDir, "session.json"))
}

func readSession(dir string, port int) (*cachedSession, error) {
	data, err := os.ReadFile(filepath.Join(dir, "session.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state cachedSession
	if err = json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("セッションの読み込み失敗: %w", err)
	}
	if state.Config.Port != port || state.Config.Idle <= 0 {
		return nil, fmt.Errorf("保存されたサーバー設定が不正です")
	}
	return &state, nil
}

func restoreCached(dir string, client *http.Client, port int) error {
	state, err := readSession(dir, port)
	if err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("復元できるセッションがありません（ポート %d）", port)
	}
	filename := filepath.Join(dir, "session.json")
	pruneRestartState(&state.restartState)
	if len(state.Mounts) == 0 {
		return fmt.Errorf("復元できるファイルまたは監視ディレクトリがありません")
	}
	if err = startDaemon(dir, state.Config, client, filename); err != nil {
		return err
	}
	fmt.Printf("セッションを復元しました（ポート %d、%d ファイル）\n", port, len(state.Pages))
	return nil
}
