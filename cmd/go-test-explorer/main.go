// Command go-test-explorer is an interactive TUI test explorer for Go. It
// discovers the tests of the module in the current directory, shows them in a
// tree, and runs selected tests (or the whole module) with live output.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tui"
)

// version is the application version reported by --version.
const version = "0.0.1-dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Printf("go-test-explorer %s\n", version)
		return
	}

	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "go-test-explorer: resolve working directory: %v\n", err)
		os.Exit(1)
	}

	r := runner.New(wd)
	p := tea.NewProgram(tui.New(r))
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "go-test-explorer: %v\n", err)
		os.Exit(1)
	}
}