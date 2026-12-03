package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/process"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// usePreOrganizeSettings stores the owner's library layout for the fixture.
func (f compareFixture) usePreOrganizeSettings(t *testing.T, organization settings.OrganizationSettings) {
	t.Helper()
	stored, err := settings.ReadSettings(f.base)
	if err != nil {
		t.Fatal(err)
	}
	updated := *stored
	updated.Organization = organization
	if err := settings.SaveSettingsWithError(&updated, f.base); err != nil {
		t.Fatal(err)
	}
}

func preOrganizeLayout() settings.OrganizationSettings {
	return settings.OrganizationSettings{
		CreateFolderPerGame: true,
		FolderNameTemplate:  "{TITLE_NAME} [{TITLE_ID}]",
		RenameFiles:         true,
		FileNameTemplate:    "{TITLE_NAME} ({DLC_NAME}) [{TITLE_ID}][v{VERSION}]",
		UpdatesFolder:       "Updates",
		DlcFolder:           "Updates",
	}
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	files := []string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			relative, _ := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestPreOrganizePreviewsThenMovesOnlyInsideTheCompareFolder(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())
	fixture.loadLibrary(t)
	library := fixture.app.state.localDB
	libraryBefore := listTree(t, fixture.library)
	downloadsBefore := listTree(t, fixture.downloads)

	preview, err := fixture.app.PreviewPreOrganize(fixture.downloads + string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	if preview.Folder != fixture.downloads || preview.MoveCount != 2 || preview.Fingerprint == "" || len(preview.Conflicts) != 0 {
		t.Fatalf("preview = %#v", preview)
	}
	if len(preview.Groups) != 1 || preview.Groups[0].Category != "new_game" || preview.Groups[0].Folder != "" {
		t.Fatalf("groups = %#v", preview.Groups)
	}
	moves := map[string]string{}
	for _, move := range preview.Groups[0].Moves {
		moves[move.From] = filepath.ToSlash(move.To)
	}
	wantMoves := map[string]string{
		"Partial Base [0100000000020000][v0].nsp": "Partial Base [0100000000020000]/Partial Base [0100000000020000][v0].nsp",
		"Brand New [0100000000030000][v0].nsz":    "Custom New Name [0100000000030000]/Custom New Name [0100000000030000][v0].nsz",
	}
	if len(moves) != len(wantMoves) {
		t.Fatalf("moves = %#v", moves)
	}
	for from, to := range wantMoves {
		if moves[from] != to {
			t.Fatalf("move of %q = %q, want %q (all: %#v)", from, moves[from], to, moves)
		}
	}
	if preview.Untouched != (PreOrganizeUntouched{InLibrary: 1, NoBaseGame: 1, Unrecognized: 1}) {
		t.Fatalf("untouched = %#v", preview.Untouched)
	}
	if got := listTree(t, fixture.downloads); strings.Join(got, "|") != strings.Join(downloadsBefore, "|") {
		t.Fatalf("preview changed files: %v", got)
	}

	if _, err := fixture.app.PreOrganize(fixture.downloads, "stale", false, false); err == nil || !strings.Contains(err.Error(), "changed since the preview") {
		t.Fatalf("stale fingerprint err = %v", err)
	}
	if got := listTree(t, fixture.downloads); strings.Join(got, "|") != strings.Join(downloadsBefore, "|") {
		t.Fatalf("refused run changed files: %v", got)
	}

	result, err := fixture.app.PreOrganize(fixture.downloads, preview.Fingerprint, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 2 || filepath.Dir(result.LogPath) != fixture.base || !strings.HasPrefix(filepath.Base(result.LogPath), "pre-organize-") {
		t.Fatalf("result = moved %d, log %q", result.Moved, result.LogPath)
	}
	if content, err := os.ReadFile(result.LogPath); err != nil || strings.Count(string(content), "\tnew_game\t") != 2 {
		t.Fatalf("log = %q, %v", content, err)
	}
	for from, to := range wantMoves {
		if _, err := os.Stat(filepath.Join(fixture.downloads, from)); !os.IsNotExist(err) {
			t.Fatalf("%q still there: %v", from, err)
		}
		if _, err := os.Stat(filepath.Join(fixture.downloads, filepath.FromSlash(to))); err != nil {
			t.Fatalf("%q missing: %v", to, err)
		}
	}
	// Untouched files stay; the library is not changed.
	for _, kept := range []string{"Owned Copy [0100000000010000][v0].xci", "Some DLC [0100000000041001][v0].nsp", "notes.txt"} {
		if _, err := os.Stat(filepath.Join(fixture.downloads, kept)); err != nil {
			t.Fatalf("untouched %q moved: %v", kept, err)
		}
	}
	if got := listTree(t, fixture.library); strings.Join(got, "|") != strings.Join(libraryBefore, "|") {
		t.Fatalf("library files changed: %v", got)
	}
	if fixture.app.state.localDB != library || library.TitlesMap["0100000000030"] != nil {
		t.Fatal("pre-organize changed the loaded library")
	}

	// The refreshed comparison sees the moved files.
	if result.Comparison.Folder != fixture.downloads || result.Comparison.Summary.BaseGames != 3 || result.Comparison.Summary.New != 2 {
		t.Fatalf("comparison = %#v", result.Comparison.Summary)
	}
	for _, row := range result.Comparison.Rows {
		if row.TitleId == "0100000000030000" && row.Path != filepath.Join(fixture.downloads, filepath.FromSlash(wantMoves["Brand New [0100000000030000][v0].nsz"])) {
			t.Fatalf("comparison path = %q", row.Path)
		}
	}

	again, err := fixture.app.PreviewPreOrganize(fixture.downloads)
	if err != nil {
		t.Fatal(err)
	}
	if again.MoveCount != 0 || len(again.Groups) != 0 {
		t.Fatalf("second preview = %#v", again)
	}
	if fixture.app.state.mu.TryLock() {
		fixture.app.state.mu.Unlock()
	} else {
		t.Fatal("PreOrganize left the state mutex locked")
	}
}

func TestPreOrganizeRefusesUnsafeOrChangedFolders(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())

	if _, err := fixture.app.PreviewPreOrganize(fixture.downloads); err != errCompareLibraryNotLoaded {
		t.Fatalf("unloaded library err = %v", err)
	}
	fixture.loadLibrary(t)

	for name, folder := range map[string]string{"library": fixture.library, "parent of library": fixture.base} {
		if _, err := fixture.app.PreviewPreOrganize(folder); err == nil || !strings.Contains(err.Error(), "overlaps the library folder") {
			t.Fatalf("%s: err = %v", name, err)
		}
		if _, err := fixture.app.PreOrganize(folder, "", false, false); err == nil || !strings.Contains(err.Error(), "overlaps the library folder") {
			t.Fatalf("%s: run err = %v", name, err)
		}
	}

	// A file added after the preview changes the plan.
	preview, err := fixture.app.PreviewPreOrganize(fixture.downloads)
	if err != nil {
		t.Fatal(err)
	}
	added := filepath.Join(fixture.downloads, "Late Arrival [0100000000060000][v0].nsp")
	if err := os.WriteFile(added, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.app.PreOrganize(fixture.downloads, preview.Fingerprint, false, false); err == nil || !strings.Contains(err.Error(), "changed since the preview") {
		t.Fatalf("changed folder err = %v", err)
	}
	if _, err := os.Stat(added); err != nil {
		t.Fatalf("file moved after refusal: %v", err)
	}
	logs, _ := filepath.Glob(filepath.Join(fixture.base, "pre-organize-*.log"))
	if len(logs) != 0 {
		t.Fatalf("logs written for refused runs: %v", logs)
	}

	disabled := preOrganizeLayout()
	disabled.CreateFolderPerGame, disabled.RenameFiles = false, false
	fixture.usePreOrganizeSettings(t, disabled)
	if _, err := fixture.app.PreviewPreOrganize(fixture.downloads); err == nil || !strings.Contains(err.Error(), "neither rename files nor create a folder") {
		t.Fatalf("disabled err = %v", err)
	}
}

func TestPreOrganizePreviewGroupsMovesAndShowsConflicts(t *testing.T) {
	folder := filepath.Join(string(filepath.Separator), "synthetic", "downloads")
	in := func(parts ...string) string { return filepath.Join(append([]string{folder}, parts...)...) }
	move := func(category process.PreOrganizeCategory, from, to string) process.PreOrganizeMove {
		return process.PreOrganizeMove{OrganizationMove: process.OrganizationMove{Source: in(from), Destination: in(to)}, Category: category}
	}
	plan := scannedPreOrganizePlan{PreOrganizePlan: process.PreOrganizePlan{
		Root: folder,
		Moves: []process.PreOrganizeMove{
			move(process.PreOrganizeNewGame, "a.nsp", "A/a.nsp"),
			move(process.PreOrganizeNewGame, "b.nsp", "B/b.nsp"),
			move(process.PreOrganizeNoBase, "c.nsp", "_No base game/C/c.nsp"),
		},
		Conflicts:   []process.OrganizationConflict{{Source: in("d.nsp"), Destination: in("A", "a.nsp"), OtherSource: in("a.nsp"), Reason: "same destination"}},
		Untouched:   process.PreOrganizeUntouched{Duplicates: 1, OldUpdates: 2, SplitContent: 3},
		Fingerprint: "abc",
	}}
	preview := preOrganizePreview(folder, plan)
	if preview.MoveCount != 3 || preview.Fingerprint != "abc" || len(preview.Groups) != 2 {
		t.Fatalf("preview = %#v", preview)
	}
	if preview.Groups[0].Category != "new_game" || len(preview.Groups[0].Moves) != 2 ||
		preview.Groups[1].Category != "no_base" || preview.Groups[1].Folder != process.PreOrganizeNoBaseGameFolder ||
		preview.Groups[1].Moves[0] != (PreOrganizeMoveEntry{From: "c.nsp", To: filepath.Join("_No base game", "C", "c.nsp")}) {
		t.Fatalf("groups = %#v", preview.Groups)
	}
	if preview.Conflicts[0] != (PreOrganizeConflict{Source: "d.nsp", Destination: filepath.Join("A", "a.nsp"), OtherSource: "a.nsp", Reason: "same destination"}) {
		t.Fatalf("conflicts = %#v", preview.Conflicts)
	}
	if preview.Untouched != (PreOrganizeUntouched{Duplicates: 1, OldUpdates: 2, SplitContent: 3}) {
		t.Fatalf("untouched = %#v", preview.Untouched)
	}
}

func TestRelativeToFolderKeepsOutsidePaths(t *testing.T) {
	folder := filepath.Join(string(filepath.Separator), "synthetic", "downloads")
	if got := relativeToFolder(folder, filepath.Join(folder, "a", "b.nsp")); got != filepath.Join("a", "b.nsp") {
		t.Fatalf("inside = %q", got)
	}
	outside := filepath.Join(string(filepath.Separator), "synthetic", "downloads-other", "c.nsp")
	if got := relativeToFolder(folder, outside); got != outside {
		t.Fatalf("outside = %q", got)
	}
	if got := relativeToFolder(folder, ""); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func TestPreOrganizeAsksBeforeTouchingAFolderThatLooksLikeALibrary(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())
	fixture.loadLibrary(t)

	// A second, already organized copy of a library: every game in its own
	// "Name - [ID]" folder, as the owner's folder template made them.
	copyFolder := filepath.Join(fixture.base, "other-drive")
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("01000000001%02d000", i)
		folder := filepath.Join(copyFolder, fmt.Sprintf("Game %d - [%s]", i, id))
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("Game %d [%s][v0].nsp", i, id)), []byte("synthetic"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := listTree(t, copyFolder)

	preview, err := fixture.app.PreviewPreOrganize(copyFolder)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.LooksLikeLibrary || preview.GamesInFolders != 10 || preview.BaseGames != 10 || preview.LibraryFolder != fixture.library {
		t.Fatalf("preview = looks %v, %d of %d, library %q", preview.LooksLikeLibrary, preview.GamesInFolders, preview.BaseGames, preview.LibraryFolder)
	}
	if _, err := fixture.app.PreOrganize(copyFolder, preview.Fingerprint, true, false); err == nil || !strings.Contains(err.Error(), "looks like an organized library (10 of 10 games") {
		t.Fatalf("unconfirmed err = %v", err)
	}
	if got := listTree(t, copyFolder); strings.Join(got, "|") != strings.Join(before, "|") {
		t.Fatalf("refused run changed the folder:\n%v\nwant\n%v", got, before)
	}
	if logs, _ := filepath.Glob(filepath.Join(fixture.base, "pre-organize-*.log")); len(logs) != 0 {
		t.Fatalf("logs written for a refused run: %v", logs)
	}

	result, err := fixture.app.PreOrganize(copyFolder, preview.Fingerprint, true, true)
	if err != nil {
		t.Fatalf("confirmed run: %v", err)
	}
	if result.Moved != preview.MoveCount || result.Moved == 0 {
		t.Fatalf("confirmed run moved %d, preview planned %d", result.Moved, preview.MoveCount)
	}

	// The small fixture folder is not mistaken for a library.
	small, err := fixture.app.PreviewPreOrganize(fixture.downloads)
	if err != nil {
		t.Fatal(err)
	}
	if small.LooksLikeLibrary || small.BaseGames != 3 || small.GamesInFolders != 0 {
		t.Fatalf("small folder = looks %v, %d of %d", small.LooksLikeLibrary, small.GamesInFolders, small.BaseGames)
	}
}

func TestPreOrganizeRefusesWithoutALibraryFolder(t *testing.T) {
	fixture := newCompareFixture(t)
	fixture.usePreOrganizeSettings(t, preOrganizeLayout())
	fixture.loadLibrary(t)
	stored, err := settings.ReadSettings(fixture.base)
	if err != nil {
		t.Fatal(err)
	}
	updated := *stored
	updated.Paths.LibraryFolder = "  "
	if err := settings.SaveSettingsWithError(&updated, fixture.base); err != nil {
		t.Fatal(err)
	}
	before := listTree(t, fixture.downloads)
	if _, err := fixture.app.PreviewPreOrganize(fixture.downloads); err == nil || !strings.Contains(err.Error(), "no library folder is set") {
		t.Fatalf("preview err = %v", err)
	}
	if _, err := fixture.app.PreOrganize(fixture.downloads, "", false, true); err == nil || !strings.Contains(err.Error(), "no library folder is set") {
		t.Fatalf("run err = %v", err)
	}
	if got := listTree(t, fixture.downloads); strings.Join(got, "|") != strings.Join(before, "|") {
		t.Fatalf("refused run changed the folder")
	}
}
