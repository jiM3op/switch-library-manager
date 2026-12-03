package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/process"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// PreviewPreOrganize scans folder afresh and plans how to arrange it with the
// library's organization settings. Nothing is moved. The returned
// fingerprint identifies the plan for PreOrganize.
func (a *App) PreviewPreOrganize(folder string) (PreOrganizePreview, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	folder, settingsObj, plan, err := a.planPreOrganizeLocked(folder)
	if err != nil {
		return PreOrganizePreview{}, err
	}
	preview := preOrganizePreview(folder, plan)
	preview.LibraryFolder = settingsObj.Paths.LibraryFolder
	return preview, nil
}

// PreOrganize scans folder afresh, rebuilds the plan and runs it only when it
// matches the previewed fingerprint. Files are moved and renamed inside folder
// only; nothing is deleted except, when deleteEmptyFolders is set, folders
// left empty inside it. Each move is logged to a pre-organize-*.log file next
// to slm.log. The library and its snapshot are not changed. A folder that
// looks like an organized library is only pre-organized when notLibrary
// confirms it is not the user's library.
func (a *App) PreOrganize(folder string, fingerprint string, deleteEmptyFolders bool, notLibrary bool) (PreOrganizeResult, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	folder, settingsObj, plan, err := a.planPreOrganizeLocked(folder)
	if err != nil {
		return PreOrganizeResult{}, err
	}
	if plan.LooksLikeLibrary && !notLibrary {
		return PreOrganizeResult{}, fmt.Errorf("pre-organize refused: %q looks like an organized library (%d of %d games are in their own title ID folder); confirm that it is not your library", folder, plan.GamesInFolders, plan.BaseGames)
	}
	if plan.Fingerprint != fingerprint {
		return PreOrganizeResult{}, fmt.Errorf("the folder %q changed since the preview; preview again before pre-organizing", folder)
	}
	if len(plan.Conflicts) != 0 {
		return PreOrganizeResult{}, fmt.Errorf("pre-organize is blocked by %d conflict(s); resolve them and preview again", len(plan.Conflicts))
	}

	executed, err := process.ExecutePreOrganizePlan(plan.PreOrganizePlan, plan.Scanned, deleteEmptyFolders, a.baseFolder, progressReporter{app: a})
	if err != nil {
		if executed.LogPath != "" {
			return PreOrganizeResult{}, fmt.Errorf("pre-organize stopped after moving %d of %d files; see %s: %w", executed.Moved, len(plan.Moves), executed.LogPath, err)
		}
		return PreOrganizeResult{}, fmt.Errorf("pre-organize: %w", err)
	}
	if executed.Moved != 0 {
		a.sugarLogger.Infof("Pre-organized %d files in %q; log: %s", executed.Moved, folder, executed.LogPath)
	}

	comparison, err := a.compareFolderLocked(folder, settingsObj)
	if err != nil {
		return PreOrganizeResult{}, fmt.Errorf("moved %d files (log: %s), but comparing the folder again failed: %w", executed.Moved, executed.LogPath, err)
	}
	return PreOrganizeResult{Moved: executed.Moved, LogPath: executed.LogPath, Comparison: comparison}, nil
}

// scannedPreOrganizePlan is a plan with the scan it was built from.
type scannedPreOrganizePlan struct {
	process.PreOrganizePlan
	Scanned *db.LocalSwitchFilesDB
	// GamesInFolders and BaseGames describe the folder's layout.
	GamesInFolders   int
	BaseGames        int
	LooksLikeLibrary bool
}

// planPreOrganizeLocked checks folder, scans it without changing the library
// snapshot and builds the pre-organize plan. The caller holds a.state.mu.
func (a *App) planPreOrganizeLocked(folder string) (string, *settings.AppSettings, scannedPreOrganizePlan, error) {
	folder, settingsObj, err := a.prepareCompareLocked(folder)
	if err != nil {
		return "", nil, scannedPreOrganizePlan{}, err
	}
	if strings.TrimSpace(settingsObj.Paths.LibraryFolder) == "" {
		return "", nil, scannedPreOrganizePlan{}, errors.New("pre-organize refused: no library folder is set; set it in Settings first")
	}
	// Refuse an overlapping folder before scanning it.
	overlaps, err := process.FolderOverlaps(folder, libraryFolders(settingsObj))
	if err != nil {
		return "", nil, scannedPreOrganizePlan{}, fmt.Errorf("check whether %q overlaps the library folders: %w", folder, err)
	}
	if len(overlaps) != 0 {
		return "", nil, scannedPreOrganizePlan{}, fmt.Errorf("pre-organize refused: the compare folder overlaps the library folder %q; choose a folder outside the library", overlaps[0].LibraryFolder)
	}
	scanned, err := a.scanCompareFolderLocked(folder, settingsObj)
	if err != nil {
		return "", nil, scannedPreOrganizePlan{}, err
	}
	plan, err := process.BuildPreOrganizePlan(folder, libraryFolders(settingsObj), scanned, a.state.localDB, a.state.switchDB, settingsObj.Organization, settingsObj.TitleNameOverrides)
	if err != nil {
		return "", nil, scannedPreOrganizePlan{}, err
	}
	inFolders, bases := process.OrganizedLibraryShare(scanned)
	return folder, settingsObj, scannedPreOrganizePlan{
		PreOrganizePlan:  plan,
		Scanned:          scanned,
		GamesInFolders:   inFolders,
		BaseGames:        bases,
		LooksLikeLibrary: process.LooksLikeOrganizedLibrary(inFolders, bases),
	}, nil
}

var preOrganizeGroupFolders = map[process.PreOrganizeCategory]string{
	process.PreOrganizeNewGame:     "",
	process.PreOrganizeUpdatesOnly: process.PreOrganizeUpdatesOnlyFolder,
	process.PreOrganizeNoBase:      process.PreOrganizeNoBaseGameFolder,
}

func preOrganizePreview(folder string, plan scannedPreOrganizePlan) PreOrganizePreview {
	preview := PreOrganizePreview{
		Folder:    folder,
		Groups:    []PreOrganizeGroup{},
		MoveCount: len(plan.Moves),
		Conflicts: make([]PreOrganizeConflict, 0, len(plan.Conflicts)),
		Untouched: PreOrganizeUntouched{
			InLibrary:    plan.Untouched.InLibrary,
			Duplicates:   plan.Untouched.Duplicates,
			OldUpdates:   plan.Untouched.OldUpdates,
			NoBaseGame:   plan.Untouched.NoBaseGame,
			SplitContent: plan.Untouched.SplitContent,
			Unrecognized: plan.Untouched.Unrecognized,
		},
		LooksLikeLibrary: plan.LooksLikeLibrary,
		GamesInFolders:   plan.GamesInFolders,
		BaseGames:        plan.BaseGames,
		Fingerprint:      plan.Fingerprint,
	}
	// plan.Moves is sorted by category, so each category is one run.
	for _, move := range plan.Moves {
		category := string(move.Category)
		if len(preview.Groups) == 0 || preview.Groups[len(preview.Groups)-1].Category != category {
			preview.Groups = append(preview.Groups, PreOrganizeGroup{Category: category, Folder: preOrganizeGroupFolders[move.Category], Moves: []PreOrganizeMoveEntry{}})
		}
		group := &preview.Groups[len(preview.Groups)-1]
		group.Moves = append(group.Moves, PreOrganizeMoveEntry{From: relativeToFolder(folder, move.Source), To: relativeToFolder(folder, move.Destination)})
	}
	for _, conflict := range plan.Conflicts {
		preview.Conflicts = append(preview.Conflicts, PreOrganizeConflict{
			Source:      relativeToFolder(folder, conflict.Source),
			Destination: relativeToFolder(folder, conflict.Destination),
			OtherSource: relativeToFolder(folder, conflict.OtherSource),
			Reason:      conflict.Reason,
		})
	}
	return preview
}

// relativeToFolder shows path relative to folder when it lies inside it, and
// unchanged otherwise.
func relativeToFolder(folder, path string) string {
	if path == "" {
		return ""
	}
	relative, err := filepath.Rel(folder, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return path
	}
	return relative
}
