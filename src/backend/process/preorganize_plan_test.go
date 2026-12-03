package process

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/settings"
	"github.com/trembon/switch-library-manager/backend/switchfs"
)

// The owner's target library layout (see docs/plans/compare-folder-v2-pre-organize.md).
func preOrganizeOptions() settings.OrganizeOptions {
	return settings.OrganizeOptions{
		CreateFolderPerGame: true,
		FolderNameTemplate:  "{TITLE_NAME} [{TITLE_ID}]",
		RenameFiles:         true,
		FileNameTemplate:    "{TITLE_NAME} ({DLC_NAME}) [{TITLE_ID}][v{VERSION}]",
		UpdatesFolder:       "Updates",
		DlcFolder:           "Updates",
		// Library-only actions that pre-organize must ignore.
		MoveScanFilesToLibrary: true,
		DeleteOldUpdateFiles:   true,
		DeleteEmptyFolders:     true,
	}
}

type preOrganizeFixture struct {
	t       *testing.T
	root    string
	library string
	scanned *db.LocalSwitchFilesDB
	owned   *db.LocalSwitchFilesDB
	titles  *db.SwitchTitlesDB
}

func newPreOrganizeFixture(t *testing.T) *preOrganizeFixture {
	t.Helper()
	base := t.TempDir()
	f := &preOrganizeFixture{
		t:       t,
		root:    filepath.Join(base, "downloads"),
		library: filepath.Join(base, "library"),
		scanned: &db.LocalSwitchFilesDB{TitlesMap: map[string]*db.SwitchGameFiles{}, Skipped: map[db.ExtendedFileInfo]db.SkippedFile{}},
		owned:   &db.LocalSwitchFilesDB{TitlesMap: map[string]*db.SwitchGameFiles{}, Skipped: map[db.ExtendedFileInfo]db.SkippedFile{}},
		titles:  &db.SwitchTitlesDB{TitlesMap: map[string]*db.SwitchTitle{}},
	}
	for _, folder := range []string{f.root, f.library} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// file writes a synthetic file below the compare folder and returns its info.
func (f *preOrganizeFixture) file(relative string) db.ExtendedFileInfo {
	f.t.Helper()
	path := filepath.Join(f.root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return db.ExtendedFileInfo{FileName: filepath.Base(path), BaseFolder: filepath.Dir(path), Size: int64(len("synthetic"))}
}

func (f *preOrganizeFixture) game(prefix, name string) *db.SwitchGameFiles {
	if f.scanned.TitlesMap[prefix] == nil {
		f.scanned.TitlesMap[prefix] = &db.SwitchGameFiles{Updates: map[int]db.SwitchFileInfo{}, Dlc: map[string]db.SwitchFileInfo{}}
		f.titles.TitlesMap[prefix] = &db.SwitchTitle{Attributes: db.TitleAttributes{Id: prefix + "000", Name: name}}
	}
	return f.scanned.TitlesMap[prefix]
}

func record(file db.ExtendedFileInfo, titleID string, version int) db.SwitchFileInfo {
	return db.SwitchFileInfo{ExtendedInfo: file, Metadata: &switchfs.ContentMetaAttributes{TitleId: titleID, Version: version}}
}

func (f *preOrganizeFixture) base(prefix, name, relative string) db.ExtendedFileInfo {
	file := f.file(relative)
	game := f.game(prefix, name)
	game.File = record(file, prefix+"000", 0)
	game.BaseExist = true
	return file
}

func (f *preOrganizeFixture) update(prefix, name, relative string, version int) db.ExtendedFileInfo {
	file := f.file(relative)
	game := f.game(prefix, name)
	game.Updates[version] = record(file, prefix+"800", version)
	if version > game.LatestUpdate {
		game.LatestUpdate = version
	}
	return file
}

func (f *preOrganizeFixture) dlc(prefix, name, id, relative string) db.ExtendedFileInfo {
	file := f.file(relative)
	f.game(prefix, name).Dlc[id] = record(file, id, 0)
	return file
}

func (f *preOrganizeFixture) own(prefix string) {
	f.owned.TitlesMap[prefix] = &db.SwitchGameFiles{
		BaseExist: true,
		File:      record(db.ExtendedFileInfo{FileName: "owned.nsp", BaseFolder: f.library}, prefix+"000", 0),
		Updates:   map[int]db.SwitchFileInfo{}, Dlc: map[string]db.SwitchFileInfo{},
	}
}

func (f *preOrganizeFixture) build(options settings.OrganizeOptions) (PreOrganizePlan, error) {
	return BuildPreOrganizePlan(f.root, []string{f.library}, f.scanned, f.owned, f.titles, options, map[string]string{})
}

func (f *preOrganizeFixture) mustBuild(options settings.OrganizeOptions) PreOrganizePlan {
	f.t.Helper()
	plan, err := f.build(options)
	if err != nil {
		f.t.Fatal(err)
	}
	f.assertInside(plan)
	return plan
}

// assertInside checks the safety invariant for every move.
func (f *preOrganizeFixture) assertInside(plan PreOrganizePlan) {
	f.t.Helper()
	for _, move := range plan.Moves {
		for _, path := range []string{move.Source, move.Destination} {
			inside, err := organizationPathWithin(f.root, path)
			if err != nil || !inside {
				f.t.Fatalf("%q is outside the compare folder (err %v)", path, err)
			}
		}
	}
}

// moves maps relative source to relative destination with its category.
func (f *preOrganizeFixture) moves(plan PreOrganizePlan) map[string]string {
	f.t.Helper()
	result := map[string]string{}
	for _, move := range plan.Moves {
		source, _ := filepath.Rel(f.root, move.Source)
		destination, _ := filepath.Rel(f.root, move.Destination)
		result[filepath.ToSlash(source)] = string(move.Category) + " " + filepath.ToSlash(destination)
	}
	return result
}

func assertMoves(t *testing.T, got, want map[string]string) {
	t.Helper()
	keys := map[string]struct{}{}
	for key := range got {
		keys[key] = struct{}{}
	}
	for key := range want {
		keys[key] = struct{}{}
	}
	sorted := make([]string, 0, len(keys))
	for key := range keys {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	for _, key := range sorted {
		if got[key] != want[key] {
			t.Errorf("%s:\n  got  %q\n  want %q", key, got[key], want[key])
		}
	}
}

func TestPreOrganizePlanClassifiesNewGamesUpdatesOnlyAndNoBase(t *testing.T) {
	f := newPreOrganizeFixture(t)
	// A: new game with its update and DLC, in an old-style nested folder.
	f.base("0100000000010", "New Game", "old/sub/new.nsp")
	f.update("0100000000010", "New Game", "new-update.nsp", 65536)
	f.dlc("0100000000010", "New Game", "0100000000011001", "new-dlc.nsp")
	// B: game in the folder and in the library, with an update.
	ownedBase := f.base("0100000000020", "Owned Game", "owned.nsp")
	f.update("0100000000020", "Owned Game", "owned-update.nsp", 131072)
	f.own("0100000000020")
	// C: update only, for a game the library has.
	f.update("0100000000030", "Library Game", "library-update.nsp", 65536)
	f.own("0100000000030")
	// D: DLC only, no base anywhere.
	orphan := f.dlc("0100000000040", "Orphan Game", "0100000000041001", "orphan-dlc.nsp")

	plan := f.mustBuild(preOrganizeOptions())
	assertMoves(t, f.moves(plan), map[string]string{
		"old/sub/new.nsp":    "new_game New Game [0100000000010000]/New Game [0100000000010000][v0].nsp",
		"new-update.nsp":     "new_game New Game [0100000000010000]/Updates/New Game [0100000000010800][v65536].nsp",
		"new-dlc.nsp":        "new_game New Game [0100000000010000]/Updates/New Game [0100000000011001][v0].nsp",
		"owned-update.nsp":   "updates_only _Updates only/Owned Game [0100000000020000]/Updates/Owned Game [0100000000020800][v131072].nsp",
		"library-update.nsp": "updates_only _Updates only/Library Game [0100000000030000]/Updates/Library Game [0100000000030800][v65536].nsp",
	})
	if len(plan.Conflicts) != 0 {
		t.Fatalf("conflicts: %#v", plan.Conflicts)
	}
	if plan.Untouched != (PreOrganizeUntouched{InLibrary: 1, NoBaseGame: 1}) {
		t.Fatalf("untouched = %#v", plan.Untouched)
	}
	if plan.Moves[0].Category != PreOrganizeNewGame || plan.Moves[len(plan.Moves)-1].Category != PreOrganizeUpdatesOnly {
		t.Fatalf("moves are not grouped by category: %#v", plan.Moves)
	}
	for _, move := range plan.Moves {
		if move.Source == preOrganizeFileKey(ownedBase) || move.Source == preOrganizeFileKey(orphan) {
			t.Fatalf("planned an untouched file: %#v", move)
		}
	}

	// With process_when_missing_base_game on, the orphan DLC is organized too.
	options := preOrganizeOptions()
	options.ProcessWhenMissingBaseGame = true
	plan = f.mustBuild(options)
	if got := f.moves(plan)["orphan-dlc.nsp"]; got != "no_base _No base game/Orphan Game [0100000000040000]/Updates/Orphan Game [0100000000041001][v0].nsp" {
		t.Fatalf("orphan DLC move = %q", got)
	}
	if plan.Untouched.NoBaseGame != 0 {
		t.Fatalf("untouched = %#v", plan.Untouched)
	}
}

func TestPreOrganizePlanKeepsMultiContentFilesWithTheirBase(t *testing.T) {
	f := newPreOrganizeFixture(t)
	// A new game whose base and update share one file: moved once, as the base.
	bundle := f.base("0100000000010", "New Game", "bundle.nsp")
	game := f.game("0100000000010", "New Game")
	game.Updates[65536] = record(bundle, "0100000000010800", 65536)
	game.MultiContent = true
	// An owned game whose base and update share one file: nothing moves.
	ownedBundle := f.base("0100000000020", "Owned Game", "owned-bundle.nsp")
	owned := f.game("0100000000020", "Owned Game")
	owned.Updates[65536] = record(ownedBundle, "0100000000020800", 65536)
	owned.Dlc["0100000000021001"] = record(ownedBundle, "0100000000021001", 0)
	owned.MultiContent = true
	f.own("0100000000020")

	plan := f.mustBuild(preOrganizeOptions())
	assertMoves(t, f.moves(plan), map[string]string{
		"bundle.nsp": "new_game New Game [0100000000010000]/New Game [0100000000010000][v65536].nsp",
	})
	if plan.Untouched.InLibrary != 1 {
		t.Fatalf("untouched = %#v", plan.Untouched)
	}
}

func TestPreOrganizePlanLeavesDuplicatesOldUpdatesAndUnrecognizedFiles(t *testing.T) {
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	f.update("0100000000010", "New Game", "update-v2.nsp", 131072)
	old := f.update("0100000000010", "New Game", "update-v1.nsp", 65536)
	duplicate := f.file("new copy.nsp")
	unsupported := f.file("readme.txt")
	// A malformed file still classified from its name is organized, not counted.
	malformed := f.base("0100000000050", "Read By Name", "name-only.nsp")
	f.scanned.Skipped[old] = db.SkippedFile{ReasonCode: db.REASON_OLD_UPDATE}
	f.scanned.Skipped[duplicate] = db.SkippedFile{ReasonCode: db.REASON_DUPLICATE}
	f.scanned.Skipped[unsupported] = db.SkippedFile{ReasonCode: db.REASON_UNSUPPORTED_TYPE}
	f.scanned.Skipped[malformed] = db.SkippedFile{ReasonCode: db.REASON_MALFORMED_FILE}

	plan := f.mustBuild(preOrganizeOptions())
	got := f.moves(plan)
	for _, untouched := range []string{"update-v1.nsp", "new copy.nsp", "readme.txt"} {
		if move, ok := got[untouched]; ok {
			t.Fatalf("%s was planned: %s", untouched, move)
		}
	}
	if _, ok := got["name-only.nsp"]; !ok {
		t.Fatalf("file classified by name was not planned: %#v", got)
	}
	if plan.Untouched != (PreOrganizeUntouched{Duplicates: 1, OldUpdates: 1, Unrecognized: 1}) {
		t.Fatalf("untouched = %#v", plan.Untouched)
	}
}

func TestPreOrganizePlanMovesSplitBasesWholeAndLeavesSplitContent(t *testing.T) {
	f := newPreOrganizeFixture(t)
	first := f.file("Split Game [0100000000010000][v0].nsp.00")
	f.file("Split Game [0100000000010000][v0].nsp.01")
	game := f.game("0100000000010", "Split Game")
	game.File = record(first, "0100000000010000", 0)
	game.BaseExist = true
	game.IsSplit = true
	// A split update of an owned game is left alone: Organize moves only part 00.
	f.update("0100000000020", "Owned Game", "Owned Update.nsp.00", 65536)
	f.file("Owned Update.nsp.01")
	f.own("0100000000020")

	plan := f.mustBuild(preOrganizeOptions())
	assertMoves(t, f.moves(plan), map[string]string{
		"Split Game [0100000000010000][v0].nsp.00": "new_game Split Game [0100000000010000]/Split Game [0100000000010000][v0].nsp.00",
		"Split Game [0100000000010000][v0].nsp.01": "new_game Split Game [0100000000010000]/Split Game [0100000000010000][v0].nsp.01",
	})
	if plan.Untouched.SplitContent != 1 {
		t.Fatalf("untouched = %#v", plan.Untouched)
	}
}

func TestPreOrganizePlanReportsConflicts(t *testing.T) {
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	// The destination already exists.
	f.file("New Game [0100000000010000]/New Game [0100000000010000][v0].nsp")
	// One file holds an update of an owned game and DLC of a new game.
	f.base("0100000000030", "Other New", "other.nsp")
	shared := f.update("0100000000020", "Owned Game", "shared.nsp", 65536)
	f.own("0100000000020")
	f.game("0100000000030", "Other New").Dlc["0100000000031001"] = record(shared, "0100000000031001", 0)

	plan := f.mustBuild(preOrganizeOptions())
	reasons := []string{}
	for _, conflict := range plan.Conflicts {
		reasons = append(reasons, conflict.Reason)
	}
	joined := strings.Join(reasons, "|")
	if !strings.Contains(joined, "destination already exists") || !strings.Contains(joined, "planned both as new_game and as updates_only") {
		t.Fatalf("conflicts = %#v", plan.Conflicts)
	}
	// The existing executor refuses any plan with conflicts before moving.
	var conflicts *OrganizationConflictsError
	if err := ExecuteOrganizationPlan(plan.OrganizationPlan(), nil, f.root, settings.OrganizeOptions{}, nil); !errors.As(err, &conflicts) {
		t.Fatalf("executor accepted a plan with conflicts: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "new.nsp")); err != nil {
		t.Fatalf("a file moved despite the conflicts: %v", err)
	}
}

func TestPreOrganizePlanRefusesUnsafeOrEmptySetups(t *testing.T) {
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")

	absolute := preOrganizeOptions()
	absolute.UpdatesFolder = filepath.Join(f.library, "Updates")
	absoluteDLC := preOrganizeOptions()
	absoluteDLC.DlcFolder = filepath.Join(f.library, "DLC")
	escaping := preOrganizeOptions()
	escaping.UpdatesFolder = filepath.Join("..", "..", "elsewhere")
	invalid := preOrganizeOptions()
	invalid.FolderNameTemplate = "{VERSION}"
	disabled := preOrganizeOptions()
	disabled.RenameFiles = false
	disabled.CreateFolderPerGame = false

	for name, options := range map[string]settings.OrganizeOptions{
		"absolute updates folder": absolute, "absolute DLC folder": absoluteDLC,
		"invalid templates": invalid, "disabled": disabled,
	} {
		if _, err := f.build(options); err == nil {
			t.Fatalf("%s: plan accepted", name)
		}
	}
	if _, err := f.build(disabled); !errors.Is(err, ErrPreOrganizeDisabled) {
		t.Fatalf("disabled options: %v", err)
	}
	// A relative folder that escapes the root is rejected by the Organize checks.
	f.update("0100000000010", "New Game", "update.nsp", 65536)
	if _, err := f.build(escaping); err == nil {
		t.Fatal("escaping updates folder accepted")
	}

	for name, call := range map[string]func() error{
		"relative root": func() error {
			_, err := BuildPreOrganizePlan("downloads", nil, f.scanned, f.owned, f.titles, preOrganizeOptions(), nil)
			return err
		},
		"not scanned": func() error {
			_, err := BuildPreOrganizePlan(f.root, nil, nil, f.owned, f.titles, preOrganizeOptions(), nil)
			return err
		},
		"compare folder is the library": func() error {
			_, err := BuildPreOrganizePlan(f.root, []string{f.root}, f.scanned, f.owned, f.titles, preOrganizeOptions(), nil)
			return err
		},
		"compare folder inside the library": func() error {
			_, err := BuildPreOrganizePlan(f.root, []string{filepath.Dir(f.root)}, f.scanned, f.owned, f.titles, preOrganizeOptions(), nil)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Fatalf("%s: plan accepted", name)
		}
	}
}

func TestPreOrganizeFingerprintIsStableAndTracksChanges(t *testing.T) {
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	first := f.mustBuild(preOrganizeOptions())
	second := f.mustBuild(preOrganizeOptions())
	if first.Fingerprint == "" || first.Fingerprint != second.Fingerprint {
		t.Fatalf("fingerprints differ for the same folder: %q %q", first.Fingerprint, second.Fingerprint)
	}
	f.update("0100000000010", "New Game", "update.nsp", 65536)
	if changed := f.mustBuild(preOrganizeOptions()); changed.Fingerprint == first.Fingerprint {
		t.Fatal("fingerprint did not change when a move was added")
	}
}

func TestPreOrganizeRunTwiceMovesNothingTheSecondTime(t *testing.T) {
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "nested/new.nsp")
	f.update("0100000000010", "New Game", "update.nsp", 65536)
	f.update("0100000000020", "Owned Game", "owned-update.nsp", 65536)
	f.own("0100000000020")

	plan := f.mustBuild(preOrganizeOptions())
	if len(plan.Moves) != 3 {
		t.Fatalf("moves = %#v", plan.Moves)
	}
	// The executor updates the scan model, as a fresh scan would see the files.
	if err := ExecuteOrganizationPlan(plan.OrganizationPlan(), f.scanned, f.root, settings.OrganizeOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	for _, move := range plan.Moves {
		if _, err := os.Stat(move.Destination); err != nil {
			t.Fatalf("missing %q after move: %v", move.Destination, err)
		}
	}
	again := f.mustBuild(preOrganizeOptions())
	if len(again.Moves) != 0 || len(again.Conflicts) != 0 {
		t.Fatalf("second run would change files: moves %#v conflicts %#v", again.Moves, again.Conflicts)
	}
}
