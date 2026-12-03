package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTree creates files (slash-separated, relative to root) with the given
// sizes in bytes.
func writeTree(t *testing.T, root string, files map[string]int) {
	t.Helper()
	for name, size := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func sameTree(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s:\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestPreOrganizeLeavesHiddenFilesAloneAndUndoRestoresTheTree pre-organizes a
// folder with macOS AppleDouble files, a hidden folder and .DS_Store files,
// then undoes the run: the hidden files never move, and afterwards the tree
// is exactly what it was.
func TestPreOrganizeLeavesHiddenFilesAloneAndUndoRestoresTheTree(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())
	fixture.loadLibrary(t)
	writeTree(t, fixture.downloads, map[string]int{
		"._Brand New [0100000000030000][v0].nsz":            4096,
		".DS_Store":                                         6148,
		".hidden/Hidden Game [0100000000080000][v0].nsp":    9,
		".hidden/._Hidden Game [0100000000080000][v0].nsp":  4096,
		"Sub/Owned Update [0100000000010800][v65536].nsp":   9,
		"Sub/._Owned Update [0100000000010800][v65536].nsp": 4096,
		"Sub/._Ghost Game [0100000000090000][v0].nsp":       4096,
	})
	hidden := []string{}
	for _, name := range listTree(t, fixture.downloads) {
		if strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
			hidden = append(hidden, name)
		}
	}
	before := listTree(t, fixture.downloads)

	preview, err := fixture.app.PreviewPreOrganize(fixture.downloads)
	if err != nil {
		t.Fatal(err)
	}
	if preview.LooksLikeLibrary {
		t.Fatal("a download folder was taken for a library")
	}
	for _, group := range preview.Groups {
		for _, move := range group.Moves {
			for _, part := range strings.Split(move.From+"/"+move.To, "/") {
				if strings.HasPrefix(part, ".") {
					t.Fatalf("hidden name in planned move %q -> %q", move.From, move.To)
				}
			}
		}
	}
	result, err := fixture.app.PreOrganize(fixture.downloads, preview.Fingerprint, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != preview.MoveCount || result.Moved != 3 {
		t.Fatalf("moved %d, planned %d, want 3", result.Moved, preview.MoveCount)
	}
	after := listTree(t, fixture.downloads)
	for _, name := range hidden {
		if _, err := os.Lstat(filepath.Join(fixture.downloads, filepath.FromSlash(name))); err != nil {
			t.Fatalf("hidden file %s moved or deleted by pre-organize:\n%s", name, strings.Join(after, "\n"))
		}
	}

	logName := filepath.Base(result.LogPath)
	undo, err := fixture.app.PreviewUndo(logName)
	if err != nil {
		t.Fatal(err)
	}
	if undo.Counts != (UndoCounts{Ready: 3}) {
		t.Fatalf("undo counts = %#v", undo.Counts)
	}
	undone, err := fixture.app.RunUndo(logName, undo.Fingerprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Moved != 3 || len(undone.Skipped) != 0 {
		t.Fatalf("undo result = %#v", undone)
	}
	sameTree(t, "tree after undo", listTree(t, fixture.downloads), before)
}

// TestUndoRepairsAReplayedIncidentFromAVersion1Log rebuilds, with synthetic
// files, the state a pre-organize run of the old code left in a library: base
// games moved into new "Name - [ID]" folders, macOS ._ files renamed to
// real-looking names, a fake base game in a hidden ".Name - [ID]" folder, and
// Finder leftovers in the new folders. The undo of its version 1 log must
// bring back the tree from before the run.
func TestUndoRepairsAReplayedIncidentFromAVersion1Log(t *testing.T) {
	fixture := newCompareFixture(t)
	folder := filepath.Join(fixture.base, "other drive", "Library")
	in := func(name string) string { return filepath.Join(folder, filepath.FromSlash(name)) }
	writeTree(t, folder, map[string]int{
		"Razion EX [010032B013CE4000]/Razion EX [010032B013CE4000].nsp":                                            272,
		"Razion EX [010032B013CE4000]/Razion EX.nfo":                                                               3,
		"Razion EX [010032B013CE4000]/Updates/Razion_EX_eShop_NSW-FLY/Razion EX [010032B013CE4800] [v65536].nsp":   64,
		"Razion EX [010032B013CE4000]/Updates/Razion_EX_eShop_NSW-FLY/._Razion EX [010032B013CE4800] [v65536].nsp": 4096,
		"DRAGON QUEST TREASURES [0100E95004039000]/DRAGON QUEST TREASURES [0100E95004039000].nsp":                  500,
		"DRAGON QUEST TREASURES [0100E95004039000]/._DRAGON QUEST TREASURES [0100E95004039000].nsp":                4096,
		"Kept Game [0100000000AA0000]/Kept Game [0100000000AA0000].nsp":                                            7,
	})
	before := listTree(t, folder)

	// The incident's moves, in order.
	moves := [][2]string{
		{"Razion EX [010032B013CE4000]/Razion EX [010032B013CE4000].nsp",
			"Razion EX - [010032B013CE4000]/Razion EX [010032B013CE4000][v0].nsp"},
		{"Razion EX [010032B013CE4000]/Updates/Razion_EX_eShop_NSW-FLY/._Razion EX [010032B013CE4800] [v65536].nsp",
			"Razion EX - [010032B013CE4000]/Updates/Razion EX [010032B013CE4800][v65536].nsp"},
		{"DRAGON QUEST TREASURES [0100E95004039000]/._DRAGON QUEST TREASURES [0100E95004039000].nsp",
			".DRAGON QUEST TREASURES - [0100E95004039000]/DRAGON QUEST TREASURES [0100E95004039000][v0].nsp"},
	}
	logText := "# Switch Library Manager pre-organize\n# started\t2026-12-03T20:00:00+01:00\n# folder\t" + folder +
		"\n# plan\tsynthetic\n# planned moves\t3\n# columns\ttime\tcategory\tsource\tdestination\n"
	for _, move := range moves {
		if err := os.MkdirAll(filepath.Dir(in(move[1])), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(in(move[0]), in(move[1])); err != nil {
			t.Fatal(err)
		}
		logText += "2026-12-03T20:00:01+01:00\tnew_game\t" + in(move[0]) + "\t" + in(move[1]) + "\n"
	}
	logText += "# finished\t2026-12-03T20:00:02+01:00\tmoved 3 of 3\n"
	// Finder and macOS add their files to the new folders afterwards.
	writeTree(t, folder, map[string]int{
		"Razion EX - [010032B013CE4000]/.DS_Store":                              6148,
		"Razion EX - [010032B013CE4000]/._Razion EX [010032B013CE4000][v0].nsp": 4096,
		".DRAGON QUEST TREASURES - [0100E95004039000]/.DS_Store":                6148,
	})
	const name = "pre-organize-20261203-200000.log"
	if err := os.WriteFile(filepath.Join(fixture.base, name), []byte(logText), 0o600); err != nil {
		t.Fatal(err)
	}

	logs, err := fixture.app.ListMoveLogs()
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Name != name || logs[0].Moves != 3 || logs[0].State != "finished" || !logs[0].Undoable {
		t.Fatalf("logs = %#v", logs)
	}
	preview, err := fixture.app.PreviewUndo(name)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Counts != (UndoCounts{Ready: 3}) || preview.LibraryOverlap {
		t.Fatalf("preview = %#v", preview)
	}
	result, err := fixture.app.RunUndo(name, preview.Fingerprint, true)
	if err != nil {
		t.Fatal(err)
	}
	// Razion EX - [ID]/Updates, Razion EX - [ID] and .DRAGON QUEST ... - [ID].
	if result.Moved != 3 || len(result.Skipped) != 0 || result.RemovedFolders != 3 || result.LibraryChanged {
		t.Fatalf("result = %#v", result)
	}
	sameTree(t, "tree after undo", listTree(t, folder), before)
	for _, gone := range []string{"Razion EX - [010032B013CE4000]", ".DRAGON QUEST TREASURES - [0100E95004039000]"} {
		if _, err := os.Lstat(in(gone)); !os.IsNotExist(err) {
			t.Fatalf("%s still there: %v", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(fixture.base, name+".undone")); err != nil {
		t.Fatalf("no .undone marker: %v", err)
	}
	original, err := os.ReadFile(filepath.Join(fixture.base, name))
	if err != nil || string(original) != logText {
		t.Fatalf("the log was changed: %v", err)
	}
}
