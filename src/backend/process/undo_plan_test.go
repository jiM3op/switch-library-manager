package process

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// undoTree is a temp folder with files of chosen sizes.
type undoTree struct {
	t    *testing.T
	root string
	line int
	log  MoveLog
}

func newUndoTree(t *testing.T) *undoTree {
	t.Helper()
	root := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return &undoTree{t: t, root: root, line: 6, log: MoveLog{Path: filepath.Join(t.TempDir(), "pre-organize-x.log"), Folder: root, Version: 2, Fingerprint: "abc"}}
}

func (u *undoTree) path(relative string) string {
	return filepath.Join(u.root, filepath.FromSlash(relative))
}

func (u *undoTree) write(relative string, size int) {
	u.t.Helper()
	path := u.path(relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		u.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
		u.t.Fatal(err)
	}
}

// moved adds a logged move from source to destination with the logged size
// (negative: no size, as in a version 1 log).
func (u *undoTree) moved(source, destination string, size int64) {
	u.line++
	entry := MoveLogEntry{Line: u.line, Category: "new_game", Source: u.path(source), Destination: u.path(destination)}
	if size >= 0 {
		entry.Size, entry.HasSize = size, true
	}
	u.log.Moves = append(u.log.Moves, entry)
}

// snapshot lists every file and folder below the temp folder with its size.
func (u *undoTree) snapshot() string {
	u.t.Helper()
	lines := []string{}
	err := filepath.WalkDir(filepath.Dir(u.root), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		lines = append(lines, path+" "+info.Mode().String()+" "+strconv.FormatInt(info.Size(), 10))
		return nil
	})
	if err != nil {
		u.t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func (u *undoTree) plan() UndoPlan {
	u.t.Helper()
	before := u.snapshot()
	plan, err := BuildUndoPlan(u.log)
	if err != nil {
		u.t.Fatal(err)
	}
	if after := u.snapshot(); after != before {
		u.t.Fatalf("planning changed files:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	return plan
}

func classes(plan UndoPlan) map[int]string {
	got := map[int]string{}
	for _, item := range plan.Items {
		got[item.Line] = string(item.Class)
	}
	return got
}

func TestBuildUndoPlanReversesARealPreOrganizeRun(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "nested/new.nsp")
	f.update("0100000000010", "New Game", "new-update.nsp", 65536)
	f.update("0100000000020", "Owned Game", "owned-update.nsp", 65536)
	f.own("0100000000020")
	plan := f.mustBuild(preOrganizeOptions())
	result, err := ExecutePreOrganizePlan(plan, f.scanned, false, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ParseMoveLog(result.LogPath)
	if err != nil {
		t.Fatal(err)
	}

	undo, err := BuildUndoPlan(log)
	if err != nil {
		t.Fatal(err)
	}
	if undo.Counts != (UndoCounts{Ready: 3}) || len(undo.Items) != 3 || undo.Folder != f.root || undo.LogPath != result.LogPath || undo.Fingerprint == "" {
		t.Fatalf("undo = %#v", undo)
	}
	for i, item := range undo.Items {
		move := plan.Moves[len(plan.Moves)-1-i]
		if item.From != move.Destination || item.To != move.Source || item.Line != log.Moves[len(log.Moves)-1-i].Line ||
			item.Category != string(move.Category) || item.Class != UndoReady || item.Reason != "" || !item.HasSize || item.Size != move.SourceSize {
			t.Fatalf("item %d = %#v for move %#v", i, item, move)
		}
	}
	again, err := BuildUndoPlan(log)
	if err != nil || again.Fingerprint != undo.Fingerprint {
		t.Fatalf("fingerprint not stable: %v", err)
	}
}

func TestBuildUndoPlanClassifiesEachMove(t *testing.T) {
	u := newUndoTree(t)
	u.write("A/ready.nsp", 9)
	u.moved("ready.nsp", "A/ready.nsp", 9) // line 7
	u.moved("gone.nsp", "A/gone.nsp", 9)   // line 8: moved away since
	u.write("A/taken.nsp", 9)
	u.write("taken.nsp", 3)
	u.moved("taken.nsp", "A/taken.nsp", 9) // line 9: original path in use
	u.write("A/grown.nsp", 12)
	u.moved("grown.nsp", "A/grown.nsp", 9) // line 10: other size
	if err := os.MkdirAll(u.path("A/folder.nsp"), 0o755); err != nil {
		t.Fatal(err)
	}
	u.moved("folder.nsp", "A/folder.nsp", 9) // line 11: now a folder
	u.write("blocker", 1)
	u.write("A/blocked.nsp", 9)
	u.moved("blocker/blocked.nsp", "A/blocked.nsp", 9) // line 12: a file where a parent folder must go
	u.write("A/v1.nsp", 4)
	u.moved("old/deep/v1.nsp", "A/v1.nsp", -1) // line 13: no size logged; parents recreated later

	plan := u.plan()
	want := map[int]string{7: "ready", 8: "missing", 9: "occupied", 10: "changed", 11: "changed", 12: "occupied", 13: "ready"}
	if got := classes(plan); len(got) != len(want) {
		t.Fatalf("classes = %v", got)
	} else {
		for line, class := range want {
			if got[line] != class {
				t.Fatalf("line %d = %s, want %s (all %v)", line, got[line], class, got)
			}
		}
	}
	if plan.Counts != (UndoCounts{Ready: 2, Missing: 1, Occupied: 2, Changed: 2}) {
		t.Fatalf("counts = %#v", plan.Counts)
	}
	if plan.Items[0].Line != 13 || plan.Items[len(plan.Items)-1].Line != 7 {
		t.Fatal("items are not in reverse order")
	}
	reasons := map[int]string{}
	for _, item := range plan.Items {
		reasons[item.Line] = item.Reason
	}
	for line, want := range map[int]string{
		8:  "no longer at " + u.path("A/gone.nsp"),
		9:  "already at " + u.path("taken.nsp"),
		10: "the file is 12 bytes, but the log recorded 9",
		11: "is no longer a regular file",
		12: "in the way at " + u.path("blocker"),
	} {
		if !strings.Contains(reasons[line], want) {
			t.Fatalf("line %d reason %q, want %q", line, reasons[line], want)
		}
	}
}

func TestBuildUndoPlanFollowsFilesMovedTwice(t *testing.T) {
	u := newUndoTree(t)
	u.write("C/file.nsp", 9)
	u.moved("A/file.nsp", "B/file.nsp", 9) // line 7
	u.moved("B/file.nsp", "C/file.nsp", 9) // line 8
	plan := u.plan()
	if got := classes(plan); got[8] != "ready" || got[7] != "ready" {
		t.Fatalf("chain = %v", got)
	}
	if plan.Items[0].From != u.path("C/file.nsp") || plan.Items[1].To != u.path("A/file.nsp") {
		t.Fatalf("order = %#v", plan.Items)
	}

	// An unrelated file at B blocks the second undo; the first must not move
	// that file to A.
	u.write("B/file.nsp", 5)
	plan = u.plan()
	if got := classes(plan); got[8] != "occupied" || got[7] != "missing" {
		t.Fatalf("blocked chain = %v", got)
	}
	if !strings.Contains(plan.Items[1].Reason, "line 8 moved this file on") {
		t.Fatalf("reason = %q", plan.Items[1].Reason)
	}

	// A path used as source twice: the later file goes back first, the
	// earlier one then finds its original path taken.
	v := newUndoTree(t)
	v.write("first.nsp", 9)
	v.write("second.nsp", 7)
	v.moved("A.nsp", "first.nsp", 9)  // line 7
	v.moved("A.nsp", "second.nsp", 7) // line 8
	plan = v.plan()
	if got := classes(plan); got[8] != "ready" || got[7] != "occupied" {
		t.Fatalf("reused source = %v", got)
	}
	if !strings.Contains(plan.Items[1].Reason, "line 8 moves another file back to") {
		t.Fatalf("reason = %q", plan.Items[1].Reason)
	}

	// A destination emptied by an earlier undo step counts as missing.
	w := newUndoTree(t)
	w.write("X/a.nsp", 9)
	w.moved("a.nsp", "X/a.nsp", 9)   // line 7
	w.moved("X/a.nsp", "b/a.nsp", 9) // line 8: its later move is not in the tree
	plan = w.plan()
	if got := classes(plan); got[8] != "missing" || got[7] != "missing" {
		t.Fatalf("broken chain = %v", got)
	}
}

func TestBuildUndoPlanTreatsSameFileAsInPlace(t *testing.T) {
	u := newUndoTree(t)
	u.write("Game [0100abc].nsp", 9)
	upper := u.path("Game [0100ABC].nsp")
	if _, err := os.Lstat(upper); err != nil {
		t.Skip("the temp volume is case-sensitive")
	}
	u.moved("Game [0100abc].nsp", "Game [0100ABC].nsp", 9)
	plan := u.plan()
	if plan.Counts != (UndoCounts{InPlace: 1}) || plan.Items[0].Reason != "the file is already at its original path" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestBuildUndoPlanRefusesUnsafeLogs(t *testing.T) {
	u := newUndoTree(t)
	u.write("A/a.nsp", 9)
	u.moved("a.nsp", "A/a.nsp", 9)

	outside := u.log
	outside.Moves = []MoveLogEntry{{Line: 7, Source: filepath.Join(filepath.Dir(u.root), "elsewhere.nsp"), Destination: u.path("A/a.nsp")}}
	if _, err := BuildUndoPlan(outside); err == nil || !strings.Contains(err.Error(), "line 7 names a path outside the folder") {
		t.Fatalf("outside err = %v", err)
	}
	root := u.log
	root.Moves = []MoveLogEntry{{Line: 7, Source: u.root, Destination: u.path("A/a.nsp")}}
	if _, err := BuildUndoPlan(root); err == nil {
		t.Fatal("the folder itself accepted as a source")
	}

	gone := u.log
	gone.Folder = filepath.Join(u.root, "not-connected")
	if _, err := BuildUndoPlan(gone); err == nil || !strings.Contains(err.Error(), "connect its drive") {
		t.Fatalf("missing folder err = %v", err)
	}
	file := u.log
	file.Folder = u.path("A/a.nsp")
	if _, err := BuildUndoPlan(file); err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Fatalf("file folder err = %v", err)
	}
	relative := u.log
	relative.Folder = "downloads"
	if _, err := BuildUndoPlan(relative); err == nil {
		t.Fatal("relative folder accepted")
	}

	// The fingerprint follows the ready moves and the log.
	plan := u.plan()
	u.write("a.nsp", 1)
	if changed := u.plan(); changed.Fingerprint == plan.Fingerprint || changed.Counts.Occupied != 1 {
		t.Fatalf("fingerprint did not change: %#v", changed)
	}
	if err := os.Remove(u.path("a.nsp")); err != nil {
		t.Fatal(err)
	}
	other := u.log
	other.Path += ".other"
	if otherPlan, err := BuildUndoPlan(other); err != nil || otherPlan.Fingerprint == plan.Fingerprint {
		t.Fatalf("fingerprint ignores the log: %v", err)
	}
}
