<h1 align="center">Go Test Explorer</h1>

<p align="center">
  Run a folder of Go tests, follow the logs, and rerun a failing subtest from your terminal.
</p>

<p align="center">
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/superboyAmira/go-test-explorer?logo=go&amp;logoColor=white&amp;color=087F92"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/superboyAmira/go-test-explorer?color=22865A"></a>
  <a href="https://github.com/superboyAmira/go-test-explorer/commits/main/"><img alt="Last commit" src="https://img.shields.io/github/last-commit/superboyAmira/go-test-explorer?color=5864B2"></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#choose-what-to-run">Choose what to run</a> ·
  <a href="#try-the-demo">Try the demo</a> ·
  <a href="#integration-tests">Integration tests</a> ·
  <a href="#controls">Controls</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

![Illustration of the demo run showing nested subtests, a selected failure and its output](docs/assets/explorer.svg)

Press **Space** to expand the tree and **Enter** to run your selection.
Watch results update beside the live output, or press **Tab** to scroll through
the logs. Every run uses `-count=1` so Go executes the tests again.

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

## Choose what to run

Open the explorer from your Go module or point it at a project directory.

```sh
go-test-explorer
go-test-explorer -dir ./my-service
```

The tree groups packages by directory. In this example, `integration/`
contains three packages, including the one in the directory itself.

```text
v   integration/  (3 packages)
  >   . (this package)
  v   orders
    >   TestCheckout
  >   payments
```

| Select and press Enter | What runs |
| --- | --- |
| `integration/` | All three packages, even when the folder is collapsed |
| `. (this package)` | Only the tests directly in `integration` |
| `orders` | Only the `integration/orders` package |
| `TestCheckout` | That test and its subtests |
| A nested subtest | The selected branch through its parent tests |

Press **r** in the test tree to run everything under the starting directory
(`./...`). Press **Esc** to cancel.

## Try the demo

The [example module](internal/runner/testdata/fakemod) includes an intentional
failure and a nested subtest. Open it from the cloned repository.

```sh
go-test-explorer -dir ./internal/runner/testdata/fakemod
```

1. Press **r**. Expect **7 passed, 1 failed, 1 skipped**.
2. Expand `pkg2` with **Space**. Select `TestFails` and press **Enter** to see
   `pkg2_test.go:10: boom` without waiting for `TestSleeps`.
3. Expand `pkg1` and `TestWithSubtests`. Follow `second → a → b` and press
   **Enter** to rerun that branch.

## Integration tests

For suites guarded by `//go:build integration`, pass the build tag at startup.
Combine tags with commas.

```sh
go-test-explorer -tags integration
go-test-explorer -dir ./my-service -tags integration,reviewcases
```

**Browse without starting containers.** With `-tags`, the explorer reads
source files selected by `go list`. Opening the tree skips package initialization
and `TestMain`. Untagged tests stay visible, and each run uses the selected tags.

**Run packages one at a time.** When your tag list includes `integration`,
the explorer starts a separate `go test` process for each package. This gives
each package its own Testcontainers cleanup session. If one package fails,
the explorer continues with the next and reports the failure at the end.
Other multi-package runs use `go test -p=1`. Tests within a package can
still use `t.Parallel()`.

**Track setup time.** Each integration package starts in **PREPARING**.
The timer includes compilation and any container startup in `TestMain`.
The first test switches the status to **RUNNING**. Press **Esc** at any
point to stop the current package and cancel the rest of the run.

## Controls

The **▸** marker and teal header identify the focused pane. Press **Tab** to
switch between **TESTS** and **LOGS**. Log colors stay visible in both modes.
Green marks passes, red marks failures and errors, and yellow marks skips and
warnings. Long lines wrap to the pane width. Scroll up to pause automatic
scrolling, then return to the bottom to follow new output.

| Key | Action |
| --- | --- |
| `↑` `↓` or `k` `j` | Move through the tree or scroll the focused output |
| `←` `→` or `Space` | Expand or collapse the selected node |
| `Enter` | Run the selected folder, package, test, or subtest |
| `r` | Run all packages under the starting directory |
| `Tab` | Switch focus between tree and output |
| `PgUp` `PgDn` | Scroll the output by a page |
| Mouse wheel | Scroll the focused pane |
| `Esc` | Cancel the active run |
| `Ctrl+C` | Cancel a run or quit when idle |

The tree shows `P` for passed, `F` for failed, `S` for skipped, and `R` for
running. A blank test row has no result yet. Test counters include tests and
subtests across the tree. Rerunning one branch keeps the other branches’
results. The log pane and package error count cover the latest run.

## Troubleshooting

<details>
<summary><strong>The tree is empty or discovery failed</strong></summary>

By default the explorer runs the following command in the target module.

```sh
go test -p=1 -list '.*' ./...
```

If a package fails to build, the tree still shows packages that Go listed
successfully. Press **Tab** to scroll the diagnostics in the output pane
before starting a run. Running the command above in your shell also shows the
full diagnostics. This command executes `TestMain`. For
[tagged suites](#integration-tests), discovery reads source files and
compilation errors may first appear when you run a test.

</details>

<details>
<summary><strong>A subtest or a new test is missing</strong></summary>

Go creates subtests as their parent runs. Run the parent once, then expand
it to see the new nodes. Restart the explorer to rescan files after edits.
The explorer has no watch mode or coverage display.

</details>

<details>
<summary><strong>A package failed but the test counter shows zero failures</strong></summary>

A package can fail during compilation, setup or teardown. In this example,
one package failed in `TestMain` before its tests started. A test in the
next package passed.

```text
IDLE  1 package error · passed 1 · failed 0 · skipped 0   see logs
```

The tree marks the failed package and its parent folders with **F**. Press
**Tab** and scroll to the end of **LOGS** for the package names and error
messages. Switch back to **TESTS**, select the affected package and press
**Enter** to retry it on its own.

</details>

<details>
<summary><strong>Testcontainers cannot start Ryuk</strong></summary>

Ryuk removes Docker resources left behind by a test session. If the log
mentions `create reaper` or a Ryuk startup timeout, check that Docker is
running and can start the Ryuk image.

If your project's test instructions explicitly disable Ryuk and the suite
handles its own cleanup, you can apply that setting to one explorer session.

```sh
TESTCONTAINERS_RYUK_DISABLED=true go-test-explorer -tags integration
```

The explorer inherits this setting from your shell. With Ryuk disabled,
interrupting a run can leave containers or networks behind.

</details>

<details>
<summary><strong>A test timed out</strong></summary>

Go applies a timeout to each package’s test binary, with a default of 10
minutes. If a suite needs more time, set the limit when opening the explorer.

```sh
GOFLAGS=-timeout=20m go-test-explorer -tags integration
```

The status bar shows the timeout and, when Go reports it, the test name.
Press **Tab** to inspect the failure in the logs.

</details>

## Development

```sh
make build       # Build ./go-test-explorer
make gofmt       # Check formatting
go build ./...
go vet ./...
make test        # Run all tests with -count=1
```

The [CLI](cmd/go-test-explorer) starts a [Bubble Tea](https://github.com/charmbracelet/bubbletea)
[interface](internal/tui) styled with [Lip Gloss](https://github.com/charmbracelet/lipgloss).
The [runner](internal/runner) decodes `go test -json` events, and the
[tree](internal/tree) tracks folders, packages, tests, and subtests.

## License

[MIT](LICENSE) © 2026 Zakharenko Nikita
