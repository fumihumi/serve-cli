package serve

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBashCompletion checks generated script syntax and representative completions.
func TestBashCompletion(t *testing.T) {
	script := filepath.Join(t.TempDir(), "serve-completion.bash")
	if err := os.WriteFile(script, []byte(bashCompletion()), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("bash", "-n", script).CombinedOutput(); err != nil {
		t.Fatalf("bash syntax: %v: %s", err, output)
	}
	for _, test := range []struct {
		words string
		want  string
	}{
		{`COMP_WORDS=(serve sta); COMP_CWORD=1`, "status"},
		{`COMP_WORDS=(serve watch ed); COMP_CWORD=2`, "edit"},
		{`COMP_WORDS=(serve completion ba); COMP_CWORD=2`, "bash"},
		{`COMP_WORDS=(serve completion zs); COMP_CWORD=2`, "zsh"},
		{`COMP_WORDS=(serve --only j); COMP_CWORD=2`, "json"},
		{`COMP_WORDS=(serve --no); COMP_CWORD=1`, "--no-open"},
	} {
		cmd := exec.Command("bash", "-c", "source \"$1\"; "+test.words+`; _serve_completion; printf '%s\n' "${COMPREPLY[@]}"`, "test", script)
		output, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(output), test.want) {
			t.Fatalf("%s: got %q, err %v; want %q", test.words, output, err, test.want)
		}
	}
}

// TestZshCompletion checks that Zsh accepts the generated completion script.
func TestZshCompletion(t *testing.T) {
	script := filepath.Join(t.TempDir(), "serve-completion.zsh")
	if err := os.WriteFile(script, []byte(zshCompletion()), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("zsh", "-n", script).CombinedOutput(); err != nil {
		t.Fatalf("zsh syntax: %v: %s", err, output)
	}
}

// TestCompletionCandidates verifies that both scripts use the shared lists.
func TestCompletionCandidates(t *testing.T) {
	for name, script := range map[string]string{"bash": bashCompletion(), "zsh": zshCompletion()} {
		if strings.Contains(script, "@COMMANDS@") || strings.Contains(script, "@OPTIONS@") {
			t.Fatalf("%s contains an unsubstituted candidate list", name)
		}
		for _, candidate := range [][]string{completionCommands, completionOptions, completionFormats, completionShells, completionWatchCommands} {
			for _, word := range candidate {
				if !strings.Contains(script, word) {
					t.Errorf("%s is missing %q", name, word)
				}
			}
		}
	}
}
