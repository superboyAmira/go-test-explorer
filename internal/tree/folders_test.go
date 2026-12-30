package tree

import "testing"

func TestModuleFolders(t *testing.T) {
	const mod = "example.org/project"
	const base = mod + "/integration"
	const child = base + "/child"
	for _, order := range [][]string{{base, child}, {child, base}} {
		tr := New()
		tr.SetModulePackages(mod, order, map[string][]string{base: {"TestA"}, child: {"TestA"}})
		folder := tr.Find(base + "/")
		local, sub := tr.Find(base), tr.Find(child)
		if folder == nil || folder.Kind != KindFolder || folder.Parent != tr.Root ||
			len(folder.Children) != 2 || folder.Children[0] != local || folder.Children[1] != sub {
			t.Fatalf("bad folder for discovery order %v: %+v", order, folder)
		}
		if local.Name != "." || sub.Name != "child" || local.Parent != folder || sub.Parent != folder {
			t.Fatalf("bad package labels or parents: %+v, %+v", local, sub)
		}
		tr.SetStatus(testID(base, "TestA"), StatusPassed)
		if tr.StatusOf(local) != StatusPassed || tr.StatusOf(folder) != StatusNotRun {
			t.Fatal("local run must not mark unrun children as passed")
		}
		tr.SetStatus(testID(child, "TestA"), StatusPassed)
		if tr.StatusOf(folder) != StatusPassed || tr.CountByStatus()[StatusPassed] != 2 {
			t.Fatal("same test name in two packages must count twice")
		}
	}
}

func TestFolderAddedDuringRun(t *testing.T) {
	tr := New()
	tr.SetModulePackages("mod", []string{"mod/api"}, map[string][]string{"mod/api": {"TestExisting"}})
	pkg := tr.Find("mod/api")
	tr.Cursor = pkg
	tr.SetStatus(testID("mod/api", "TestExisting"), StatusPassed)
	tr.InsertTest("mod/api/v2", "TestNew")
	visible := tr.VisibleNodes()
	if len(visible) != 3 || visible[1] != tr.Cursor || visible[2].Name != "v2" ||
		tr.StatusOf(pkg) != StatusPassed || tr.Root.PackageCount() != 2 {
		t.Fatalf("package lost after adding a nested package: %v", visible)
	}
}

func TestPackagePathsOutsideModule(t *testing.T) {
	tr := New()
	const mod = "example.org/mod"
	paths := []string{mod, mod + "extra/suite", "other.org/pkg"}
	tr.SetModulePackages(mod, paths, nil)
	for i, pkg := range paths {
		n := tr.Root.Children[i]
		if n.Name != pkg || n.PkgPath != pkg || n.Kind != KindPackage {
			t.Fatalf("unexpected package for %s: %+v", pkg, n)
		}
	}
}
