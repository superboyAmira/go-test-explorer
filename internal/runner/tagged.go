package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// go test -list executes TestMain, which can provision a full integration
// environment for every package. Let Go select files by build constraints,
// then read declarations without building or starting any test binary.
func discoverTagged(ctx context.Context, dir, tags string) ([]string, map[string][]string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-tags="+tags,
		"-json=Dir,ImportPath,TestGoFiles,XTestGoFiles", "./...")
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("discover: go list canceled: %w", ctx.Err())
		}
		return nil, nil, fmt.Errorf("discover: go list: %w; stderr: %s", err, strings.TrimSpace(stderr.String()))
	}

	var pkgs []string
	tests := make(map[string][]string)
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var pkg struct {
			Dir, ImportPath           string
			TestGoFiles, XTestGoFiles []string
		}
		if err := dec.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return nil, nil, fmt.Errorf("discover: decode go list: %w", err)
		}
		var names []string
		for _, file := range append(pkg.TestGoFiles, pkg.XTestGoFiles...) {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(pkg.Dir, file), nil,
				parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, nil, fmt.Errorf("discover: %w", err)
			}
			names = append(names, testNames(f)...)
		}
		if len(names) > 0 {
			pkgs = append(pkgs, pkg.ImportPath)
			tests[pkg.ImportPath] = names
		}
	}
	return pkgs, tests, nil
}

// testNames mirrors the top-level entries printed by go test -list.
func testNames(f *ast.File) []string {
	var names []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.TypeParams != nil ||
			fn.Type.Params.NumFields() != 1 || fn.Type.Results.NumFields() != 0 {
			continue
		}
		ptr, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		// Accept both aliased and dot imports of testing.
		var arg string
		switch typ := ptr.X.(type) {
		case *ast.Ident:
			arg = typ.Name
		case *ast.SelectorExpr:
			arg = typ.Sel.Name
		}
		name := fn.Name.Name
		if arg == "T" && hasTestPrefix(name, "Test") ||
			arg == "B" && hasTestPrefix(name, "Benchmark") ||
			arg == "F" && hasTestPrefix(name, "Fuzz") {
			names = append(names, name)
		}
	}
	for _, ex := range doc.Examples(f) {
		if ex.Output != "" || ex.EmptyOutput {
			names = append(names, "Example"+ex.Name)
		}
	}
	return names
}

func hasTestPrefix(name, prefix string) bool {
	suffix, ok := strings.CutPrefix(name, prefix)
	r, _ := utf8.DecodeRuneInString(suffix)
	return ok && !unicode.IsLower(r)
}
