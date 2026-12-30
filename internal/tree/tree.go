// Package tree provides the hierarchical package/test/subtest model that backs
// the TUI tree pane. It is a pure, in-memory data structure with no
// dependencies on the TUI or runner packages, so it can be tested in isolation.
//
// Semantics that callers rely on:
//   - A test's Status lives on the node itself and is set only by SetStatus when
//     the node's ID matches exactly; there is no propagation to descendants.
//   - Package nodes never store a status. A package's effective status is
//     computed on demand by StatusOf.
package tree

import "strings"

// Status is the execution status of a test or subtest node. Package nodes do
// not carry a status; see Tree.StatusOf.
type Status int

const (
	// StatusNotRun means the node has not started (or was reverted from a
	// canceled run by ResetToNotRun).
	StatusNotRun Status = iota
	// StatusRunning means the node is currently executing.
	StatusRunning
	// StatusPassed means the node finished successfully.
	StatusPassed
	// StatusFailed means the node failed.
	StatusFailed
	// StatusSkipped means the node was skipped (e.g. it did not match -run).
	StatusSkipped
)

// String returns a readable name for the status, used in tests and status bars.
func (s Status) String() string {
	switch s {
	case StatusNotRun:
		return "NotRun"
	case StatusRunning:
		return "Running"
	case StatusPassed:
		return "Passed"
	case StatusFailed:
		return "Failed"
	case StatusSkipped:
		return "Skipped"
	default:
		return "Status(?)"
	}
}

// NodeKind classifies a tree node.
type NodeKind int

const (
	// KindPackage is a package node; children are its tests.
	KindPackage NodeKind = iota
	// KindTest is a top-level test node from discovery.
	KindTest
	// KindSubtest is a subtest node (directly or transitively under a test),
	// created dynamically by InsertSubtest.
	KindSubtest
)

// Node is a single node of the test tree.
//
// For test/subtest nodes, Status is set exactly by SetStatus on the node whose
// ID matches; no status cascades to children. For package nodes Status is
// unused (always zero) and the effective status comes from Tree.StatusOf.
type Node struct {
	// ID is the unique key, e.g. "pkg::Test::Sub".
	ID string
	// Kind classifies the node.
	Kind NodeKind
	// Name is the display name (the last segment of the path).
	Name string
	// FullName is the test-name path used to build -run regexps, e.g. "Test/Sub".
	FullName string
	// PkgPath is the package import path this node belongs to.
	PkgPath string
	// Status is the stored status of a test/subtest node.
	Status Status
	// Expanded controls whether Children are shown by VisibleNodes.
	Expanded bool
	// Parent points to the enclosing node (package for a test, test/subtest
	// for a subtest).
	Parent *Node
	// Children are the child nodes in display order.
	Children []*Node
}

// Tree is the root of the test tree plus the current cursor position.
//
// Root is a synthetic package node of KindPackage ("root") whose children are
// the package nodes. It is never shown by VisibleNodes (children are walked
// directly).
type Tree struct {
	Root   *Node
	Cursor *Node

	// byID indexes every node by its ID for O(1) Find lookups. It is
	// repopulated by SetPackages and kept in sync by InsertSubtest and
	// InsertTest.
	byID map[string]*Node
}

// New returns an empty tree with a synthetic visible root.
func New() *Tree {
	return &Tree{Root: &Node{Kind: KindPackage, Name: "root", Expanded: true}}
}

// separator joins ID segments. It is not a valid package path character.
const separator = "::"

// testID returns the node ID for a test/subtest node of the given package.
func testID(pkg, fullName string) string { return pkg + separator + fullName }

// SetPackages builds the tree from discovery results: one package node per
// entry of pkgs (in the given order), each with child test nodes for the names
// in tests[pkg]. The tree is reset, so any prior content is discarded.
func (t *Tree) SetPackages(pkgs []string, tests map[string][]string) {
	t.Root = &Node{Kind: KindPackage, Name: "root", Expanded: true}
	t.Cursor = nil
	t.byID = map[string]*Node{}
	for _, pkg := range pkgs {
		pkgNode := &Node{
			ID:      pkg,
			Kind:    KindPackage,
			Name:    pkg,
			PkgPath: pkg,
			Parent:  t.Root,
		}
		t.byID[pkgNode.ID] = pkgNode
		for _, name := range tests[pkg] {
			tn := &Node{
				ID:       testID(pkg, name),
				Kind:     KindTest,
				Name:     name,
				FullName: name,
				PkgPath:  pkg,
				Parent:   pkgNode,
			}
			t.byID[tn.ID] = tn
			pkgNode.Children = append(pkgNode.Children, tn)
		}
		t.Root.Children = append(t.Root.Children, pkgNode)
	}
}

// ensurePackageNode returns the package node for pkg, creating it (collapsed,
// with no tests) when it is not in the tree yet.
func (t *Tree) ensurePackageNode(pkg string) *Node {
	pkgNode := t.Find(pkg)
	if pkgNode != nil {
		return pkgNode
	}
	pkgNode = &Node{
		ID:      pkg,
		Kind:    KindPackage,
		Name:    pkg,
		PkgPath: pkg,
		Parent:  t.Root,
	}
	if t.byID == nil {
		t.byID = map[string]*Node{}
	}
	t.byID[pkgNode.ID] = pkgNode
	t.Root.Children = append(t.Root.Children, pkgNode)
	return pkgNode
}

// chainNode walks (or creates) the test/subtest node for the full test-name
// path path under pkg and returns it. The first segment of path is a
// top-level test (KindTest); each further segment is a subtest (KindSubtest).
// Missing intermediate nodes are created as needed. The path must be non-empty
// with no empty segments; callers guard that.
func (t *Tree) chainNode(pkg, path string) *Node {
	pkgNode := t.ensurePackageNode(pkg)
	cur := pkgNode
	full := ""
	for _, seg := range strings.Split(path, "/") {
		if full != "" {
			full += "/"
		}
		full += seg
		id := testID(pkg, full)
		var child *Node
		for _, c := range cur.Children {
			if c.ID == id {
				child = c
				break
			}
		}
		if child == nil {
			kind := KindSubtest
			if full == seg {
				kind = KindTest
			}
			child = &Node{
				ID:       id,
				Kind:     kind,
				Name:     seg,
				FullName: full,
				PkgPath:  pkg,
				Parent:   cur,
			}
			if t.byID == nil {
				t.byID = map[string]*Node{}
			}
			t.byID[id] = child
			cur.Children = append(cur.Children, child)
		}
		cur = child
	}
	return cur
}

// InsertSubtest adds a subtest under an existing parent test of pkg and returns
// the created (or already existing) node.
//
// name may contain '/' to express nested subtests; intermediate nodes are
// created as needed (e.g. name "a/b/c" yields chain Test/a, Test/a/b,
// Test/a/b/c). The method is idempotent: inserting an existing name returns the
// existing node without duplicating it.
//
// parentFullName is the full test-name path of the parent (e.g. "TestX" or
// "TestX/a"), matching the FullName of an existing node. If the parent cannot
// be resolved (or pkg is not present), nil is returned and nothing changes.
// A name with no non-empty segments (e.g. "" or "/") is invalid: nil is
// returned and nothing changes.
func (t *Tree) InsertSubtest(pkg, parentFullName, name string) *Node {
	if pkg == "" || name == "" || strings.Trim(name, "/") == "" {
		return nil
	}
	if parentFullName != "" {
		if t.Find(pkg) == nil {
			return nil
		}
		parent := t.Find(testID(pkg, parentFullName))
		if parent == nil {
			return nil
		}
		return t.chainNode(pkg, parentFullName+"/"+name)
	}
	// No parent: the subtest chain starts at the top-level test of pkg.
	return t.chainNode(pkg, name)
}

// InsertTest adds a top-level test node under the package pkg (creating the
// package node if absent) and returns the created (or already existing) node.
// This is the counterpart of InsertSubtest for top-level test names that
// discovery missed (e.g. a test added after discovery ran; the TUI inserts one
// on the fly when its run event arrives). The node is created with KindTest;
// idempotent (re-inserting an existing name returns the existing node).
func (t *Tree) InsertTest(pkg, name string) *Node {
	if pkg == "" || name == "" {
		return nil
	}
	return t.chainNode(pkg, name)
}

// SetStatus sets status on exactly the node whose ID matches id. If no such
// node exists the call is a no-op. There is no propagation to descendants.
func (t *Tree) SetStatus(id string, status Status) {
	if n := t.Find(id); n != nil {
		n.Status = status
	}
}

// Find returns the node with the exact ID, or nil if there is no such node.
// Lookups are O(1) through the byID index maintained by SetPackages,
// InsertSubtest and InsertTest.
func (t *Tree) Find(id string) *Node {
	if id == "" || t.byID == nil {
		return nil
	}
	return t.byID[id]
}

// VisibleNodes returns the flattened, depth-first list of nodes that should be
// rendered, honoring each node's Expanded flag. The synthetic root is not
// included; its package children are always visible.
func (t *Tree) VisibleNodes() []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		out = append(out, n)
		if !n.Expanded {
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	if t.Root == nil {
		return out
	}
	for _, c := range t.Root.Children {
		walk(c)
	}
	return out
}

// MoveCursor moves the cursor by delta positions in the current VisibleNodes
// list, clamped to the list bounds. If the visible list is empty the call is a
// no-op (and never panics). If the cursor is not currently visible (e.g. after
// collapsing an ancestor), it moves toward the requested direction from the
// nearest edge of the list.
func (t *Tree) MoveCursor(delta int) {
	vis := t.VisibleNodes()
	if len(vis) == 0 {
		return
	}
	idx := -1
	if t.Cursor != nil {
		for i, n := range vis {
			if n == t.Cursor {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		// Cursor is nil or not in the visible list. Jump to the nearest edge in
		// the requested direction without further movement.
		if delta > 0 {
			t.Cursor = vis[0]
		} else {
			t.Cursor = vis[len(vis)-1]
		}
		return
	}
	idx += delta
	if idx < 0 {
		idx = 0
	} else if idx >= len(vis) {
		idx = len(vis) - 1
	}
	t.Cursor = vis[idx]
}

// ToggleExpand flips the Expanded flag on n. A nil node is a no-op.
func (t *Tree) ToggleExpand(n *Node) {
	if n != nil {
		n.Expanded = !n.Expanded
	}
}

// ResetToNotRun returns exactly the nodes currently in StatusRunning to
// StatusNotRun. It is used on a canceled run to revert in-flight tests so they
// no longer look running. Nodes in any other status are left untouched.
func (t *Tree) ResetToNotRun() {
	if t.Root == nil {
		return
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Status == StatusRunning {
			n.Status = StatusNotRun
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(t.Root)
}

// ForEachTest calls fn for every test/subtest node (KindTest/KindSubtest)
// under n, depth-first. It is the shared walk of CountByStatus, StatusOf and
// the TUI's running-marking; callers may pass nil for n (no-op).
func ForEachTest(n *Node, fn func(*Node)) {
	if n == nil {
		return
	}
	for _, c := range n.Children {
		if c.Kind == KindTest || c.Kind == KindSubtest {
			fn(c)
		}
		ForEachTest(c, fn)
	}
}

// CountByStatus counts test and subtest nodes (KindTest/KindSubtest, i.e. all
// nodes under package nodes, excluding package nodes themselves) by status.
// Every status is present in the returned map. It powers the status bar
// ("Passed N / Failed N").
func (t *Tree) CountByStatus() map[Status]int {
	counts := map[Status]int{
		StatusNotRun:  0,
		StatusRunning: 0,
		StatusPassed:  0,
		StatusFailed:  0,
		StatusSkipped: 0,
	}
	if t.Root == nil {
		return counts
	}
	ForEachTest(t.Root, func(n *Node) { counts[n.Status]++ })
	return counts
}

// StatusOf computes the effective status of a package node from its descendant
// test/subtest nodes. Package status is never stored; it is derived on demand:
//
//   - Failed if at least one descendant test/subtest is Failed;
//   - else Running if at least one descendant is Running;
//   - else Passed if there is at least one descendant test/subtest and every
//     one of them has a terminal status (Passed/Failed/Skipped);
//   - else NotRun (no test descendants, or a mix of terminal and NotRun).
//
// The check recurses through intermediate subtest nodes, so a node deeper in
// the tree influences its package. Calling StatusOf on a non-package node (or
// nil) returns StatusNotRun.
func (t *Tree) StatusOf(n *Node) Status {
	if n == nil || n.Kind != KindPackage {
		return StatusNotRun
	}
	hasTest := false
	anyFailed := false
	anyRunning := false
	allTerminal := true
	ForEachTest(n, func(x *Node) {
		hasTest = true
		switch x.Status {
		case StatusFailed:
			anyFailed = true
		case StatusRunning:
			anyRunning = true
		case StatusPassed, StatusSkipped:
			// terminal; keeps allTerminal true
		default: // StatusNotRun
			allTerminal = false
		}
	})
	if anyFailed {
		return StatusFailed
	}
	if anyRunning {
		return StatusRunning
	}
	if hasTest && allTerminal {
		return StatusPassed
	}
	return StatusNotRun
}
