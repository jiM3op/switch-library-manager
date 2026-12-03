package process

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// treeListing lists every file and folder below root with file sizes.
func treeListing(t *testing.T, root string) string {
	t.Helper()
	lines := []string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			lines = append(lines, filepath.ToSlash(relative)+"/")
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		lines = append(lines, filepath.ToSlash(relative)+" "+strconv.FormatInt(info.Size(), 10))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func mustWrite(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustUndoPlan(t *testing.T, logPath string) UndoPlan {
	t.Helper()
	log, err := ParseMoveLog(logPath)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildUndoPlan(log)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestExecuteUndoPlanRestoresTheTreeBeforePreOrganize(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "nested/deep/new.nsp")
	f.update("0100000000010", "New Game", "nested/._New Game [0100000000010800][v65536].nsp", 65536)
	f.dlc("0100000000010", "New Game", "0100000000011001", "New Game DLC [0100000000011001].nsp")
	f.update("0100000000020", "Owned Game", "owned/Owned Game [0100000000020800][v65536].nsp", 65536)
	f.own("0100000000020")
	mustWrite(t, filepath.Join(f.root, "notes.txt"), 3)
	before := treeListing(t, f.root)

	plan := f.mustBuild(preOrganizeOptions())
	logFolder := t.TempDir()
	preOrganized, err := ExecutePreOrganizePlan(plan, f.scanned, false, logFolder, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Finder leaves its files in the new folders.
	gameFolder := filepath.Join(f.root, "New Game [0100000000010000]")
	mustWrite(t, filepath.Join(gameFolder, ".DS_Store"), 6)
	mustWrite(t, filepath.Join(gameFolder, "Updates", "._New Game [0100000000011001][v0].nsp"), 4)
	if treeListing(t, f.root) == before {
		t.Fatal("pre-organize changed nothing")
	}

	undo := mustUndoPlan(t, preOrganized.LogPath)
	if undo.Counts != (UndoCounts{Ready: 4}) {
		t.Fatalf("undo counts = %#v", undo.Counts)
	}
	progress := &recordingProgress{}
	result, err := ExecuteUndoPlan(undo, logFolder, true, progress)
	if err != nil {
		t.Fatal(err)
	}
	if got := treeListing(t, f.root); got != before {
		t.Fatalf("tree after undo:\n%s\nwant:\n%s", got, before)
	}
	if result.Moved != 4 || len(result.Skipped) != 0 || result.RemovedFolders != 5 || result.MarkerPath != preOrganized.LogPath+UndoneSuffix ||
		result.LogPath != filepath.Join(logFolder, "undo-20261203-101500.log") {
		t.Fatalf("result = %#v", result)
	}
	if len(progress.updates) != 5 || progress.updates[4] != "5/5 done" {
		t.Fatalf("progress = %v", progress.updates)
	}

	// The undo log is a readable v2 log of the moves back.
	undoLog, err := ParseMoveLog(result.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if undoLog.Kind != "undo" || undoLog.Version != 2 || undoLog.State != MoveLogFinished || len(undoLog.Moves) != 4 || undoLog.Folder != f.root {
		t.Fatalf("undo log = %#v", undoLog)
	}
	for i, move := range undoLog.Moves {
		if move.Category != "undo" || move.Source != undo.Items[i].From || move.Destination != undo.Items[i].To || !move.HasSize {
			t.Fatalf("undo log move %d = %#v", i, move)
		}
	}
	content, err := os.ReadFile(result.LogPath)
	if err != nil || !strings.Contains(string(content), "# undoes\t"+filepath.Base(preOrganized.LogPath)+"\n") {
		t.Fatalf("undo log header: %q, %v", content, err)
	}

	// The original log is unchanged and marked undone.
	marker, err := os.ReadFile(result.MarkerPath)
	if err != nil || string(marker) != "undone\t2026-12-03T10:15:00Z\nundo log\tundo-20261203-101500.log\nmoved\t4\nskipped\t0\nnot planned\t0\n" {
		t.Fatalf("marker = %q, %v", marker, err)
	}
	if again, err := ParseMoveLog(preOrganized.LogPath); err != nil || again.State != MoveLogFinished || len(again.Moves) != 4 {
		t.Fatalf("original log changed: %v", err)
	}
	if undone, err := MoveLogUndone(preOrganized.LogPath); err != nil || !undone {
		t.Fatalf("undone = %v, %v", undone, err)
	}
	if _, err := ExecuteUndoPlan(undo, logFolder, true, nil); !errors.Is(err, ErrMoveLogUndone) {
		t.Fatalf("second undo err = %v", err)
	}
	if logs, _ := filepath.Glob(filepath.Join(logFolder, "undo-*.log")); len(logs) != 1 {
		t.Fatalf("second undo wrote a log: %v", logs)
	}
}

type recordingProgress struct{ updates []string }

func (p *recordingProgress) UpdateProgress(curr, total int, message string) {
	if message != "done" {
		message = "move"
	}
	p.updates = append(p.updates, strconv.Itoa(curr)+"/"+strconv.Itoa(total)+" "+message)
}

func TestExecuteUndoPlanSkipsFilesThatChangedAfterThePreview(t *testing.T) {
	fixedPreOrganizeClock(t)
	u := newUndoTree(t)
	u.write("A/one.nsp", 9)
	u.write("A/two.nsp", 9)
	u.write("A/three.nsp", 9)
	u.write("A/never.nsp", 9)
	u.write("never.nsp", 1)
	u.moved("one.nsp", "A/one.nsp", 9)     // line 7
	u.moved("two.nsp", "A/two.nsp", 9)     // line 8
	u.moved("three.nsp", "A/three.nsp", 9) // line 9
	u.moved("never.nsp", "A/never.nsp", 9) // line 10: occupied in the preview
	plan := u.plan()
	if plan.Counts != (UndoCounts{Ready: 3, Occupied: 1}) {
		t.Fatalf("counts = %#v", plan.Counts)
	}
	// After the preview: one original path is taken, one file is gone.
	u.write("two.nsp", 2)
	if err := os.Remove(u.path("A/three.nsp")); err != nil {
		t.Fatal(err)
	}

	logFolder := t.TempDir()
	result, err := ExecuteUndoPlan(plan, logFolder, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 1 || len(result.Skipped) != 2 || result.MarkerPath == "" {
		t.Fatalf("result = %#v", result)
	}
	skipped := map[int]UndoClass{}
	for _, item := range result.Skipped {
		skipped[item.Line] = item.Class
	}
	if skipped[8] != UndoOccupied || skipped[9] != UndoMissing {
		t.Fatalf("skipped = %#v", result.Skipped)
	}
	for path, size := range map[string]int{"one.nsp": 9, "two.nsp": 2, "A/two.nsp": 9, "never.nsp": 1, "A/never.nsp": 9} {
		info, err := os.Stat(u.path(path))
		if err != nil || info.Size() != int64(size) {
			t.Fatalf("%s: %v, %v", path, info, err)
		}
	}
	marker, err := os.ReadFile(result.MarkerPath)
	if err != nil || !strings.Contains(string(marker), "moved\t1\nskipped\t2\nnot planned\t1\n") {
		t.Fatalf("marker = %q, %v", marker, err)
	}
}

func TestExecuteUndoPlanThatStopsLeavesAValidLogAndCanBeResumed(t *testing.T) {
	fixedPreOrganizeClock(t)
	u := newUndoTree(t)
	for _, name := range []string{"a", "b", "c"} {
		u.write("A/"+name+".nsp", 9)
		u.moved("sub/"+name+".nsp", "A/"+name+".nsp", 9)
	}
	plan := u.plan()
	calls := 0
	previous := undoMoveFile
	undoMoveFile = func(move OrganizationMove) error {
		calls++
		if calls == 2 {
			return errors.New("synthetic disk error")
		}
		return previous(move)
	}
	t.Cleanup(func() { undoMoveFile = previous })

	logFolder := t.TempDir()
	result, err := ExecuteUndoPlan(plan, logFolder, true, nil)
	if err == nil || !strings.Contains(err.Error(), "synthetic disk error") {
		t.Fatalf("err = %v", err)
	}
	if result.Moved != 1 || result.MarkerPath != "" {
		t.Fatalf("result = %#v", result)
	}
	if undone, _ := MoveLogUndone(u.log.Path); undone {
		t.Fatal("a stopped undo marked the log as undone")
	}
	stopped, err := ParseMoveLog(result.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != MoveLogStopped || len(stopped.Moves) != 1 || stopped.Footer.Moved != 1 || stopped.Footer.Planned != 3 ||
		!strings.Contains(stopped.Footer.Error, "synthetic disk error") || stopped.Moves[0].Source != u.path("A/c.nsp") {
		t.Fatalf("stopped log = %#v %#v", stopped, stopped.Footer)
	}

	// Preview again: the moved file is no longer at its logged place.
	undoMoveFile = previous
	resumed := u.plan()
	if resumed.Counts != (UndoCounts{Ready: 2, Missing: 1}) {
		t.Fatalf("resumed counts = %#v", resumed.Counts)
	}
	result, err = ExecuteUndoPlan(resumed, logFolder, true, nil)
	if err != nil || result.Moved != 2 || result.MarkerPath == "" || result.RemovedFolders != 1 {
		t.Fatalf("resumed = %#v, %v", result, err)
	}
	if got := treeListing(t, u.root); got != "./\nsub/\nsub/a.nsp 9\nsub/b.nsp 9\nsub/c.nsp 9" {
		t.Fatalf("tree = %q", got)
	}
}

func TestExecuteUndoPlanFollowsAChainOnlyWhenItsLaterMoveWorked(t *testing.T) {
	fixedPreOrganizeClock(t)
	u := newUndoTree(t)
	u.write("C/file.nsp", 9)
	u.moved("A/file.nsp", "B/file.nsp", 9) // line 7
	u.moved("B/file.nsp", "C/file.nsp", 9) // line 8
	plan := u.plan()
	// After the preview an unrelated file takes B, so C cannot go back, and
	// that file must not be moved to A.
	u.write("B/file.nsp", 5)
	result, err := ExecuteUndoPlan(plan, t.TempDir(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 0 || len(result.Skipped) != 2 || result.Skipped[1].Class != UndoMissing || !strings.Contains(result.Skipped[1].Reason, "line 8") {
		t.Fatalf("result = %#v", result)
	}
	if info, err := os.Stat(u.path("B/file.nsp")); err != nil || info.Size() != 5 {
		t.Fatalf("unrelated file moved: %v", err)
	}
	if _, err := os.Stat(u.path("A/file.nsp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("A was filled: %v", err)
	}
}

func TestExecuteUndoPlanRemovesOnlyFoldersEmptyApartFromLeftovers(t *testing.T) {
	fixedPreOrganizeClock(t)
	u := newUndoTree(t)
	moved := func(folder string) {
		u.write(folder+"/game.nsp", 9)
		u.moved(strings.ReplaceAll(folder, "/", "-")+".nsp", folder+"/game.nsp", 9)
	}
	moved("Leftovers")    // .DS_Store and an orphan ._ file: removed
	moved("Pair")         // ._x next to x: kept
	moved("Notes")        // another file: kept
	moved("Deep/er/est")  // empty chain: all three removed
	moved("Sub")          // holds a folder that is not a logged destination: kept
	moved("Linked")       // a .DS_Store that is a symbolic link: kept
	u.write("top.nsp", 9) // root-level destination: the root is never removed
	u.moved("x/top.nsp", "top.nsp", 9)
	mustWrite(t, u.path("Leftovers/.DS_Store"), 6)
	mustWrite(t, u.path("Leftovers/._gone.nsp"), 4)
	mustWrite(t, u.path("Pair/x.nsp"), 1)
	mustWrite(t, u.path("Pair/._x.nsp"), 4)
	mustWrite(t, u.path("Notes/readme.txt"), 1)
	if err := os.MkdirAll(u.path("Sub/inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(u.path("Notes/readme.txt"), u.path("Linked/.DS_Store")); err != nil {
			t.Fatal(err)
		}
	} else {
		mustWrite(t, u.path("Linked/other.txt"), 1)
	}

	plan := u.plan()
	result, err := ExecuteUndoPlan(plan, t.TempDir(), true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 7 || result.RemovedFolders != 4 {
		t.Fatalf("result = %#v", result)
	}
	for _, gone := range []string{"Leftovers", "Deep"} {
		if _, err := os.Lstat(u.path(gone)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s kept: %v", gone, err)
		}
	}
	for _, kept := range []string{"Pair/._x.nsp", "Pair/x.nsp", "Notes/readme.txt", "Sub/inner", "Linked/.DS_Store", "Linked"} {
		if runtime.GOOS == "windows" && kept == "Linked/.DS_Store" {
			continue
		}
		if _, err := os.Lstat(u.path(kept)); err != nil {
			t.Fatalf("%s removed: %v", kept, err)
		}
	}
	if _, err := os.Stat(u.root); err != nil {
		t.Fatalf("root removed: %v", err)
	}
}

func TestExecuteUndoPlanRefusesUnsafeRuns(t *testing.T) {
	fixedPreOrganizeClock(t)
	u := newUndoTree(t)
	u.write("A/a.nsp", 9)
	u.moved("a.nsp", "A/a.nsp", 9)
	plan := u.plan()
	logFolder := t.TempDir()
	check := func(name string, plan UndoPlan, logFolder, want string) {
		t.Helper()
		result, err := ExecuteUndoPlan(plan, logFolder, true, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: err = %v", name, err)
		}
		if result.Moved != 0 || result.LogPath != "" {
			t.Fatalf("%s: result = %#v", name, result)
		}
	}
	check("relative log folder", plan, "logs", "not a full path")
	noLog := plan
	noLog.LogPath = ""
	check("no log", noLog, logFolder, "has no log or folder")
	gone := plan
	gone.Folder = filepath.Join(u.root, "not-connected")
	check("folder gone", gone, logFolder, "connect its drive")
	outside := plan
	outside.Items = append([]UndoItem{}, plan.Items...)
	outside.Items[0].To = filepath.Join(filepath.Dir(u.root), "escaped.nsp")
	check("outside", outside, logFolder, "outside the folder")
	if err := os.WriteFile(u.log.Path+UndoneSuffix, []byte("undone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("already undone", plan, logFolder, ErrMoveLogUndone.Error())
	if err := os.Remove(u.log.Path + UndoneSuffix); err != nil {
		t.Fatal(err)
	}

	nothing := plan
	nothing.Items = []UndoItem{{Line: 7, From: u.path("A/a.nsp"), To: u.path("a.nsp"), Class: UndoMissing}}
	result, err := ExecuteUndoPlan(nothing, logFolder, true, nil)
	if err != nil || result.Moved != 0 || result.LogPath != "" || result.MarkerPath != "" {
		t.Fatalf("nothing to undo: %#v, %v", result, err)
	}
	if names, _ := os.ReadDir(logFolder); len(names) != 0 {
		t.Fatalf("files written for refused runs: %v", names)
	}
	if _, err := os.Stat(u.path("A/a.nsp")); err != nil {
		t.Fatalf("file moved by a refused run: %v", err)
	}
	if undone, err := MoveLogUndone(u.log.Path); err != nil || undone {
		t.Fatalf("undone = %v, %v", undone, err)
	}
}
