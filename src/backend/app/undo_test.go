package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// preOrganizeDownloads runs a real pre-organize on the fixture's download
// folder and returns the log name.
func (f compareFixture) preOrganizeDownloads(t *testing.T) string {
	t.Helper()
	preview, err := f.app.PreviewPreOrganize(f.downloads)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.app.PreOrganize(f.downloads, preview.Fingerprint, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved == 0 {
		t.Fatal("pre-organize moved nothing")
	}
	return filepath.Base(result.LogPath)
}

func TestUndoListsPreviewsAndRestoresAPreOrganizeRun(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())
	fixture.loadLibrary(t)
	before := listTree(t, fixture.downloads)
	libraryBefore := listTree(t, fixture.library)

	logs, err := fixture.app.ListMoveLogs()
	if err != nil || len(logs) != 0 {
		t.Fatalf("logs before = %#v, %v", logs, err)
	}
	logName := fixture.preOrganizeDownloads(t)
	// Files that are not move logs are never listed.
	for _, name := range []string{"slm.log", "pre-organize-notes.txt", "pre-organize-1.log"} {
		if err := os.WriteFile(filepath.Join(fixture.base, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	logs, err = fixture.app.ListMoveLogs()
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Name != logName || logs[0].Kind != "pre-organize" || logs[0].Folder != fixture.downloads ||
		logs[0].Moves != 2 || logs[0].Planned != 2 || logs[0].State != "finished" || logs[0].Undone || !logs[0].Undoable || logs[0].Started == "" || logs[0].Error != "" {
		t.Fatalf("logs = %#v", logs)
	}

	preview, err := fixture.app.PreviewUndo(logName)
	if err != nil {
		t.Fatal(err)
	}
	if preview.LogName != logName || preview.Folder != fixture.downloads || preview.Counts != (UndoCounts{Ready: 2}) || preview.LibraryOverlap ||
		preview.Fingerprint == "" || len(preview.Groups) != 1 || preview.Groups[0].Class != "ready" || len(preview.Groups[0].Items) != 2 {
		t.Fatalf("preview = %#v", preview)
	}
	for _, item := range preview.Groups[0].Items {
		if filepath.IsAbs(item.From) || filepath.IsAbs(item.To) || item.Line == 0 {
			t.Fatalf("item = %#v", item)
		}
	}
	if got := listTree(t, fixture.downloads); strings.Join(got, "|") == strings.Join(before, "|") {
		t.Fatal("pre-organize changed nothing")
	}

	if _, err := fixture.app.RunUndo(logName, "stale", false); err == nil || !strings.Contains(err.Error(), "changed since the preview") {
		t.Fatalf("stale err = %v", err)
	}
	result, err := fixture.app.RunUndo(logName, preview.Fingerprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 2 || len(result.Skipped) != 0 || !strings.HasPrefix(result.UndoLogName, "undo-") || result.LibraryChanged || result.RemovedFolders != 2 {
		t.Fatalf("result = %#v", result)
	}
	if got := listTree(t, fixture.downloads); strings.Join(got, "|") != strings.Join(before, "|") {
		t.Fatalf("tree after undo = %v, want %v", got, before)
	}
	if got := listTree(t, fixture.library); strings.Join(got, "|") != strings.Join(libraryBefore, "|") {
		t.Fatalf("library changed: %v", got)
	}

	logs, err = fixture.app.ListMoveLogs()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]MoveLogInfo{}
	for _, info := range logs {
		kinds[info.Kind] = info
	}
	if len(logs) != 2 || !kinds["pre-organize"].Undone || kinds["pre-organize"].Undoable || kinds["undo"].Name != result.UndoLogName || kinds["undo"].Undoable || kinds["undo"].Moves != 2 {
		t.Fatalf("logs after = %#v", logs)
	}
	if _, err := fixture.app.PreviewUndo(logName); err == nil || !strings.Contains(err.Error(), "already undone") {
		t.Fatalf("second preview err = %v", err)
	}
	if _, err := fixture.app.RunUndo(logName, preview.Fingerprint, false); err == nil || !strings.Contains(err.Error(), "already undone") {
		t.Fatalf("second run err = %v", err)
	}
	if _, err := fixture.app.PreviewUndo(result.UndoLogName); err == nil || !strings.Contains(err.Error(), "undoing an undo is not supported") {
		t.Fatalf("undo of undo err = %v", err)
	}
	if fixture.app.state.mu.TryLock() {
		fixture.app.state.mu.Unlock()
	} else {
		t.Fatal("undo left the state mutex locked")
	}
}

func TestUndoAcceptsOnlyPlainMoveLogNames(t *testing.T) {
	fixture := newCompareFixture(t)
	outside := filepath.Join(fixture.base, "..", "pre-organize-20261203-101500.log")
	for _, name := range []string{
		"", "slm.log", "settings.json", "../pre-organize-20261203-101500.log", outside,
		"sub/pre-organize-20261203-101500.log", `sub\pre-organize-20261203-101500.log`, "pre-organize-20261203-101500.log.undone",
		"pre-organize-2026-12-03.log", "pre-organize-20261203-101500.log ",
	} {
		if _, err := fixture.app.PreviewUndo(name); err == nil || !strings.Contains(err.Error(), "is not a move log name") {
			t.Fatalf("%q: err = %v", name, err)
		}
		if _, err := fixture.app.RunUndo(name, "", false); err == nil {
			t.Fatalf("%q: run accepted", name)
		}
	}
	if _, err := fixture.app.PreviewUndo("pre-organize-20261203-101500.log"); err == nil || !strings.Contains(err.Error(), "open move log") {
		t.Fatalf("missing log err = %v", err)
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "elsewhere.log")
		if err := os.WriteFile(target, []byte("# Switch Library Manager pre-organize\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(fixture.base, "pre-organize-20261203-101501.log")); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.app.PreviewUndo("pre-organize-20261203-101501.log"); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("symlink err = %v", err)
		}
		logs, err := fixture.app.ListMoveLogs()
		if err != nil || len(logs) != 0 {
			t.Fatalf("symlinked log listed: %#v, %v", logs, err)
		}
	}
	// An unreadable log is listed with its error and cannot be undone.
	if err := os.WriteFile(filepath.Join(fixture.base, "pre-organize-20261203-101502.log"), []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logs, err := fixture.app.ListMoveLogs()
	if err != nil || len(logs) != 1 || logs[0].Error == "" || logs[0].Undoable {
		t.Fatalf("broken log = %#v, %v", logs, err)
	}
}

func TestUndoInsideTheLibraryClearsTheSnapshotAndFlagsARescan(t *testing.T) {
	fixture := newCompareFixture(t)
	// A log that moved a library file, as in a pre-organize run on the library.
	original := filepath.Join(fixture.library, "Owned Game [0100000000010000][v0].nsp")
	moved := filepath.Join(fixture.library, "Owned Game - [0100000000010000]", "Owned Game [0100000000010000][v0].nsp")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	logText := "# Switch Library Manager pre-organize\n# started\t2026-12-03T10:15:00Z\n# folder\t" + fixture.library +
		"\n# plan\tabc\n# planned moves\t1\n# columns\ttime\tcategory\tsource\tdestination\n2026-12-03T10:15:01Z\tnew_game\t" +
		original + "\t" + moved + "\n# finished\t2026-12-03T10:15:01Z\tmoved 1 of 1\n"
	// The saved library snapshot holds the moved path.
	fixture.loadLibrary(t)
	library := fixture.app.state.localDB
	const name = "pre-organize-20261203-101500.log"
	if err := os.WriteFile(filepath.Join(fixture.base, name), []byte(logText), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := fixture.app.PreviewUndo(name)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.LibraryOverlap || preview.Counts != (UndoCounts{Ready: 1}) {
		t.Fatalf("preview = %#v", preview)
	}
	result, err := fixture.app.RunUndo(name, preview.Fingerprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if !result.LibraryChanged || result.Moved != 1 || result.RemovedFolders != 1 {
		t.Fatalf("result = %#v", result)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("file not back: %v", err)
	}
	// The loaded library is left as it is until the user rescans.
	if fixture.app.state.localDB != library {
		t.Fatal("undo replaced the loaded library")
	}
	// The snapshot was cleared, so reading the library scans it again and
	// finds the file back in place instead of the stale moved path.
	reloaded, err := fixture.app.UpdateLocalLibrary(false)
	if err != nil {
		t.Fatal(err)
	}
	found := ""
	for _, row := range reloaded.LibraryData {
		if row.TitleId == "0100000000010000" {
			found = row.Path
		}
	}
	if found != original {
		t.Fatalf("library path after undo = %q, want %q", found, original)
	}
}
