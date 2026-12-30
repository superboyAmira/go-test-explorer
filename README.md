<h1 align="center">Go Test Explorer</h1>

<p align="center">
  Browse Go tests in your terminal, watch live output, and rerun a single failing subtest.
</p>

<p align="center">
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/superboyAmira/go-test-explorer?logo=go&amp;logoColor=white&amp;color=087F92"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/superboyAmira/go-test-explorer?color=22865A"></a>
  <a href="https://github.com/superboyAmira/go-test-explorer/commits/main/"><img alt="Last commit" src="https://img.shields.io/github/last-commit/superboyAmira/go-test-explorer?color=5864B2"></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#try-the-demo">Try the demo</a> ·
  <a href="#integration-tests">Integration tests</a> ·
  <a href="#controls">Controls</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

![Illustration of the demo run showing nested subtests, a selected failure and its output](docs/assets/explorer.svg)

Select a package, test, or nested subtest in the tree and press **Enter**.
The right pane streams output from `go test` while the tree tracks each result.
Press **r** to run the whole module or **Esc** to stop a run.

## Install

Use [Go 1.27.1 or later](https://go.dev/dl/) and a recent Git version with
SHA-256 repository support. Keep `go` on your `PATH` when running the explorer.

```sh
git clone https://github.com/superboyAmira/go-test-explorer.git
cd go-test-explorer
make install
```

The Makefile installs to `~/.local/bin` by default. If your shell cannot find
the command, run `export PATH="$HOME/.local/bin:$PATH"`.

Without Make, run `go install ./cmd/go-test-explorer` from the checkout.
Go installs the command in `GOBIN`, which defaults to `$(go env GOPATH)/bin`.

## Try the demo

From the cloned repository, open the [example module](internal/runner/testdata/fakemod).

```sh
go-test-explorer -dir ./internal/runner/testdata/fakemod
```

1. Press **r**. After about two seconds, expect **7 passed, 1 failed, 1 skipped**.
   The failure is intentional.
2. Select `pkg2`, press **Space**, then select `TestFails` and press **Enter**.
   The output shows `pkg2_test.go:10: boom` without waiting for `TestSleeps`.
3. Expand `pkg1` and `TestWithSubtests`. Follow `second → a → b` and press
   **Enter** to rerun that branch. The explorer builds the `-run` pattern for you.

To explore your own code, run `go-test-explorer` in a directory containing
`go.mod`, or point `-dir` at the module root.

## Integration tests

If a file starts with `//go:build integration`, enable that tag when opening
the module. Use commas to enable multiple tags.

```sh
go-test-explorer -tags integration
go-test-explorer -dir ./my-service -tags integration,reviewcases
```

With `-tags`, the explorer reads the test files selected by `go list`. Opening
the tree skips package initialization and `TestMain`. This lets you browse
suites that start databases or containers before running a test.

The same tags apply to every run. Untagged tests stay visible, and **r**
runs the entire module with the selected tags. To run one package at a time
when multiple suites share resources, use the following command.

```sh
GOFLAGS=-p=1 go-test-explorer -tags integration
```

## Controls

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | Move through the tree or scroll the focused output |
| `←` `→` or `Space` | Expand or collapse the selected node |
| `Enter` | Run the selected package, test, or subtest |
| `r` | Run the whole module |
| `Tab` | Switch focus between tree and output |
| `PgUp` `PgDn` | Scroll the output by a page |
| Mouse wheel | Scroll the focused pane |
| `Esc` | Cancel the active run |
| `Ctrl+C` | Cancel a run or quit when idle |

The tree shows `P` for passed, `F` for failed, `S` for skipped, and `R` for
running. A blank status means the test has yet to run. The counters include
both tests and subtests. Each new run replaces the previous output.

## Troubleshooting

<details>
<summary><strong>The tree is empty or discovery failed</strong></summary>

By default the explorer runs the following command in the target module.

```sh
go test -list '.*' ./...
```

Run it in your shell to see the full diagnostics. A build failure in one
package can stop discovery for the whole module. This command also executes
`TestMain`. For [tagged suites](#integration-tests), discovery reads source files
and compilation errors may first appear when you run a test.

</details>

<details>
<summary><strong>A subtest or a new test is missing</strong></summary>

Go creates subtests as their parent runs. Run the parent once, then expand
it to see the new nodes. Restart the explorer to rescan files after edits.
The explorer has no watch mode or coverage display.

</details>

## Development

```sh
make build       # Build ./go-test-explorer
make gofmt       # Check formatting
go build ./...
go vet ./...
go test ./...
```

The [CLI](cmd/go-test-explorer) starts a [Bubble Tea](https://github.com/charmbracelet/bubbletea)
[interface](internal/tui) styled with [Lip Gloss](https://github.com/charmbracelet/lipgloss).
The [runner](internal/runner) decodes `go test -json` events, and the
[tree](internal/tree) tracks packages, subtests, and their statuses.

## License

[MIT](LICENSE) © 2026 Zakharenko Nikita
