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
