# go-test-explorer

An interactive terminal UI Test Explorer for Go, inspired by the Testing view of
the VS Code Go extension. It discovers the tests of a Go module, shows them in a
hierarchical tree, lets you run a single test, a package, a subtest or the whole
module, and streams the output live into a right-hand pane.

Built with [bubbletea](https://github.com/charmbracelet/bubbletea) and
[lipgloss](https://github.com/charmbracelet/lipgloss) on top of the Go standard
library. No other direct dependencies.

## Status

MVP. Discovery, the test tree, targeted runs, live output streaming, status
colors and run cancellation are implemented. See the limitations section for
what is not yet included.

## Installation

### From source (remote)

Requires Go 1.27 or newer (see `go.mod`).

```sh
go install gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/cmd/go-test-explorer@latest
```

`@latest` resolves the version from the remote module; for a private repository
you need the usual `GOPRIVATE`/credential setup.

### From a local checkout (no remote)

Clone or have the repository on disk, then build and install the binary into
your `PATH` (usually `$GOBIN` = `$(go env GOPATH)/bin`) — this works entirely
offline from the remote:

```sh
make install    # build and copy to $(GOBIN)/go-test-explorer
make build      # just build ./go-test-explorer in the repo directory
make test       # go vet + go test ./... (the verify gate)
make clean      # remove the locally-built binary
```

`make install` builds from the local source, so it never contacts the remote
repository. Rebuilding after edits is the same command — it overwrites the
stale binary. If `$(GOBIN)` is not on your `PATH`, append it (e.g.
`export PATH="$PATH:$(go env GOPATH)/bin"` in `~/.zshrc`).

## Usage

Run the tool from the root of any Go module (the directory containing
`go.mod`). The Go toolchain must be on your `PATH` (the tool invokes `go test`).

```sh
go-test-explorer           # discover and explore the module in the current working directory
go-test-explorer -dir ./mod # explore the module rooted at ./mod
go-test-explorer -tags integration # include tests guarded by //go:build integration
go-test-explorer -tags integration,reviewcases # enable both build tags
go-test-explorer --version  # print the version and exit
```

By default the tool runs `go test -list '.*' ./...` (with `go list -m` for the
module path) and fills the left pane with the package/test tree. Packages
without test files are omitted. The first package is selected.

With `-tags`, the explorer uses `go list` to select test files and reads their
top-level declarations. Opening the tree skips package initialization and
`TestMain`, so integration environments start only when you run tests.
Compilation errors may then appear at run time. The same tags apply to
individual tests, packages and the whole module. Untagged tests are included
too. For suites that need one package at a time, use
`GOFLAGS=-p=1 go-test-explorer -tags integration`.

While the test list is initializing, an animated spinner shows in the left pane
so a slow `go test -list` startup is never silent.

- Press `enter` on a node to run it: a single test, one subtest (including a
  nested `a/b` chain), or all tests in a package. Press `r` to run the whole
  module. Output streams into the right pane in real time.
- While a run is in progress `r` and `enter` are ignored; press `esc` or
  `ctrl+c` to cancel it.

### Layout

```
+---------------------------+-----------------------------------+
| tree (left pane)          | output (right pane)               |
| > pkg1                    | === RUN   TestWithSubtests        |
|   P TestPasses            | === RUN   TestWithSubtests/first  |
|   F TestFails             | --- PASS: TestWithSubtests/first  |
|   S TestSkipped           | ...                               |
|   R TestWithSubtests      |                                   |
+---------------------------+-----------------------------------+
 IDLE  passed 6 . failed 1 . skipped 1   ↑↓/jk move  ←→/space expand  enter run  tab focus  r all  esc cancels  ctrl+c cancel/quit
```

The mockup uses ASCII arrows for readability; the real status bar uses Unicode
arrows (↑↓, ←→).

The left pane shows the tree with an expand arrow (`>` collapsed, `v` expanded)
and a one-character status icon; the right pane shows the output of the current
(or most recent) run; the bottom line is the status bar with the run state and
pass/fail/skip counts.

Package labels are module-relative: the `go list -m` module path is stripped
from each package row, so a package shows as `internal/tui` (or `pkg1`) rather
than the full `gitlab.wildberries.ru/.../go-test-explorer/internal/tui`.

### Status icons

| Icon | Status    | Color |
|------|-----------|-------|
| P    | Passed    | green |
| F    | Failed    | red   |
| R    | Running   | yellow|
| S    | Skipped   |       |
|      | Not run   | dim gray |

A package's icon is derived from its tests: Failed if any test failed, else
Running if any is in flight, else Passed when every test has a terminal status,
else Not run.

### Keybindings

| Key                 | Action                                            |
|---------------------|---------------------------------------------------|
| `↑` / `k`           | Move the selection up (tree pane); scroll the output up one line (output pane) |
| `↓` / `j`           | Move the selection down (tree pane); scroll the output down one line (output pane) |
| `←` / `→` / `space` | Expand / collapse the selected node               |
| `enter`             | Run the selected test, subtest or package; ignored while a run is in progress |
| `tab`               | Toggle focus between the tree and output panes    |
| `r`                 | Run the whole module                              |
| `pgup` / `pgdown`   | Scroll the output pane by a page; `↑`/`↓` scroll a line while the output pane is focused |
| `mouse wheel`       | Scroll the focused pane: the test tree before `tab`, the output afterwards (one line per notch) |
| `esc`               | Cancel the running test; no-op when idle          |
| `ctrl+c`            | Cancel the running test, or quit when idle        |

## Developing

```sh
go build ./...   # build all packages
go vet ./...     # vet
go test ./...    # unit and integration tests
```

- `cmd/go-test-explorer/` - main entrypoint: flags, program startup
- `internal/tui/` - bubbletea model/update/view
- `internal/runner/` - test discovery (`go test -list` or tagged source files) and execution
  (`go test -json`) service
- `internal/tree/` - hierarchical test tree

## MVP limitations

- No coverage (no `go test -cover` integration, no coverage percentage display).
- No watch mode (the tree does not refresh automatically as tests change;
  restart the tool to re-discover). However, a top-level test added after
  discovery is not lost: if it runs, it is inserted into the tree on the fly.
- Subtests appear in the tree dynamically as they start, and a subtest can be
  run on its own; deeper intermediate parent nodes of a nested chain are shown
  as ordinary test nodes.
- The output pane shows a single global buffer for the current/most recent run,
  not a per-node buffer (there is no per-test output history).
- Package-level output is dropped; the right pane shows test output only (the
  one exception: when a package fails to build, its compiler diagnostics and
  the `FAIL pkg [build failed]` summary are forwarded to the right pane and
  raised as a run error, so a broken package is not silent).
