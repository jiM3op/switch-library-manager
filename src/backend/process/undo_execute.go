package process

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trembon/switch-library-manager/backend/db"
)

// UndoneSuffix is added to a log's name for the file that marks it undone.
const UndoneSuffix = ".undone"

// ErrMoveLogUndone means the log was already undone.
var ErrMoveLogUndone = errors.New("this log was already undone")

// undoMoveFile moves one file back; tests replace it to simulate failures.
var undoMoveFile = moveOrganizationFile

// UndoResult reports what ExecuteUndoPlan did. It is filled in even when the
// run stops with an error.
type UndoResult struct {
	// Moved counts the files moved back.
	Moved int
	// Skipped lists the planned moves that were not made because the files
	// changed after the preview, with the reason found right before moving.
	Skipped []UndoItem
	// LogPath is the undo's own move log, or empty when nothing was moved.
	LogPath string
	// MarkerPath is the <log>.undone file, or empty when it was not written.
	MarkerPath string
	// RemovedFolders counts the empty folders removed afterwards.
	RemovedFolders int
}

// MoveLogUndone reports whether the log at path has been undone.
func MoveLogUndone(path string) (bool, error) {
	_, err := os.Lstat(path + UndoneSuffix)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("check whether %q was undone: %w", path, err)
}

// ExecuteUndoPlan moves the plan's ready files back, last move first, and
// records each completed move in a new undo-YYYYMMDD-HHMMSS.log in logFolder
// (same format as the pre-organize log, category "undo"). Each move is checked
// again right before it is made: a file that changed since the preview is
// skipped and listed, never overwritten. Missing parent folders are created.
//
// When the run gets to the end, the original log is marked with a
// <log>.undone file (also after a partial undo) and cannot be undone again;
// the original log itself is never changed. A run that stops on an error
// writes no marker, so the rest can be previewed and undone again.
//
// With deleteEmptyFolders, folders the logged moves had put files into are
// removed when they end up empty, deepest first, but never plan.Folder or
// anything above it. A folder counts as empty when it holds nothing but
// .DS_Store files and ._ files whose main file is not next to them; those are
// removed with it.
func ExecuteUndoPlan(plan UndoPlan, logFolder string, deleteEmptyFolders bool, progress db.ProgressUpdater) (UndoResult, error) {
	result := UndoResult{Skipped: []UndoItem{}}
	if !filepath.IsAbs(plan.LogPath) || !filepath.IsAbs(plan.Folder) {
		return result, errors.New("undo refused: the plan has no log or folder")
	}
	if !filepath.IsAbs(logFolder) {
		return result, fmt.Errorf("undo refused: the log folder %q is not a full path", logFolder)
	}
	if undone, err := MoveLogUndone(plan.LogPath); err != nil {
		return result, err
	} else if undone {
		return result, ErrMoveLogUndone
	}
	if info, err := os.Stat(plan.Folder); err != nil || !info.IsDir() {
		return result, fmt.Errorf("undo refused: the folder %q is not available; connect its drive and try again", plan.Folder)
	}
	ready := []UndoItem{}
	for _, item := range plan.Items {
		for _, path := range []string{item.From, item.To} {
			inside, err := organizationPathWithin(plan.Folder, path)
			if err != nil {
				return result, fmt.Errorf("undo refused: check line %d: %w", item.Line, err)
			}
			if !inside || sameOrganizationPathKey(path, plan.Folder) {
				return result, fmt.Errorf("undo refused: line %d names a path outside the folder %q", item.Line, plan.Folder)
			}
		}
		if item.Class == UndoReady {
			ready = append(ready, item)
		}
	}
	if len(ready) == 0 {
		return result, nil
	}

	started := preOrganizeNow()
	logFile, err := createMoveLog(logFolder, "undo", started)
	if err != nil {
		return result, err
	}
	result.LogPath = logFile.Name()
	header := fmt.Sprintf("# Switch Library Manager undo\n# started\t%s\n# folder\t%s\n# plan\t%s\n# undoes\t%s\n# planned moves\t%d\n# columns\ttime\tcategory\tsource\tdestination\tsize\n",
		started.Format(time.RFC3339), logPath(plan.Folder), plan.Fingerprint, logPath(filepath.Base(plan.LogPath)), len(ready))
	if _, err := logFile.WriteString(header); err != nil {
		_ = logFile.Close()
		return result, fmt.Errorf("write undo log %q: %w", result.LogPath, err)
	}

	runErr := func() error {
		undone := map[int]bool{}
		for i, item := range ready {
			if progress != nil {
				progress.UpdateProgress(i+1, len(ready)+1, item.From)
			}
			current := item
			if current.After != 0 && !undone[current.After] {
				current.Class, current.Reason = UndoMissing, fmt.Sprintf("line %d moved this file on, and that move was not undone", current.After)
			} else if err := classifyUndoItem(&current, diskUndoLookup); err != nil {
				return fmt.Errorf("check line %d: %w", item.Line, err)
			}
			if current.Class != UndoReady {
				result.Skipped = append(result.Skipped, current)
				continue
			}
			info, err := os.Lstat(current.From)
			if err != nil {
				return fmt.Errorf("inspect %q before moving it back: %w", current.From, err)
			}
			if err := os.MkdirAll(filepath.Dir(current.To), os.ModePerm); err != nil {
				return fmt.Errorf("create folder for %q: %w", current.To, err)
			}
			if err := undoMoveFile(OrganizationMove{Source: current.From, Destination: current.To, SourceSize: info.Size(), SourceStamp: info}); err != nil {
				return fmt.Errorf("move %q back to %q: %w", current.From, current.To, err)
			}
			undone[current.Line] = true
			result.Moved++
			line := strings.Join([]string{preOrganizeNow().Format(time.RFC3339), "undo", logPath(current.From), logPath(current.To), strconv.FormatInt(info.Size(), 10)}, "\t") + "\n"
			if _, err := logFile.WriteString(line); err != nil {
				return fmt.Errorf("record move of %q in undo log %q: %w", current.From, result.LogPath, err)
			}
		}
		return nil
	}()

	footer := fmt.Sprintf("# finished\t%s\tmoved %d of %d\n", preOrganizeNow().Format(time.RFC3339), result.Moved, len(ready))
	if runErr != nil {
		footer = fmt.Sprintf("# stopped\t%s\tmoved %d of %d\t%s\n", preOrganizeNow().Format(time.RFC3339), result.Moved, len(ready), oneLine(runErr.Error()))
	}
	_, writeErr := logFile.WriteString(footer)
	if writeErr == nil {
		writeErr = logFile.Sync()
	}
	if closeErr := logFile.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if runErr != nil {
		return result, runErr
	}
	if writeErr != nil {
		return result, fmt.Errorf("finish undo log %q: %w", result.LogPath, writeErr)
	}

	marker := fmt.Sprintf("undone\t%s\nundo log\t%s\nmoved\t%d\nskipped\t%d\nnot planned\t%d\n",
		preOrganizeNow().Format(time.RFC3339), filepath.Base(result.LogPath), result.Moved, len(result.Skipped), len(plan.Items)-len(ready))
	if err := writeUndoneMarker(plan.LogPath+UndoneSuffix, marker); err != nil {
		return result, err
	}
	result.MarkerPath = plan.LogPath + UndoneSuffix

	if deleteEmptyFolders {
		removed, err := deleteUndoEmptyFolders(plan)
		result.RemovedFolders = removed
		if err != nil {
			return result, fmt.Errorf("delete empty folders: %w", err)
		}
	}
	if progress != nil {
		progress.UpdateProgress(len(ready)+1, len(ready)+1, "done")
	}
	return result, nil
}

func writeUndoneMarker(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrMoveLogUndone
		}
		return fmt.Errorf("mark log as undone: %w", err)
	}
	_, writeErr := file.WriteString(content)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if closeErr := file.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return fmt.Errorf("mark log as undone: %w", writeErr)
	}
	return nil
}

// deleteUndoEmptyFolders removes the folders that held the logged
// destinations, and their parents below plan.Folder, when they are empty
// apart from leftovers. It returns how many folders it removed.
func deleteUndoEmptyFolders(plan UndoPlan) (int, error) {
	candidates := map[string]struct{}{}
	for _, item := range plan.Items {
		for folder := filepath.Dir(item.From); ; folder = filepath.Dir(folder) {
			inside, err := organizationPathWithin(plan.Folder, folder)
			if err != nil {
				return 0, err
			}
			if !inside || sameOrganizationPathKey(folder, plan.Folder) || filepath.Dir(folder) == folder {
				break
			}
			candidates[folder] = struct{}{}
		}
	}
	folders := make([]string, 0, len(candidates))
	for folder := range candidates {
		folders = append(folders, folder)
	}
	// Deepest first, so a parent is checked after its children are gone.
	sort.Slice(folders, func(i, j int) bool {
		left, right := strings.Count(folders[i], string(filepath.Separator)), strings.Count(folders[j], string(filepath.Separator))
		if left != right {
			return left > right
		}
		return folders[i] > folders[j]
	})
	removed := 0
	for _, folder := range folders {
		ok, err := removeUndoEmptyFolder(folder)
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}

// removeUndoEmptyFolder removes folder when it holds only leftovers: regular
// .DS_Store files, and regular ._name files with no "name" next to them.
func removeUndoEmptyFolder(folder string) (bool, error) {
	info, err := os.Lstat(folder)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect %q: %w", folder, err)
	}
	if !info.IsDir() {
		return false, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return false, fmt.Errorf("read %q: %w", folder, err)
	}
	names := map[string]struct{}{}
	for _, entry := range entries {
		names[entry.Name()] = struct{}{}
	}
	leftovers := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			return false, nil
		}
		if name == ".DS_Store" {
			leftovers = append(leftovers, name)
			continue
		}
		main, isAppleDouble := strings.CutPrefix(name, "._")
		if !isAppleDouble || main == "" {
			return false, nil
		}
		if _, hasMain := names[main]; hasMain {
			return false, nil
		}
		leftovers = append(leftovers, name)
	}
	for _, name := range leftovers {
		if err := os.Remove(filepath.Join(folder, name)); err != nil {
			return false, fmt.Errorf("remove leftover %q: %w", filepath.Join(folder, name), err)
		}
	}
	if err := os.Remove(folder); err != nil {
		// Something appeared in the folder meanwhile: keep it.
		if _, statErr := os.Lstat(folder); statErr == nil {
			if again, readErr := os.ReadDir(folder); readErr == nil && len(again) != 0 {
				return false, nil
			}
		}
		return false, fmt.Errorf("remove empty folder %q: %w", folder, err)
	}
	return true, nil
}
