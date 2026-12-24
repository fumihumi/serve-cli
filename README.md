# serve

`serve` is a macOS CLI for previewing local HTML, Markdown, JSON, CSV, TXT, and LOG files in your browser. It starts one background server and adds files or directories to it as you go.

## Install

Requires Go 1.27.5 or later.

```sh
go install github.com/fumihumi/serve@latest
serve --help
```

Add `GOBIN` to your `PATH`. If `GOBIN` is unset, Go installs to `$(go env GOPATH)/bin`, usually `~/go/bin`.

### Bash completion

Load completion in the current Bash session:

```bash
source <(serve completion bash)
```

To load it automatically, add that line to `~/.bashrc` (or `~/.bash_profile` if that is where your Bash startup configuration lives). This completes subcommands, options, formats, and local file paths.

### Zsh completion

Load completion in the current Zsh session:

```zsh
source <(serve completion zsh)
```

Add that line to `~/.zshrc` to load it automatically. The script initializes Zsh completion if needed.

## What it can do

```sh
serve report.html
serve notes.md
serve notes.md --web
serve docs/ --as docs
serve status
serve reload
serve restart
serve restore
serve stop docs --only json
serve stop
```

By default, `serve` opens your browser only when it starts the server. Use `--no-open` to skip that step or `--web` to open a preview even when the server is already running. If the file is already registered, `--web` opens its existing URL.

- **Preview five formats.** Open HTML, render GitHub Flavored Markdown, inspect formatted JSON, browse CSV as a table, and read UTF-8 text files with their original spacing. Open `serve notes.txt` or `serve app.log`. Use `serve docs --only txt,log` for both extensions or `serve docs --log` for logs alone.
- **Preview gzip files.** Open `serve app.log.1.gz`, `serve notes.txt.gz`, `serve data.json.gz`, or `serve data.csv.gz`. The server streams decompression into a read-only preview of up to 1 MiB without writing an extracted file. Downloads retain the original gzip bytes. Format filters include compressed files, so `--log` selects both `.log` and `.log.gz` files, including numbered rotations. Archives such as `.tar.gz` are excluded.
- **Browse and watch directories.** Search registered files from the browser and watch directories for additions and removals. Use `--only` or `--ignore` to filter which files are registered.
- **Move files and folders on disk.** Drag a sidebar item onto a folder, including one in another published directory on the same filesystem. The server updates file registrations and moves folder-specific watch rules with their filters. Moving an entire published directory requires confirmation. Hover to expand a folder, or drop on the top bar to move the item back to its publication root. Check the destination path and the number of files that will be unpublished before releasing. Files excluded by the destination watch still move on disk. Without a matching watch scope, files stay published. Moving a folder includes files hidden from the sidebar. Existing items are never overwritten. Relative links inside documents are not rewritten.
- **Edit in the browser.** Drag the divider to resize the editor and preview panes. Save changes to disk or right-click a filename in the preview header or sidebar to rename the file on disk.
- **Inspect a saved session.** While the server is stopped, `serve status` shows saved paths, URLs and watch rules without starting the server. The snapshot can include files deleted since it was saved. Prefix and `--grep` filters still work. With a saved session, `--json` reports `"running": false` and `"cached": true`.
- **Restore a session.** Run `serve restore` after `serve stop`, a reboot or a crash. Use the original port (for example, `serve restore -p 9000`). The server saves paths, URLs, watch rules and startup settings in `serve-cli/<port>/session.json` under the user cache directory, or `$SERVE_STATE_DIR/<port>/session.json`. It skips missing files. After stopping, starting a fresh session with `serve <input>` replaces the saved session. Stopping individual files or folders removes them from the saved session.
- **Refresh previews.** Open previews reload automatically when their source files change. Use `serve reload` to refresh all open tabs or `serve restart` to restart the server and restore the session.

The portal defaults to `http://localhost:8787/`. The server listens on loopback, and HTML can run JavaScript. Preview files you trust.

## Preview shortcuts

| Shortcut | Action |
| --- | --- |
| ⌘K or Ctrl+K | Search for a file, then press Enter to open it |
| ⌘Enter or Ctrl+Enter | Apply the palette query to the sidebar filter without opening a file |
| ⌘E or Ctrl+E | Edit the current file |
| ⌘F or Ctrl+F | Find text in the document using the browser |
| Ctrl+B | Toggle the sidebar and focus its filter when opening |

The sidebar filter searches filenames and URL paths. Use `^` for a prefix, `!` to exclude a term, commas for AND, and spaces for OR. For example, `^report,!draft` finds names or paths starting with `report` that exclude `draft`. Use `report notes` to match either term.

## Watch matching files

To watch a subset of a directory, start with a quoted glob. For example, watch Markdown files under the URL prefix `docs`, then add CSV files to the same watch. Quotes keep the shell from expanding the patterns.

```sh
serve 'docs/*.md' --as docs
serve watch docs '*.csv'
serve watch status docs
serve watch edit docs
```

Use `serve watch edit` to change or remove patterns. Omit the prefix from `watch status` or `watch edit` to work with all watches.

## Development

From the repository root, build and test with Go.

```sh
go build -o bin/serve .
go test -race ./...
```

The editor bundle is checked in. Rebuild it with Node.js and npm after changing the editor source.

```sh
cd internal/serve/web/editor
npm ci
npm run build
```
