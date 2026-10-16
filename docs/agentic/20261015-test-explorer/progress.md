# Progress — go-test-explorer

- plan: docs/plans/20261015-test-explorer.md · branch: main · started: 2026-10-15T19:24+03:00
- commit_per_task: true (user opted in; no push)
- Task 1: done (gate green after retry 2; commit 6254a34)
- [decision] Discover parser: `go test -list` prints test names BEFORE the package's `ok` summary line; parser buffers pending names and assigns them when the header closes the block - reason: initial parser assumed the opposite order and mapped each package to the previous package's tests
- [deviation] task_retries[task-1] exhausted after attempt 1 (API 502 death mid-task) + attempt 2 (same red test); user approved one more attempt, which fixed the parser (6254a34)
- Step -1: done (manifest, verify.json, gitignore)
- Step 0: done (index, baseline gate)
- [deviation] Baseline gate red: "matched no packages" — empty repo, not broken code. First package (step 4, task 1) makes it green. User gate deferred to brainstorm Q&A (step 1).
- Step 3: done (plan-review round 2, APPROVE conditional). Reviewer findings all accepted; no code changes.
- Task 3: done (gate green: build ./..., go vet ./..., go test ./...)
- [decision] Package Node.Name = full import path (e.g. "example.com/a"), not the last path segment - reason: the plan's "last segment" rule is stated for test/subtest display names; a package is identified by its full import path in go tooling and showing only the base would collapse distinct packages with the same base name. Node.FullName stays empty for packages.
- [decision] InsertSubtest resolves the parent by pkg + "::" + parentFullName (existing node); if the parent or package is absent it returns nil and makes no change - reason: the plan inserts subtests when a test starts, so the parent always exists; creating missing parents would fabricate tests that never ran. Idempotency is preserved (re-inserting an existing name returns the existing node).
- [decision] ToggleExpand flips only node.Expanded; No recursive expansion of ancestors - reason: Task 4 calls ToggleExpand on the selected node and expand/collapse is per-node by design; tests explicitly expand the package to reveal deep subtests.

- Task 4: done (gate green: build ./..., go vet ./..., go test ./...)
- [decision] Output buffer lives in package tui as unexported `outputBuffer` (files live in internal/tui/output.go) rather than a separate `output` subpackage - reason: it is internal to the TUI and only used by the model/view; the plan's "Data structures" sketch (`out output.Buffer`) is a shape, and the Files block puts output.go in internal/tui. Keeping it unexported avoids a one-file package and an unnecessary public surface.
- [decision] Scroll model: `scroll` counts lines above the bottom (scrollback); follow == (scroll == 0). Appending while scrolled slides the window up by one (bottom-anchored) rather than pinning the top line - reason: this makes follow detection trivial (scroll==0) and satisfies "auto-follow returns when reaching the bottom"; the alternative absolute-top anchoring complicates follow detection for no MVP benefit.
- [decision] j/k mapped vim-style: j = move down, k = move up (arrow keys unchanged) - reason: j/k in the plan denotes the standard vim convention; initial implementation had them swapped (j up/k down), caught by the navigation test and fixed.
- [decision] Initialize waitForActivity only after a run is accepted: runNode returns a runStartedMsg on success and Update arms waitForActivity from that, rather than arming it in a tea.Batch alongside the run command - reason: arming before Run succeeds would block forever on an empty channel if Run returned a validation error; runErrMsg restores idle.
- [decision] Marking targets Running uses direct node field assignment (not tree.SetStatus) - reason: markRunning iterates children and sets the exact same Status value SetStatus would; a direct write is unambiguous and the decision is localized to the TUI which owns the tree pointer.
- [decision] EventRunFinished always calls tree.ResetToNotRun (Running->NotRun only) - reason: it is a no-op on a cleanly finished run (no nodes left Running) and correctly reverts in-flight nodes on cancel; terminal statuses (Passed/Failed/Skipped) are untouched.

- Task 5: done (gate green: build ./..., go vet ./..., go test ./...)
- [decision] main: -dir only sets the runner's workDir; discovery is NOT duplicated in main (it stays in the TUI Init cmd) - reason: the task text says do not duplicate discovery in main, so a discovery failure surfaces in the status bar (m.err), and main exits non-zero only on wd-resolution / tea program run errors (the "correct exit code" scope)
- [decision] Integration test drives the model bare (no tea.Program / tty): Init() cmd is executed directly and discoveryMsg fed to Update, then runAll's runStartedMsg is fed and every runner event is applied through Update(eventMsg) until state returns to idle - reason: requirement says end-to-end without rendering; driving through Update exercises the real model/runner loop without a terminal
- [decision] Abort scenario cancels immediately after runStarted (no slow test added to fakemod) - reason: task text allows cancel right after runStarted and asserts the Running->NotRun reset rather than adding a sleep test to the fixture; the abort invariant asserted is "no node/package left Running after the canceled run finishes", not any specific terminal set (a fast test may legitimately complete before the kill)

- Task 6: done (gate green: build ./..., go vet ./..., go test ./...)
- [deviation] Task 6 checklist line "Цвета статусов ... Task 4 тест на классы стилей" was unmet: no test asserted the style/color classes. styles.go defines the palette (colPassed/colFailed/colRunning/colNotRun) and statusStyle maps status->color, but statusStyle is referenced only in styles.go (definition) and view.go (usage). Added internal/tui/styles_test.go (TestStatusStyleClasses, TestStatusIconClasses) asserting each status maps to the correct foreground color and a distinct per-class palette. No production code changed. - reason: colors were only visually documented, not objectively verified by a test, which violates the acceptance criterion's objective-evidence requirement
- [summary] Task 6 verification: 10/10 checklist lines verified objectively. Evidence refs annotated directly in the plan's Task 6 lines. Coverage confirmed: discovery, Enter targets (test/subtest/package), streaming output, abort, re-run blocking, empty module, no coverage/watch (grep clean), verify gate green. Only gap found was the missing style-class test (fixed by adding styles_test.go).

- Task 7: done (docs only; no source changes)
- [decision] README left unchanged in Task 7 - reason: README (Task 5) already matches the final state exactly. Verified against code: keybindings table (↑/k up, ↓/j down, ←/→/space expand, enter run, tab focus, r run all, pgup/pgdown scroll, esc cancel/no-op, ctrl+c cancel/quit) matches internal/tui/keys.go decodeKey switch; -dir / --version flags match cmd/go-test-explorer/main.go; status icons (P/F/R/S/blank) and colors (green/red/yellow/dim gray) match internal/tui/styles.go (colPassed=2, colFailed=1, colRunning=3, colNotRun=8); MVP limitations match grep for coverage/watch. No deviation found.
- [decision] No CLAUDE.md or AGENTS.md added at project root - reason: neither exists and none is needed; navigation is covered by README "Developing" section and the `.llm/manifest.json` documents[] entries (user global CLAUDE.md already covers the .llm navigation convention). Adding an empty/duplicate CLAUDE.md would add nothing.
- [decision] `.llm/manifest.json` unchanged in Task 7 - reason: verified the manifest already matches the final layout exactly. All five documents[] entries exist on disk and are accurate: README.md, cmd/go-test-explorer/, internal/tui/, internal/runner/, internal/tree/. `git check-ignore` returns empty for every documents[].path (all trackable; .gitignore only excludes .llm/telemetry, .llm/verify, .llm/loop-state, Go build artifacts) - no deviation, no update needed.
- [decision] needs-documenting.md: README and manifest items marked [x]; "architecture change in review" item left [ ] open - reason: that item belongs to step 9 (Docs & PR step) and must stay open until the external review/pr fixes.
- [summary] Task 7: Tasks 1-7 checkboxes all [x]; README/metadata verified against final layout (no changes); go test ./... passes (all packages ok). Plan moved to docs/plans/completed/.
- [decision] Pre-run `exec.LookPath("go")` in Runner.Run returns EventRunError ("go binary not found in PATH") when the go toolchain is missing - reason: a missing go tool is a deterministic, checkable precondition (the plan's cancellation/execution design assumes go is on PATH); failing fast with a typed run error keeps the TUI status bar informative instead of surfacing a raw process start error. (Task 2, internal/runner/run.go)

## Step 5 (Agent Review) — Iteration 2 deviations and decisions

- [deviation] Cancel-only revert rule (I1, plan lines 173/296-297): the plan described EventRunFinished unconditionally calling ResetToNotRun (Running→NotRun). Implementation gates the revert on m.userCanceled so a normally-finished (even failed) run leaves delivered statuses untouched. This is the correct semantics: a run that completed normally has already delivered all terminal statuses; resetting Running nodes would be a no-op in the normal case but would wipe statuses if a test happened to still be Running at finish (e.g. a flaky hang that resolves). The plan has been amended to state the cancel-only rule explicitly.
- [deviation] EventPackageDone dropped from EventKind (I3, plan EventKind list): the plan's Data Structures section listed EventPackageDone, but package-level pass/fail/skip events from test2json are intentionally not surfaced — package status is derived from test events via Tree.StatusOf, so a separate event would duplicate information. No TUI code consumes EventPackageDone. The plan's EventKind list has been amended with a note explaining the omission.
- [deviation] Cancel event shape (I5, I10): the plan said "cancel → EventRunFinished с ошибкой". Implementation sends a preceding EventRunError with "run: canceled: <ctx err>" followed by EventRunFinished with ExitErr=ctx.Err(). The extra EventRunError gives the TUI a dedicated cancel marker in the status bar (m.err) separate from the process-exit error. events.go doc updated to state this shape. Plan cancel-event description updated.
- [decision] Discover error handling lives in TUI Init, not main (I7): the plan's Task 5 checkbox "обработка ошибок Discover" is satisfied by the TUI Init cmd path (discoveryMsg.err → m.err, shown in the status bar). main.go does not call Discover; it only resolves the -dir flag and starts the tea program. The "correct exit code" scope in main is limited to wd-resolution and tea program run errors. This matches the Task 5 decision already logged above.
- [decision] 30 s discovery timeout (I8, Q9): new behavior added during Task 4 to prevent a stalled go toolchain from leaving an empty tree forever. Not in the original plan; documented in Init's doc comment and in the README (indirectly, via the "on launch" paragraph). The timeout is tied to the Init cmd's context, not the program lifecycle; if the user quits during discovery the child runs up to 30 s (acceptable for MVP, documented in Init's doc comment).
- [decision] filepath.Abs normalization in Runner.New (I9): New() resolves a relative workDir to an absolute path so discovery and runs always target the same directory even if the process cwd changes later. If filepath.Abs fails (unlikely on a valid path), the original relative path is kept — this is a safe fallback, not a bug. Not a plan change; documented in New's doc comment.
- [decision] Discover(ctx, dir) signature (I4, plan sketch): the plan's Data Structures sketch showed `Discover(ctx)` with one argument; the implementation uses `Discover(ctx, dir string)` where dir defaults to r.workDir when empty. This is strictly more flexible (allows discovering a subdirectory of the module root) and the plan sketch has been amended to match.

## Step 5 (Agent Review) — Iteration 3 decisions

- [decision] buildArgs rejects mixed empty/non-empty Run values (Q1): the
  "any empty Run disables -run for the whole invocation" rule meant a mixed
  caller could silently over-run other packages. Rejected with an error
  rather than documented as a footgun; the TUI's targetsFor never mixes
  (all-or-nothing sets), so no caller is affected.
- [decision] killKilled is a per-Runner atomic.Int32, not a package-global
  map (Q4+S4+S8): the map was unbounded for long-lived embedding processes.
  The Runner is the only owner of its kill-once state; the field is written
  by the cancellation watcher and read by killProcessGroup on the same
  goroutine, so no synchronization is needed (atomic only for
  test-observability). The done-gate in run.go is kept (it covers the
  cancel-after-finish case; the kill-once guard covers the
  kill-racing-Wait-reap case).
- [decision] eventMsg wrapper removed; Update switches on runner.Event
  directly (S11): the wrapper only added a type-assertion hop per event and
  a separate type for no benefit; runner is not coupled to bubbletea, so a
  runner.Event value is a valid tea.Msg.
- [decision] waitForActivity's closed-channel arm removed (S3): the runner
  never closes its events channel, so the arm was dead code; the re-arm
  invariant in Update is the load-bearing pin (T1/T7 tests).
- [decision] outputBuffer.Lines() and Follow() removed; tests use the
  internal fields directly (S10): both were only used by tests and are
  implementation details.
- [decision] outputBuffer.View no longer re-derives follow from a clamped
  scroll (S6): the clamp-to-bottom case now sets follow explicitly (it is
  the only other way into follow besides PageDown/Reset), so the
  re-derivation was a second source of the same invariant.
- [decision] markRunning walks KindTest and KindSubtest descendants (Q2): a
  top-level test inserted mid-run by InsertTest (e.g. a test name containing
  "/" that is a single test node, not a subtest) stays NotRun until its
  first event; walking the descendants keeps the "every node under a
  running target is Running or terminal" invariant.
- [decision] plan Task 1 fixture spec amended to include TestSleeps (I1, fixer
  iteration 4): the fixture gained TestSleeps in iteration 3 (the only record
  was telemetry.md), so the plan's fixture line now names it explicitly to
  keep the plan an accurate record of the fixture contract.

## Code-smells iteration decisions

- [decision] SM5 (Runner.Running production-dead): rejected the "drop" option and
  kept Running as documented API - reason: the plan's runner API sketch lists
  `Running() bool` (data structures, Task 2), so dropping it is a plan change;
  the "make the TUI consult it" option would couple the TUI's idle/running state
  (already driven by runStartedMsg/EventRunFinished) to the runner's and break
  the tested state machine. The runner's own tests (run_test.go,
  integration_test.go) exercise it; it is the documented query for an
  in-progress run.
- [decision] SM7: replaced the hand-rolled joinHorizontal body with
  lipgloss.JoinHorizontal(Top, ...) rather than just fixing the comment -
  reason: lipgloss is already a direct dependency (the finding names it as the
  canonical implementation) and the Top position reproduces the old top-aligned
  blank-row padding. Two behavioral deltas were checked: (1) lipgloss
  right-pads short rows to the widest row of the OTHER pane - harmless, rows
  are whitespace-padded anyway and the combined row can be at most
  leftW+rightW wide; (2) lipgloss measures with grapheme-cluster width
  (ansi.StringWidth), under-padding wide East Asian rows by up to half a cell
  versus the old byte math - acceptable: the old code's "ASCII output" premise
  was already wrong (the TUI renders a "·" in the status bar) and wide
  characters are not in the MVP input surface (ASCII test names and go test
  output). The wrapper function is kept (not deleted) so view.go is unchanged
  beyond the SM9 call-site.
- [decision] SM3: the TUI's walkRunning is not a pure reimplementation of
  tree.forEachTest (it also sets the entry node itself, which ForEachTest
  never visits), so only the descendant walk is shared: tree.ForEachTest
  (exported) now backs both the tree package internals and
  Model.walkRunning; the root/all arm of markRunning also uses it, which is a
  strict simplification of the previous two-level loop (packages only carry
  test descendants, so no behavior change).
- [decision] SM9: statusBar's height parameter dropped (always 1 at the single
  call site, guarding an impossible zero case); no test referenced it.

## External-review iteration (step 7) decisions

- [decision] X1 (build-failed package silent): the compiler diagnostics arrive
  on stdout as `build-output` events (ImportPath only) BEFORE the package's
  own event stream, followed by a package-level `fail` with `FailedBuild` set.
  The fix adds a `streamState` to `translateEvent` that (1) buffers
  `build-output` lines, (2) forwards the failing package's own package-level
  `output` events (including the "FAIL pkg [build failed]" summary) as
  `EventOutput`, and (3) emits `EventRunError` for the package-level `fail`
  with `FailedBuild` set. This makes a broken package visible in both the
  output pane (diagnostics) and the status bar (run error). Reason: under
  `go test -json` build errors are routed through the stdout JSON stream,
  not stderr, so the existing stderr-based `EventRunError` path never fires.
- [decision] X1 fixture: a separate `testdata/buildfail` module (not added to
  `fakemod`) so that `go test -list ./...` on `fakemod` (used by discovery)
  still exits 0; a build-failing package in `fakemod` would make discovery
  return an error and break `TestDiscoverFixtureModule` and all TUI
  integration tests. Reason: the plan says never weaken existing tests, and
  `pkgbad` does not fit `fakemod`'s documented contract (a module whose
  packages all build).
- [decision] X3 (output buffer reset on validation error): moved
  `m.out.Reset()` from `runNode` into the `runStartedMsg` handler, so the
  buffer is only reset after `Run` validation has passed. Reason: a
  validation error (e.g. "already running") would otherwise wipe the
  previous run's output for a run that never started.
- [decision] X4 (run-all not gated on focus): added `m.focus == paneTree` to
  the `keyRunAll` gate so pressing `r` while focused on the output pane does
  not start a run-all, consistent with Enter. Reason: minor UX inconsistency;
  the finding is accepted as-is.

## Step 8 (Critical-only review) — Iteration 1 decisions

- [decision] C1/C3 (terminator drop on full buffer): changed waitAndFinish from a non-blocking select/default send to a blocking send for EventRunFinished. The TUI always has a waitForActivity goroutine reading the channel while a run is in progress, so the blocking send cannot deadlock. Regular events (send) remain non-blocking: dropping status events on a full buffer is the documented trade-off, but the terminator must be guaranteed to close the run. Added TestRunFinishedDeliveredWhenBufferFullAtTerminator to pin this. Reason: the old non-blocking send could drop EventRunFinished when the buffer was full, leaving the TUI stuck in stateRunning forever (C3 wedge).
- [decision] C2 (unknown package fabrication): rejected. The plan explicitly states InsertTest creates the package node if absent (Task 3, line 278-280: "создаёт узел пакета, если его нет"). The existing test TestEventForUnknownPackageAndTestIsNoop asserts this behavior. A package node is only created when a test event arrives for an undiscovered package, and that test carries a terminal status (Passed/Failed/Skipped), so StatusOf is terminal, not NotRun. The reviewer's claim that the package "shows as NotRun forever" is incorrect: terminal events are always delivered for tests that actually ran.
- [decision] C1-go.mod (x/ansi as direct dependency): ran go mod tidy; x/ansi moved to the indirect block. The direct require block now contains only bubbletea and lipgloss, satisfying the constraint. Reason: no .go file imports x/ansi directly; it was a leftover from before the SM7 fix to lipgloss.JoinHorizontal.

## Post-loop fix: output scrolling (wheel + arrows)

- [decision] The mouse wheel scrolls the FOCUSED pane: the test tree while the tree pane is focused (the default before tab), its scrollback once tab moves focus to the output. Arrows/`j`/`k` select in the tree and scroll the output by line while the output pane is focused. Reason: a split view reads most naturally when the wheel acts on the pane under the focus — the tree is the primary (default-focus) surface, so without tab the wheel browses a long test list; after tab it browses the run log. The tree stays selection-driven by the cursor keys, which already own selection there.
- [decision] The tree pane gained a scroll window independent of the cursor: `treeScroll` (rows hidden above the pane top) lets the wheel scroll a flat, long tree that a short pane would otherwise clip. It lives in the TUI Model (rendering concern), not the tree package, so VisibleNodes/cursor semantics are unchanged. Cursor navigation calls `ensureCursorVisible`, which slides the window so the cursor's row stays on screen — arrows and wheel agree on one window. Reason: without a scroll offset a long expanded package's tests beyond the pane height were unreachable (visible rows were simply the first `height` of VisibleNodes); the cursor-on-screen rule keeps keyboard and wheel consistent.
- [decision] Wheel scrolls one line per notch (ScrollUp/ScrollDown(1)); PageUp/PageDown remain the page-level scroll. Follow semantics are shared with the page keys: scrolling up leaves follow mode, scrolling back to the bottom resumes it. Reason: a notch equals a line is the matching of physical wheel detent and a text row; the existing follow rule ("return to follow on reaching the bottom") already provided the natural unwinding behavior, so per-line scroll reuses ScrollDown's bottom rule.
- [decision] Mouse wheel only reacts to vertical wheel events (MouseWheelUp/Down); motion, clicks and the horizontal wheel are ignored. Reason: MVP does not support click targets or drag selection, so any other mouse event would be dead input.
- [deviation] The MVP previously had NO mouse support at all (tea.WithMouseCellMotion was not set in main, and Update ignored MouseMsg) and arrows did nothing on the output pane; both are UX gaps fixed here. The plan's keybindings table implied arrows only for tree selection and pgup/pgdown for the output pane — the wheel and per-line arrows are additive, not a plan change. Verify gate stays green.
