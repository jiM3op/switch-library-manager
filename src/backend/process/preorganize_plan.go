package process

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// Pre-organize subfolders of the compare folder. The leading underscore sorts
// them first and marks them as made by SLM.
const (
	PreOrganizeUpdatesOnlyFolder = "_Updates only"
	PreOrganizeNoBaseGameFolder  = "_No base game"
)

// PreOrganizeCategory says why a file is moved.
type PreOrganizeCategory string

const (
	// PreOrganizeNewGame is a game whose base is not in the library.
	PreOrganizeNewGame PreOrganizeCategory = "new_game"
	// PreOrganizeUpdatesOnly is an update or DLC for a game the library has.
	PreOrganizeUpdatesOnly PreOrganizeCategory = "updates_only"
	// PreOrganizeNoBase is an update or DLC for a game whose base is nowhere.
	PreOrganizeNoBase PreOrganizeCategory = "no_base"
)

// PreOrganizeMove is one planned move inside the compare folder.
type PreOrganizeMove struct {
	OrganizationMove
	Category PreOrganizeCategory
}

// PreOrganizeUntouched counts files that pre-organize leaves where they are.
type PreOrganizeUntouched struct {
	// InLibrary counts base files of games the library already has.
	InLibrary int
	// Duplicates and OldUpdates come from the scan's skipped diagnostics.
	Duplicates int
	OldUpdates int
	// NoBaseGame counts update/DLC files of games whose base is nowhere,
	// left because process_when_missing_base_game is off.
	NoBaseGame int
	// SplitContent counts split update/DLC files, which Organize does not move.
	SplitContent int
	// Unrecognized counts unsupported, unreadable and unrecognised files.
	Unrecognized int
}

// PreOrganizePlan is the merged, validated plan for one compare folder.
type PreOrganizePlan struct {
	Root      string
	Moves     []PreOrganizeMove
	Conflicts []OrganizationConflict
	Untouched PreOrganizeUntouched
	// Fingerprint identifies the planned moves and conflicts, so a caller
	// can refuse to run a plan that differs from the one it showed.
	Fingerprint string
}

// OrganizationPlan returns the moves and conflicts in the form
// ExecuteOrganizationPlan takes.
func (p PreOrganizePlan) OrganizationPlan() OrganizationPlan {
	plan := OrganizationPlan{Moves: make([]OrganizationMove, 0, len(p.Moves)), Conflicts: append([]OrganizationConflict{}, p.Conflicts...)}
	for _, move := range p.Moves {
		plan.Moves = append(plan.Moves, move.OrganizationMove)
	}
	return plan
}

// ErrPreOrganizeDisabled means the library's organization settings neither
// rename files nor create game folders, so there is nothing to arrange.
var ErrPreOrganizeDisabled = errors.New("the library's organization settings neither rename files nor create a folder per game; turn on one of them in Settings to pre-organize")

// BuildPreOrganizePlan plans how to arrange the compare folder in place with
// the library's organization settings. scanned is a transient scan of
// compareRoot; library is the loaded library. Nothing is moved here.
//
// New games are organized under compareRoot. Updates and DLC of games the
// library already has go under compareRoot/_Updates only. Updates and DLC of
// games with no base anywhere go under compareRoot/_No base game when
// process_when_missing_base_game is on, and are otherwise left alone. Base
// files of games already in the library, duplicates and old updates are never
// moved. No destination lies outside compareRoot.
func BuildPreOrganizePlan(
	compareRoot string,
	libraryFolders []string,
	scanned, library *db.LocalSwitchFilesDB,
	titles *db.SwitchTitlesDB,
	options settings.OrganizeOptions,
	overrides map[string]string,
) (PreOrganizePlan, error) {
	if strings.TrimSpace(compareRoot) == "" || !filepath.IsAbs(compareRoot) {
		return PreOrganizePlan{}, fmt.Errorf("compare folder %q must be a full path", compareRoot)
	}
	compareRoot = filepath.Clean(compareRoot)
	if scanned == nil {
		return PreOrganizePlan{}, errors.New("the compare folder has not been scanned")
	}
	if err := checkPreOrganizeOptions(options); err != nil {
		return PreOrganizePlan{}, err
	}
	overlaps, err := FolderOverlaps(compareRoot, libraryFolders)
	if err != nil {
		return PreOrganizePlan{}, fmt.Errorf("check library folders: %w", err)
	}
	if len(overlaps) > 0 {
		return PreOrganizePlan{}, fmt.Errorf("pre-organize refused: the compare folder overlaps the library folder %q; choose a folder outside the library", overlaps[0].LibraryFolder)
	}

	untouched := PreOrganizeUntouched{}
	excluded := map[string]struct{}{}
	for file, skipped := range scanned.Skipped {
		switch skipped.ReasonCode {
		case db.REASON_DUPLICATE:
			untouched.Duplicates++
			excluded[preOrganizeFileKey(file)] = struct{}{}
		case db.REASON_OLD_UPDATE:
			untouched.OldUpdates++
			excluded[preOrganizeFileKey(file)] = struct{}{}
		}
	}

	newGames := map[string]*db.SwitchGameFiles{}
	updatesOnly := map[string]*db.SwitchGameFiles{}
	noBase := map[string]*db.SwitchGameFiles{}
	recorded := map[string]struct{}{}
	for prefix, game := range scanned.TitlesMap {
		if game == nil {
			continue
		}
		for _, file := range preOrganizeGameFiles(game) {
			recorded[preOrganizeFileKey(file)] = struct{}{}
		}
		inLibrary := libraryBase(library, prefix) != nil
		switch {
		case game.BaseExist && !inLibrary:
			if copied, split := preOrganizeCopy(game, true, excluded); copied != nil {
				newGames[prefix] = copied
				untouched.SplitContent += split
			}
		case !inLibrary && !options.ProcessWhenMissingBaseGame:
			copied, split := preOrganizeCopy(game, false, excluded)
			untouched.SplitContent += split
			if copied != nil {
				untouched.NoBaseGame += len(preOrganizeGameFiles(copied))
			}
		default:
			if game.BaseExist {
				untouched.InLibrary++
			}
			copied, split := preOrganizeCopy(game, false, excluded)
			untouched.SplitContent += split
			if copied == nil {
				continue
			}
			if inLibrary {
				updatesOnly[prefix] = copied
			} else {
				noBase[prefix] = copied
			}
		}
	}
	for file, skipped := range scanned.Skipped {
		if skipped.ReasonCode == db.REASON_DUPLICATE || skipped.ReasonCode == db.REASON_OLD_UPDATE {
			continue
		}
		if _, ok := recorded[preOrganizeFileKey(file)]; !ok {
			untouched.Unrecognized++
		}
	}

	base := options
	base.MoveScanFilesToLibrary = false
	base.DeleteOldUpdateFiles = false
	base.DeleteEmptyFolders = false
	base.ProcessWhenMissingBaseGame = false
	// Content without its base is imported from anywhere in the compare
	// folder into its own subfolder.
	contentOnly := base
	contentOnly.MoveScanFilesToLibrary = true
	contentOnly.ProcessWhenMissingBaseGame = true

	parts := []struct {
		category PreOrganizeCategory
		root     string
		titles   map[string]*db.SwitchGameFiles
		options  settings.OrganizeOptions
	}{
		{PreOrganizeNewGame, compareRoot, newGames, base},
		{PreOrganizeUpdatesOnly, filepath.Join(compareRoot, PreOrganizeUpdatesOnlyFolder), updatesOnly, contentOnly},
		{PreOrganizeNoBase, filepath.Join(compareRoot, PreOrganizeNoBaseGameFolder), noBase, contentOnly},
	}
	merged := OrganizationPlan{Moves: []OrganizationMove{}, Conflicts: []OrganizationConflict{}}
	categories := map[string]PreOrganizeCategory{}
	for _, part := range parts {
		if len(part.titles) == 0 {
			continue
		}
		plan, err := BuildOrganizationPlan(part.root, &db.LocalSwitchFilesDB{TitlesMap: part.titles}, titles, part.options, overrides)
		if err != nil {
			return PreOrganizePlan{}, fmt.Errorf("plan %s: %w", part.category, err)
		}
		merged.Conflicts = append(merged.Conflicts, plan.Conflicts...)
		for _, move := range plan.Moves {
			key, err := organizationPathKey(move.Source)
			if err != nil {
				return PreOrganizePlan{}, fmt.Errorf("resolve source %q: %w", move.Source, err)
			}
			if prior, exists := categories[key]; exists {
				// One physical file holds content for two groups, so it cannot
				// be placed in both.
				merged.Conflicts = append(merged.Conflicts, OrganizationConflict{
					Source: move.Source, Destination: move.Destination,
					Reason: fmt.Sprintf("the file is planned both as %s and as %s", prior, part.category),
				})
				continue
			}
			categories[key] = part.category
			merged.Moves = append(merged.Moves, move)
		}
	}
	validateOrganizationPlan(&merged)

	result := PreOrganizePlan{Root: compareRoot, Moves: make([]PreOrganizeMove, 0, len(merged.Moves)), Conflicts: merged.Conflicts, Untouched: untouched}
	for _, move := range merged.Moves {
		if err := checkPreOrganizeMoveInside(compareRoot, move); err != nil {
			return PreOrganizePlan{}, err
		}
		key, _ := organizationPathKey(move.Source)
		result.Moves = append(result.Moves, PreOrganizeMove{OrganizationMove: move, Category: categories[key]})
	}
	sort.SliceStable(result.Moves, func(i, j int) bool {
		if result.Moves[i].Category != result.Moves[j].Category {
			return preOrganizeCategoryOrder(result.Moves[i].Category) < preOrganizeCategoryOrder(result.Moves[j].Category)
		}
		return result.Moves[i].Destination < result.Moves[j].Destination
	})
	result.Fingerprint = preOrganizeFingerprint(result)
	return result, nil
}

// checkPreOrganizeMoveInside fails unless the move's source and destination
// both lie inside root.
func checkPreOrganizeMoveInside(root string, move OrganizationMove) error {
	for _, path := range []string{move.Source, move.Destination} {
		inside, err := organizationPathWithin(root, path)
		if err != nil {
			return fmt.Errorf("check %q: %w", path, err)
		}
		if !inside {
			return fmt.Errorf("pre-organize refused: %q is outside the compare folder %q", path, root)
		}
	}
	return nil
}

func checkPreOrganizeOptions(options settings.OrganizeOptions) error {
	if !IsOptionsValid(options) {
		return errors.New("organization options are invalid; check the folder and file name templates in Settings")
	}
	if !options.RenameFiles && !options.CreateFolderPerGame {
		return ErrPreOrganizeDisabled
	}
	for name, folder := range map[string]string{"updates": options.UpdatesFolder, "DLC": options.DlcFolder} {
		if filepath.IsAbs(folder) {
			return fmt.Errorf("pre-organize refused: the %s folder %q is a full path, so files would leave the compare folder; use a relative folder name in Settings", name, folder)
		}
	}
	return nil
}

// preOrganizeCopy returns a filtered copy of game, or nil when nothing in it
// can be moved. keepBase=false drops the base and any record stored in the
// base's file, which must stay where it is. Excluded files (duplicates, old
// updates) and split update/DLC files are dropped; the latter are counted.
func preOrganizeCopy(game *db.SwitchGameFiles, keepBase bool, excluded map[string]struct{}) (*db.SwitchGameFiles, int) {
	copied := &db.SwitchGameFiles{
		MultiContent: game.MultiContent,
		Updates:      map[int]db.SwitchFileInfo{},
		Dlc:          map[string]db.SwitchFileInfo{},
	}
	if keepBase && game.BaseExist {
		copied.File = game.File
		copied.BaseExist = true
		copied.IsSplit = game.IsSplit
	}
	split := 0
	keep := func(record db.SwitchFileInfo) bool {
		if game.BaseExist && samePhysicalFilePath(game.File.ExtendedInfo, record.ExtendedInfo) {
			// Stored in the base's file: it moves with the base, or not at all.
			return keepBase
		}
		if _, skip := excluded[preOrganizeFileKey(record.ExtendedInfo)]; skip {
			return false
		}
		if preOrganizeSplitPart(record.ExtendedInfo.FileName) {
			split++
			return false
		}
		return true
	}
	for version, update := range game.Updates {
		if keep(update) {
			copied.Updates[version] = update
			if version > copied.LatestUpdate {
				copied.LatestUpdate = version
			}
		}
	}
	for id, dlc := range game.Dlc {
		if keep(dlc) {
			copied.Dlc[id] = dlc
		}
	}
	if !copied.BaseExist && len(copied.Updates) == 0 && len(copied.Dlc) == 0 {
		return nil, split
	}
	return copied, split
}

// preOrganizeGameFiles lists the distinct physical files of game's records.
func preOrganizeGameFiles(game *db.SwitchGameFiles) []db.ExtendedFileInfo {
	seen := map[string]struct{}{}
	files := []db.ExtendedFileInfo{}
	add := func(file db.ExtendedFileInfo) {
		key := preOrganizeFileKey(file)
		if file.FileName == "" {
			return
		}
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			files = append(files, file)
		}
	}
	if game.BaseExist {
		add(game.File.ExtendedInfo)
	}
	for _, update := range game.Updates {
		add(update.ExtendedInfo)
	}
	for _, dlc := range game.Dlc {
		add(dlc.ExtendedInfo)
	}
	return files
}

func preOrganizeFileKey(file db.ExtendedFileInfo) string {
	return filepath.Clean(filepath.Join(file.BaseFolder, file.FileName))
}

// preOrganizeSplitPart matches the first part of a split file, as the scanner
// does: a name ending in the two digits 00.
func preOrganizeSplitPart(name string) bool {
	if len(name) < 2 {
		return false
	}
	part, err := strconv.Atoi(name[len(name)-2:])
	return err == nil && part == 0
}

func preOrganizeCategoryOrder(category PreOrganizeCategory) int {
	switch category {
	case PreOrganizeNewGame:
		return 0
	case PreOrganizeUpdatesOnly:
		return 1
	default:
		return 2
	}
}

func preOrganizeFingerprint(plan PreOrganizePlan) string {
	lines := make([]string, 0, len(plan.Moves)+len(plan.Conflicts))
	for _, move := range plan.Moves {
		lines = append(lines, "move\x00"+move.Source+"\x00"+move.Destination+"\x00"+strconv.FormatInt(move.SourceSize, 10))
	}
	for _, conflict := range plan.Conflicts {
		lines = append(lines, "conflict\x00"+conflict.Source+"\x00"+conflict.Destination+"\x00"+conflict.Reason)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(plan.Root + "\n" + strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}
