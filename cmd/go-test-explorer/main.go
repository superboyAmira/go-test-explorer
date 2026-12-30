// Command go-test-explorer is an interactive TUI test explorer for Go. It
// discovers the tests of the module in the current directory, shows them in a
// tree, and runs selected tests (or the whole module) with live output.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tui"
)

// version is the application version reported by --version.
const version = "0.0.1-dev"

func main() {
	// --version is handled before flag.Parse so it reports the version without
	// requiring a module or the rest of the flags to be valid.
	for _, a := range os.Args[1:] {
		if a == "--version" {
			fmt.Printf("go-test-explorer %s\n", version)
			return
		}
	}

	dir := flag.String("dir", "", "root of the module under test (default: current working directory)")
	tags := flag.String("tags", "", "comma-separated Go build tags for discovery and runs (e.g. integration)")
	flag.Parse()

	wd := *dir
	if wd == "" {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "go-test-explorer: resolve working directory: %v\n", err)
			os.Exit(1)
		}
		wd = cwd
	}

	// The runner executes both discovery and test runs in wd. Discovery runs
	// inside the TUI's Init command (not here), so a discovery failure is
	// surfaced in the status bar rather than aborting the program.
	r := runner.NewWithTags(wd, *tags)
	p := tea.NewProgram(tui.New(r), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "go-test-explorer: %v\n", err)
		os.Exit(1)
	}
}
