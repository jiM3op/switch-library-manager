package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/trembon/switch-library-manager/backend/process"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// moveLogName matches the names ExecutePreOrganizePlan and ExecuteUndoPlan
// give their logs. Only such plain names are accepted from the frontend.
var moveLogName = regexp.MustCompile(`^(pre-organize|undo)-[0-9]{8}-[0-9]{6}(-[0-9]+)?\.log$`)

// ListMoveLogs lists the pre-organize and undo logs in the app data folder,
// newest first. A log that cannot be read is listed with its error.
func (a *App) ListMoveLogs() ([]MoveLogInfo, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	entries, err := os.ReadDir(a.baseFolder)
	if err != nil {
		return nil, fmt.Errorf("read the app data folder: %w", err)
	}
	logs := []MoveLogInfo{}
	for _, entry := range entries {
		if !moveLogName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		info := MoveLogInfo{Name: entry.Name(), Warnings: []string{}}
		path := filepath.Join(a.baseFolder, entry.Name())
		log, err := process.ParseMoveLog(path)
		if err != nil {
			info.Error = err.Error()
		} else {
			info.Kind, info.Folder, info.Moves, info.Planned, info.State = log.Kind, log.Folder, len(log.Moves), log.PlannedMoves, string(log.State)
			if !log.Started.IsZero() {
				info.Started = log.Started.Format(time.RFC3339)
			}
			info.Warnings = append(info.Warnings, log.Warnings...)
		}
		undone, err := process.MoveLogUndone(path)
		if err != nil {
			return nil, err
		}
		info.Undone = undone
		info.Undoable = info.Error == "" && info.Kind == "pre-organize" && !undone && info.Moves > 0
		logs = append(logs, info)
	}
	sort.SliceStable(logs, func(i, j int) bool {
		if logs[i].Started != logs[j].Started {
			return logs[i].Started > logs[j].Started
		}
		return logs[i].Name > logs[j].Name
	})
	return logs, nil
}

// PreviewUndo reads the named log and plans how to move its files back.
// Nothing is moved.
func (a *App) PreviewUndo(logName string) (UndoPreview, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	log, plan, err := a.planUndoLocked(logName)
	if err != nil {
		return UndoPreview{}, err
	}
	overlap, err := a.undoTouchesLibrary(plan.Folder)
	if err != nil {
		return UndoPreview{}, err
	}
	return undoPreview(logName, log, plan, overlap), nil
}

// RunUndo re-reads the named log, rebuilds the plan and runs it only when it
// matches the previewed fingerprint. Files are moved back and never
// overwritten; nothing is deleted except, when deleteEmptyFolders is set,
// folders the log had filled that end up empty. When files in a library
// folder moved, the saved library snapshot is cleared so the library is
// scanned again; it is not rescanned here.
func (a *App) RunUndo(logName string, fingerprint string, deleteEmptyFolders bool) (UndoResult, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()

	_, plan, err := a.planUndoLocked(logName)
	if err != nil {
		return UndoResult{}, err
	}
	if plan.Fingerprint != fingerprint {
		return UndoResult{}, fmt.Errorf("the folder %q changed since the preview; preview the undo again", plan.Folder)
	}
	touchesLibrary, err := a.undoTouchesLibrary(plan.Folder)
	if err != nil {
		return UndoResult{}, err
	}

	executed, runErr := process.ExecuteUndoPlan(plan, a.baseFolder, deleteEmptyFolders, progressReporter{app: a})
	result := UndoResult{
		Moved:          executed.Moved,
		Skipped:        make([]UndoPreviewItem, 0, len(executed.Skipped)),
		UndoLogName:    filepath.Base(executed.LogPath),
		RemovedFolders: executed.RemovedFolders,
		LibraryChanged: touchesLibrary && executed.Moved > 0,
	}
	if executed.LogPath == "" {
		result.UndoLogName = ""
	}
	for _, item := range executed.Skipped {
		result.Skipped = append(result.Skipped, undoPreviewItem(plan.Folder, item))
	}
	if result.LibraryChanged && a.localDbManager != nil {
		if err := a.localDbManager.ClearLocalLibrarySnapshot(); err != nil {
			a.sugarLogger.Warnf("Unable to clear the library snapshot after undo: %v", err)
		}
	}
	if executed.Moved != 0 {
		a.sugarLogger.Infof("Undo of %s moved %d files back; log: %s", logName, executed.Moved, executed.LogPath)
	}
	if runErr != nil {
		if errors.Is(runErr, process.ErrMoveLogUndone) {
			return UndoResult{}, fmt.Errorf("%s was already undone", logName)
		}
		if executed.LogPath != "" {
			return UndoResult{}, fmt.Errorf("undo stopped after moving %d files back; see %s: %w", executed.Moved, result.UndoLogName, runErr)
		}
		return UndoResult{}, fmt.Errorf("undo: %w", runErr)
	}
	return result, nil
}

// planUndoLocked checks logName, reads the log and builds the undo plan.
func (a *App) planUndoLocked(logName string) (process.MoveLog, process.UndoPlan, error) {
	path, err := a.moveLogPath(logName)
	if err != nil {
		return process.MoveLog{}, process.UndoPlan{}, err
	}
	log, err := process.ParseMoveLog(path)
	if err != nil {
		return process.MoveLog{}, process.UndoPlan{}, err
	}
	if log.Kind != "pre-organize" {
		return process.MoveLog{}, process.UndoPlan{}, fmt.Errorf("%s is an undo log; undoing an undo is not supported yet", logName)
	}
	if undone, err := process.MoveLogUndone(path); err != nil {
		return process.MoveLog{}, process.UndoPlan{}, err
	} else if undone {
		return process.MoveLog{}, process.UndoPlan{}, fmt.Errorf("%s was already undone", logName)
	}
	plan, err := process.BuildUndoPlan(log)
	if err != nil {
		return process.MoveLog{}, process.UndoPlan{}, err
	}
	return log, plan, nil
}

// moveLogPath accepts only a plain log name, as ListMoveLogs gives it, of a
// regular file in the app data folder.
func (a *App) moveLogPath(logName string) (string, error) {
	if !moveLogName.MatchString(logName) {
		return "", fmt.Errorf("%q is not a move log name", logName)
	}
	path := filepath.Join(a.baseFolder, logName)
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("open move log %s: %w", logName, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("move log %s is not a regular file", logName)
	}
	return path, nil
}

func (a *App) undoTouchesLibrary(folder string) (bool, error) {
	settingsObj, err := settings.ReadSettings(a.baseFolder)
	if err != nil {
		return false, fmt.Errorf("load settings: %w", err)
	}
	overlaps, err := process.FolderOverlaps(folder, libraryFolders(settingsObj))
	if err != nil {
		return false, fmt.Errorf("check whether %q overlaps the library folders: %w", folder, err)
	}
	return len(overlaps) != 0, nil
}

var undoClassOrder = []process.UndoClass{process.UndoReady, process.UndoMissing, process.UndoOccupied, process.UndoChanged, process.UndoInPlace}

func undoPreview(logName string, log process.MoveLog, plan process.UndoPlan, libraryOverlap bool) UndoPreview {
	preview := UndoPreview{
		LogName: logName,
		Folder:  plan.Folder,
		State:   string(log.State),
		Counts: UndoCounts{
			Ready: plan.Counts.Ready, Missing: plan.Counts.Missing, Occupied: plan.Counts.Occupied,
			Changed: plan.Counts.Changed, InPlace: plan.Counts.InPlace,
		},
		Groups:         []UndoGroup{},
		Warnings:       append([]string{}, log.Warnings...),
		LibraryOverlap: libraryOverlap,
		Fingerprint:    plan.Fingerprint,
	}
	for _, class := range undoClassOrder {
		group := UndoGroup{Class: string(class), Items: []UndoPreviewItem{}}
		for _, item := range plan.Items {
			if item.Class == class {
				group.Items = append(group.Items, undoPreviewItem(plan.Folder, item))
			}
		}
		if len(group.Items) != 0 {
			preview.Groups = append(preview.Groups, group)
		}
	}
	return preview
}

func undoPreviewItem(folder string, item process.UndoItem) UndoPreviewItem {
	return UndoPreviewItem{Line: item.Line, From: relativeToFolder(folder, item.From), To: relativeToFolder(folder, item.To), Reason: item.Reason}
}
