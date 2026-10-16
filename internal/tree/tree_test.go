package tree

import (
	"reflect"
	"testing"
)

// testTree returns a Tree populated with two packages and a handful of tests.
func testTree() *Tree {
	t := New()
	t.SetPackages(
		[]string{"example.com/a", "example.com/b"},
		map[string][]string{
			"example.com/a": {"TestOne", "TestTwo"},
			"example.com/b": {"TestThree"},
		},
	)
	return t
}

func TestSetPackagesBuildsRootPackageNodes(t *testing.T) {
	tree := testTree()

	pkgA := tree.Find("example.com/a")
	if pkgA == nil {
		t.Fatal("package example.com/a not found")
	}
	if pkgA.Kind != KindPackage {
		t.Fatalf("pkgA.Kind = %v, want KindPackage", pkgA.Kind)
	}
	if pkgA.Parent != tree.Root {
		t.Fatal("pkgA.Parent is not the root")
	}
	if len(pkgA.Children) != 2 {
		t.Fatalf("pkgA has %d children, want 2", len(pkgA.Children))
	}
	for _, child := range pkgA.Children {
		if child.Kind != KindTest {
			t.Errorf("child %s Kind = %v, want KindTest", child.Name, child.Kind)
		}
		if child.PkgPath != "example.com/a" {
			t.Errorf("child %s PkgPath = %q, want example.com/a", child.Name, child.PkgPath)
		}
		if child.Parent != pkgA {
			t.Errorf("child %s Parent is not pkgA", child.Name)
		}
	}

	pkgB := tree.Find("example.com/b")
	if pkgB == nil {
		t.Fatal("package example.com/b not found")
	}
	if len(pkgB.Children) != 1 || pkgB.Children[0].Name != "TestThree" {
		t.Fatalf("pkgB children = %d, want [TestThree]", len(pkgB.Children))
	}
}

func TestRootHasNoStatusOrCount(t *testing.T) {
	tree := testTree()
	// Package nodes hold no stored status.
	pkgA := tree.Find("example.com/a")
	if pkgA.Status != 0 {
		t.Fatalf("package node stores Status = %v, want 0", pkgA.Status)
	}
	// CountByStatus counts only test nodes (not packages).
	counts := tree.CountByStatus()
	if got := counts[StatusNotRun]; got != 3 {
		t.Fatalf("CountByStatus[NotRun] = %d, want 3 (three tests)", got)
	}
	if total := counts[StatusNotRun] + counts[StatusRunning] + counts[StatusPassed] +
		counts[StatusFailed] + counts[StatusSkipped]; total != 3 {
		t.Fatalf("CountByStatus total = %d, want 3", total)
	}
}

func TestInsertSubtestNestedChain(t *testing.T) {
	tree := testTree()
	// Build TestOne/a/b/c chain.
	node := tree.InsertSubtest("example.com/a", "TestOne", "a/b/c")
	if node == nil {
		t.Fatal("InsertSubtest returned nil")
	}
	if node.FullName != "TestOne/a/b/c" {
		t.Fatalf("FullName = %q, want TestOne/a/b/c", node.FullName)
	}
	if node.Name != "c" {
		t.Fatalf("Name = %q, want c", node.Name)
	}

	// Intermediate nodes exist with correct IDs and kinds.
	for _, full := range []string{"TestOne/a", "TestOne/a/b", "TestOne/a/b/c"} {
		n := tree.Find("example.com/a::" + full)
		if n == nil {
			t.Fatalf("node %s not found", full)
		}
		if n.Kind != KindSubtest {
			t.Errorf("node %s Kind = %v, want KindSubtest", full, n.Kind)
		}
	}

	// Parent chain is wired correctly.
	a := tree.Find("example.com/a::TestOne/a")
	b := tree.Find("example.com/a::TestOne/a/b")
	c := tree.Find("example.com/a::TestOne/a/b/c")
	if a.Parent == nil || a.Parent.FullName != "TestOne" {
		t.Errorf("a.Parent = %+v, want TestOne", a.Parent)
	}
	if b.Parent != a {
		t.Error("b.Parent is not a")
	}
	if c.Parent != b {
		t.Error("c.Parent is not b")
	}
}

func TestInsertSubtestIsIdempotent(t *testing.T) {
	tree := testTree()
	first := tree.InsertSubtest("example.com/a", "TestOne", "a/b")
	if first == nil {
		t.Fatal("first InsertSubtest returned nil")
	}
	second := tree.InsertSubtest("example.com/a", "TestOne", "a/b")
	if second != first {
		t.Error("second InsertSubtest returned a different node, want the existing one")
	}
	// No duplicate children.
	pkgA := tree.Find("example.com/a")
	testOne := tree.Find("example.com/a::TestOne")
	if tree.Find("example.com/a::TestOne/a") == nil {
		t.Error("TestOne/a missing after second insert")
	}
	if count := len(testOne.Children); count != 1 {
		t.Errorf("TestOne children = %d, want 1", count)
	}
	if count := len(pkgA.Children); count != 2 {
		t.Errorf("pkgA children = %d, want 2", count)
	}
}

func TestInsertSubtestMissingParentReturnsNil(t *testing.T) {
	tree := testTree()
	if n := tree.InsertSubtest("example.com/a", "DoesNotExist", "a"); n != nil {
		t.Fatalf("InsertSubtest under missing parent returned %+v, want nil", n)
	}
	if n := tree.InsertSubtest("example.com/missing", "TestOne", "a"); n != nil {
		t.Fatalf("InsertSubtest under missing package returned %+v, want nil", n)
	}
}

func TestSetStatusExactIDNoPropagation(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "a/b")

	// Set status on the subtest node only.
	tree.SetStatus("example.com/a::TestOne/a/b", StatusFailed)
	if tree.Find("example.com/a::TestOne/a/b").Status != StatusFailed {
		t.Fatal("subtest status was not set")
	}
	// Ancestors and siblings must be untouched.
	if tree.Find("example.com/a::TestOne").Status != StatusNotRun {
		t.Error("parent test status was affected (propagation happened)")
	}
	if tree.Find("example.com/a::TestOne/a").Status != StatusNotRun {
		t.Error("intermediate node status was affected")
	}
	if tree.Find("example.com/a::TestTwo").Status != StatusNotRun {
		t.Error("sibling test status was affected")
	}
	// Package node never stores the status.
	if tree.Find("example.com/a").Status != 0 {
		t.Error("package node stored a status")
	}
}

func TestSetStatusUnknownIDNoop(t *testing.T) {
	tree := testTree()
	tree.SetStatus("example.com/a::NoSuchTest", StatusPassed) // must not panic
	counts := tree.CountByStatus()
	if counts[StatusPassed] != 0 {
		t.Fatalf("unknown ID set a status: %+v", counts)
	}
}

func TestStatusOfComputation(t *testing.T) {
	cases := []struct {
		name   string
		status []Status // statuses for TestOne, TestTwo (in that order)
		want   Status
	}{
		{"not run", []Status{StatusNotRun, StatusNotRun}, StatusNotRun},
		{"all passed", []Status{StatusPassed, StatusPassed}, StatusPassed},
		{"one running", []Status{StatusPassed, StatusRunning}, StatusRunning},
		{"one failed", []Status{StatusPassed, StatusFailed}, StatusFailed},
		{"failed wins over running", []Status{StatusFailed, StatusRunning}, StatusFailed},
		{"mixed terminal and notrun", []Status{StatusPassed, StatusNotRun}, StatusNotRun},
		{"all skipped", []Status{StatusSkipped, StatusSkipped}, StatusPassed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := testTree()
			tree.SetStatus("example.com/a::TestOne", tc.status[0])
			tree.SetStatus("example.com/a::TestTwo", tc.status[1])
			got := tree.StatusOf(tree.Find("example.com/a"))
			if got != tc.want {
				t.Fatalf("StatusOf(pkgA) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStatusOfRecursesIntoSubtests(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "x/y")
	// Only a deep subtest fails.
	tree.SetStatus("example.com/a::TestOne/x/y", StatusFailed)
	if got := tree.StatusOf(tree.Find("example.com/a")); got != StatusFailed {
		t.Fatalf("StatusOf = %v, want Failed (deep subtest must count)", got)
	}
}

func TestStatusOfNonPackageAndEmpty(t *testing.T) {
	tree := testTree()
	if got := tree.StatusOf(nil); got != StatusNotRun {
		t.Errorf("StatusOf(nil) = %v, want NotRun", got)
	}
	testOne := tree.Find("example.com/a::TestOne")
	if got := tree.StatusOf(testOne); got != StatusNotRun {
		t.Errorf("StatusOf(test node) = %v, want NotRun", got)
	}

	empty := New() // no packages
	if got := empty.StatusOf(empty.Root); got != StatusNotRun {
		t.Errorf("StatusOf(empty root) = %v, want NotRun", got)
	}
}

func TestVisibleNodesExpandCollapse(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "a/b")
	tree.InsertSubtest("example.com/a", "TestTwo", "a")

	// Capture IDs in order for a fully collapsed view (all Expanded=false).
	ids := func() []string {
		var out []string
		for _, n := range tree.VisibleNodes() {
			out = append(out, n.ID)
		}
		return out
	}

	collapsed := ids()
	wantCollapsed := []string{
		"example.com/a", "example.com/b",
	}
	if !reflect.DeepEqual(collapsed, wantCollapsed) {
		t.Fatalf("collapsed visible = %v, want %v", collapsed, wantCollapsed)
	}

	// Expand package a: its tests become visible; subtests stay hidden.
	tree.Find("example.com/a").Expanded = true
	afterExpandPkg := ids()
	wantAfterExpandPkg := []string{
		"example.com/a", "example.com/a::TestOne", "example.com/a::TestTwo", "example.com/b",
	}
	if !reflect.DeepEqual(afterExpandPkg, wantAfterExpandPkg) {
		t.Fatalf("expanded pkg visible = %v, want %v", afterExpandPkg, wantAfterExpandPkg)
	}

	// Expand TestOne: its direct children appear; TestOne/a is not expanded, so
	// TestOne/a/b stays hidden. TestTwo's own subtest stays hidden too.
	tree.Find("example.com/a::TestOne").Expanded = true
	afterExpandTest := ids()
	wantAfterExpandTest := []string{
		"example.com/a", "example.com/a::TestOne", "example.com/a::TestOne/a",
		"example.com/a::TestTwo", "example.com/b",
	}
	if !reflect.DeepEqual(afterExpandTest, wantAfterExpandTest) {
		t.Fatalf("expanded test visible = %v, want %v", afterExpandTest, wantAfterExpandTest)
	}

	// Expand the intermediate TestOne/a to reveal the full a/b chain.
	tree.Find("example.com/a::TestOne/a").Expanded = true
	afterExpandIntermediate := ids()
	wantAfterExpandIntermediate := []string{
		"example.com/a", "example.com/a::TestOne", "example.com/a::TestOne/a",
		"example.com/a::TestOne/a/b", "example.com/a::TestTwo", "example.com/b",
	}
	if !reflect.DeepEqual(afterExpandIntermediate, wantAfterExpandIntermediate) {
		t.Fatalf("expanded intermediate visible = %v, want %v", afterExpandIntermediate, wantAfterExpandIntermediate)
	}
}

func TestToggleExpand(t *testing.T) {
	tree := testTree()
	testOne := tree.Find("example.com/a::TestOne")
	if testOne.Expanded {
		t.Fatal("TestOne unexpectedly expanded")
	}
	tree.ToggleExpand(testOne)
	if !testOne.Expanded {
		t.Fatal("ToggleExpand did not expand")
	}
	tree.ToggleExpand(testOne)
	if testOne.Expanded {
		t.Fatal("ToggleExpand did not collapse")
	}
	tree.ToggleExpand(nil) // must not panic
	if testOne.Expanded {
		t.Fatal("ToggleExpand(nil) mutated the node (it stayed expanded)")
	}
	// Expanding a test reveals its subtests (with the package expanded too).
	tree.InsertSubtest("example.com/a", "TestOne", "a")
	tree.Find("example.com/a").Expanded = true
	tree.ToggleExpand(testOne)
	if got := len(tree.VisibleNodes()); got != 5 { // a, a::TestOne, a::TestOne/a, a::TestTwo, b
		t.Fatalf("after expand visible nodes = %d, want 5", got)
	}
}

func TestMoveCursor(t *testing.T) {
	tree := testTree()
	tree.Find("example.com/a").Expanded = true
	tree.Find("example.com/b").Expanded = true
	// Visible: a, a::TestOne, a::TestTwo, b, b::TestThree (5 nodes).
	nodes := tree.VisibleNodes()
	if len(nodes) != 5 {
		t.Fatalf("visible = %d, want 5", len(nodes))
	}

	// Move up from nil starts at the last node.
	tree.Cursor = nil
	tree.MoveCursor(-1)
	if tree.Cursor != nodes[len(nodes)-1] {
		t.Fatalf("move up from nil cursor = %s, want last", tree.Cursor.FullName)
	}
	// Moving down from the last node stays clamped at the last node.
	tree.MoveCursor(1)
	if tree.Cursor != nodes[len(nodes)-1] {
		t.Fatalf("moving down from last clamped to %s, want last", tree.Cursor.FullName)
	}
	// Clamp at top.
	tree.MoveCursor(-5)
	if tree.Cursor != nodes[0] {
		t.Fatalf("cursor = %s, want first (clamped)", tree.Cursor.FullName)
	}
	// Move to 2 then clamp at bottom.
	tree.MoveCursor(2)
	if tree.Cursor != nodes[2] {
		t.Fatalf("cursor = %s, want %s", tree.Cursor.FullName, nodes[2].FullName)
	}
	tree.MoveCursor(100)
	if tree.Cursor != nodes[len(nodes)-1] {
		t.Fatalf("cursor = %s, want last (clamped)", tree.Cursor.FullName)
	}
}

func TestMoveCursorEmptyListDoesNotPanic(t *testing.T) {
	tree := New()
	tree.MoveCursor(1)
	tree.MoveCursor(-1)
	if tree.Cursor != nil {
		t.Fatalf("cursor = %+v, want nil", tree.Cursor)
	}
}

func TestMoveCursorWhenCursorHidden(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "a")
	// Cursor on the subtest, then collapse its ancestor so it is not visible.
	sub := tree.Find("example.com/a::TestOne/a")
	tree.Cursor = sub
	// Collapse package a so the subtest is not visible.
	tree.Find("example.com/a").Expanded = false
	tree.MoveCursor(1) // must not panic; picks nearest edge
	if tree.Cursor == nil {
		t.Fatal("cursor is nil after MoveCursor with hidden cursor")
	}
	visible := tree.VisibleNodes()
	if tree.Cursor != visible[0] {
		t.Fatalf("cursor = %s, want first visible %s", tree.Cursor.FullName, visible[0].FullName)
	}
}

func TestResetToNotRunOnlyRunning(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "a")
	// Distribute statuses: one running, one passed, one failed, one skipped.
	tree.SetStatus("example.com/a::TestOne", StatusRunning)
	tree.SetStatus("example.com/a::TestOne/a", StatusRunning)
	tree.SetStatus("example.com/a::TestTwo", StatusPassed)
	tree.SetStatus("example.com/b::TestThree", StatusFailed)

	tree.ResetToNotRun()

	if got := tree.Find("example.com/a::TestOne").Status; got != StatusNotRun {
		t.Errorf("TestOne status = %v, want NotRun", got)
	}
	if got := tree.Find("example.com/a::TestOne/a").Status; got != StatusNotRun {
		t.Errorf("subtest status = %v, want NotRun", got)
	}
	if got := tree.Find("example.com/a::TestTwo").Status; got != StatusPassed {
		t.Errorf("TestTwo status = %v, want Passed (only running reset)", got)
	}
	if got := tree.Find("example.com/b::TestThree").Status; got != StatusFailed {
		t.Errorf("TestThree status = %v, want Failed (only running reset)", got)
	}

	// ResetToNotRun on a clean tree does not change anything (idempotent safe).
	tree2 := testTree()
	tree2.ResetToNotRun()
	if got := tree2.CountByStatus()[StatusPassed]; got != 0 {
		t.Fatalf("clean tree produced statuses: %+v", tree2.CountByStatus())
	}
}

func TestCountByStatusByKind(t *testing.T) {
	tree := testTree()
	tree.InsertSubtest("example.com/a", "TestOne", "a/b")
	// test nodes: TestOne, TestOne/a, TestOne/a/b, TestTwo, TestThree = 5
	tree.SetStatus("example.com/a::TestOne", StatusPassed)
	tree.SetStatus("example.com/a::TestOne/a", StatusFailed)
	tree.SetStatus("example.com/a::TestOne/a/b", StatusPassed)
	tree.SetStatus("example.com/a::TestTwo", StatusSkipped)
	tree.SetStatus("example.com/b::TestThree", StatusRunning)

	counts := tree.CountByStatus()
	if counts[StatusPassed] != 2 {
		t.Errorf("Passed = %d, want 2", counts[StatusPassed])
	}
	if counts[StatusFailed] != 1 {
		t.Errorf("Failed = %d, want 1", counts[StatusFailed])
	}
	if counts[StatusSkipped] != 1 {
		t.Errorf("Skipped = %d, want 1", counts[StatusSkipped])
	}
	if counts[StatusRunning] != 1 {
		t.Errorf("Running = %d, want 1", counts[StatusRunning])
	}
	if counts[StatusNotRun] != 0 {
		t.Errorf("NotRun = %d, want 0", counts[StatusNotRun])
	}
	// All statuses always present.
	if total := counts[StatusNotRun] + counts[StatusPassed] + counts[StatusFailed] +
		counts[StatusSkipped] + counts[StatusRunning]; total != 5 {
		t.Errorf("total = %d, want 5", total)
	}
}

func TestInsertSubtestEmptyNameNoMutation(t *testing.T) {
	tree := testTree()
	testOne := tree.Find("example.com/a::TestOne")
	if children := len(testOne.Children); children != 0 {
		t.Fatalf("TestOne has %d children before insert, want 0", children)
	}
	// An empty name (or an all-empty-segment name) is invalid input: nothing
	// changes and the package subtree is left untouched.
	if n := tree.InsertSubtest("example.com/a", "TestOne", ""); n != nil {
		t.Fatalf("InsertSubtest(\"\") = %+v, want nil", n)
	}
	if n := tree.InsertSubtest("example.com/a", "TestOne", "/"); n != nil {
		t.Fatalf("InsertSubtest(\"/\") = %+v, want nil", n)
	}
	if children := len(testOne.Children); children != 0 {
		t.Fatalf("TestOne has %d children after empty inserts, want 0", children)
	}
	if n := tree.Find("example.com/a::TestOne"); n != testOne {
		t.Fatalf("TestOne node lost or replaced after empty inserts")
	}
}

func TestFindGuards(t *testing.T) {
	if n := (&Tree{}).Find("x"); n != nil {
		t.Fatalf("Find on a nil-Root tree = %+v, want nil", n)
	}
	if n := (&Tree{}).Find(""); n != nil {
		t.Fatalf("Find(\"\") = %+v, want nil", n)
	}
	// A well-formed tree: the guards plus a real lookup.
	tree := testTree()
	if n := tree.Find(""); n != nil {
		t.Fatalf("Find(\"\") on a populated tree = %+v, want nil", n)
	}
	if tree.Find("example.com/a") == nil {
		t.Fatal("Find missed an existing package node")
	}
	if tree.Find("example.com/missing") != nil {
		t.Fatal("Find returned a node for a missing ID")
	}
}

func TestInsertTest(t *testing.T) {
	tree := testTree()

	// Create a test under an existing package.
	n1 := tree.InsertTest("example.com/a", "TestNew")
	if n1 == nil {
		t.Fatal("InsertTest returned nil for a valid insert")
	}
	if n1.Kind != KindTest {
		t.Fatalf("InsertTest Kind = %v, want KindTest", n1.Kind)
	}
	if n1.FullName != "TestNew" || n1.Name != "TestNew" {
		t.Fatalf("InsertTest node = %+v, want FullName/Name TestNew", n1)
	}
	if n1.PkgPath != "example.com/a" {
		t.Fatalf("InsertTest PkgPath = %q, want example.com/a", n1.PkgPath)
	}
	if n1.Parent == nil || n1.Parent.ID != "example.com/a" {
		t.Fatalf("InsertTest parent = %+v, want the package node", n1.Parent)
	}
	// Idempotent: re-inserting returns the same node, no duplicate children.
	n2 := tree.InsertTest("example.com/a", "TestNew")
	if n2 != n1 {
		t.Fatalf("second InsertTest = %p, want the same node %p", n2, n1)
	}
	pkgA := tree.Find("example.com/a")
	if count := len(pkgA.Children); count != 3 {
		t.Fatalf("pkgA children = %d, want 3 (TestOne, TestTwo, TestNew)", count)
	}
	// The byID index is in sync.
	if tree.Find("example.com/a::TestNew") != n1 {
		t.Error("byID index does not resolve the inserted test")
	}

	// A test under a missing package creates the package node too.
	n3 := tree.InsertTest("example.com/newpkg", "TestX")
	if n3 == nil {
		t.Fatal("InsertTest under a missing package returned nil")
	}
	pkgNew := tree.Find("example.com/newpkg")
	if pkgNew == nil {
		t.Fatal("missing package node was not created")
	}
	if pkgNew.Kind != KindPackage || len(pkgNew.Children) != 1 {
		t.Fatalf("created package = kind %v children %d, want KindPackage/1", pkgNew.Kind, len(pkgNew.Children))
	}
	if n3.Parent != pkgNew {
		t.Fatal("TestX parent is not the created package node")
	}
	// The created package is a child of the root and stays collapsed.
	if pkgNew.Parent != tree.Root || pkgNew.Expanded {
		t.Fatalf("created package parent/expanded = %p/%v, want root/collapsed", pkgNew.Parent, pkgNew.Expanded)
	}
	// Re-inserting an existing test under the created package is idempotent.
	if n4 := tree.InsertTest("example.com/newpkg", "TestX"); n4 != n3 {
		t.Fatal("second InsertTest under the created package returned a different node")
	}

	// Empty package or name is invalid: nil, and nothing changes.
	if n := tree.InsertTest("", "TestY"); n != nil {
		t.Fatalf("InsertTest(\"\", ...) = %+v, want nil", n)
	}
	if n := tree.InsertTest("example.com/a", ""); n != nil {
		t.Fatalf("InsertTest(..., \"\") = %+v, want nil", n)
	}
	if count := len(tree.Find("example.com/a").Children); count != 3 {
		t.Fatalf("invalid inserts changed the child count to %d, want 3", count)
	}
}

func TestInsertSubtestWithoutParent(t *testing.T) {
	tree := testTree()
	// A chain whose first segment is a top-level test: it is created as
	// KindTest, the rest as KindSubtest (no parent required).
	node := tree.InsertSubtest("example.com/a", "", "TestT/a/b")
	if node == nil {
		t.Fatal("InsertSubtest with empty parent returned nil")
	}
	top := tree.Find("example.com/a::TestT")
	if top == nil || top.Kind != KindTest {
		t.Fatalf("first-segment node = %+v, want a KindTest node", top)
	}
	if node.FullName != "TestT/a/b" || node.Kind != KindSubtest {
		t.Fatalf("chain end = %s/%v, want TestT/a/b KindSubtest", node.FullName, node.Kind)
	}
	if tree.Find("example.com/a::TestT/a") == nil {
		t.Error("intermediate node TestT/a missing")
	}
}
