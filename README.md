# go-test-explorer

Interactive TUI Test Explorer for Go, inspired by the VS Code Go extension's Testing view.
Built with bubbletea + lipgloss.

## Status

Greenfield project (started 2026-10-15). See `docs/agentic/` for session notes.

## Where to look

- `cmd/go-test-explorer/` - main entrypoint
- `internal/tui/` - bubbletea model/update/view
- `internal/runner/` - test discovery + execution service
- `internal/tree/` - hierarchical test tree

## Commands

- `go build ./...` - build
- `go vet ./...` - vet
- `go test ./...` - unit tests
- `.llm/verify.json` - the verify-gate config (build/vet/test)
