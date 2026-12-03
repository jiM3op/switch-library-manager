package process

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// preOrganizeNow is the clock used for move log names and lines.
var preOrganizeNow = time.Now

// PreOrganizeResult reports what ExecutePreOrganizePlan did. It is filled in
// even when the run stops with an error, so the caller can show how far it got.
type PreOrganizeResult struct {
	// Moved counts the files that were moved.
	Moved int
	// LogPath is the move log, or empty when no log was written.
	LogPath string
}

// ExecutePreOrganizePlan applies a pre-organize plan and records every
// completed move in a new log file in logFolder, named
// pre-organize-YYYYMMDD-HHMMSS.log. The log is the record of what was moved
// and the basis for a later undo.
//
// The log is tab-separated text. Header lines start with "#" and end with a
// "# columns" line; then comes one line per completed move: time (RFC 3339),
// category, source, destination and size (the file's size in bytes when the
// plan was made). A path holding a tab or line break is Go-quoted. A final
// "# finished" or "# stopped" line closes the log; a log without one was cut
// short, but every move line in it is a completed move. Logs written before
// the size column existed have only four columns, as their "# columns" line
// says.
//
// A plan with conflicts, or with any path outside plan.Root, is refused
// before the log is created. A plan without moves changes nothing and writes
// no log. Files are never deleted; when deleteEmptyFolders is set, folders
// left empty inside plan.Root are removed, but never plan.Root itself or
// anything above it.
//
// Moved files are re-parsed by the next scan, because the metadata cache is
// keyed by path, name and size.
func ExecutePreOrganizePlan(plan PreOrganizePlan, scanned *db.LocalSwitchFilesDB, deleteEmptyFolders bool, logFolder string, progress db.ProgressUpdater) (PreOrganizeResult, error) {
	result := PreOrganizeResult{}
	if !filepath.IsAbs(plan.Root) {
		return result, fmt.Errorf("pre-organize refused: the compare folder %q is not a full path", plan.Root)
	}
	if len(plan.Conflicts) > 0 {
		return result, &OrganizationConflictsError{Conflicts: plan.Conflicts}
	}
	if len(plan.Moves) == 0 {
		return result, nil
	}
	if !filepath.IsAbs(logFolder) {
		return result, fmt.Errorf("pre-organize refused: the log folder %q is not a full path", logFolder)
	}
	categories := make(map[string]PreOrganizeCategory, len(plan.Moves))
	for _, move := range plan.Moves {
		if err := checkPreOrganizeMoveInside(plan.Root, move.OrganizationMove); err != nil {
			return result, err
		}
		categories[move.Source] = move.Category
	}

	started := preOrganizeNow()
	logFile, err := createMoveLog(logFolder, "pre-organize", started)
	if err != nil {
		return result, err
	}
	result.LogPath = logFile.Name()
	header := fmt.Sprintf("# Switch Library Manager pre-organize\n# started\t%s\n# folder\t%s\n# plan\t%s\n# planned moves\t%d\n# columns\ttime\tcategory\tsource\tdestination\tsize\n",
		started.Format(time.RFC3339), logPath(plan.Root), plan.Fingerprint, len(plan.Moves))
	if _, err := logFile.WriteString(header); err != nil {
		_ = logFile.Close()
		return result, fmt.Errorf("write pre-organize log %q: %w", result.LogPath, err)
	}

	onMoved := func(move OrganizationMove) error {
		result.Moved++
		line := strings.Join([]string{preOrganizeNow().Format(time.RFC3339), string(categories[move.Source]), logPath(move.Source), logPath(move.Destination), strconv.FormatInt(move.SourceSize, 10)}, "\t") + "\n"
		if _, err := logFile.WriteString(line); err != nil {
			return fmt.Errorf("record move of %q in pre-organize log %q: %w", move.Source, result.LogPath, err)
		}
		return nil
	}
	options := settings.OrganizeOptions{DeleteEmptyFolders: deleteEmptyFolders}
	runErr := executeOrganizationPlan(plan.OrganizationPlan(), scanned, plan.Root, options, progress, onMoved)

	footer := fmt.Sprintf("# finished\t%s\tmoved %d of %d\n", preOrganizeNow().Format(time.RFC3339), result.Moved, len(plan.Moves))
	if runErr != nil {
		footer = fmt.Sprintf("# stopped\t%s\tmoved %d of %d\t%s\n", preOrganizeNow().Format(time.RFC3339), result.Moved, len(plan.Moves), oneLine(runErr.Error()))
	}
	_, writeErr := logFile.WriteString(footer)
	if writeErr == nil {
		writeErr = logFile.Sync()
	}
	closeErr := logFile.Close()
	if runErr != nil {
		return result, runErr
	}
	if writeErr != nil {
		return result, fmt.Errorf("finish pre-organize log %q: %w", result.LogPath, writeErr)
	}
	if closeErr != nil {
		return result, fmt.Errorf("close pre-organize log %q: %w", result.LogPath, closeErr)
	}
	return result, nil
}

// createMoveLog creates a new log file named <kind>-YYYYMMDD-HHMMSS.log and
// never overwrites one: when the name is taken, a number is added (-2, -3, ...).
func createMoveLog(folder, kind string, started time.Time) (*os.File, error) {
	stem := kind + "-" + started.Format("20060102-150405")
	for attempt := 1; attempt <= 100; attempt++ {
		name := stem + ".log"
		if attempt > 1 {
			name = stem + "-" + strconv.Itoa(attempt) + ".log"
		}
		file, err := os.OpenFile(filepath.Join(folder, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create %s log in %q: %w", kind, folder, err)
		}
	}
	return nil, fmt.Errorf("create %s log in %q: too many logs named %s", kind, folder, stem)
}

// logPath writes a path as it is, or Go-quoted when it holds a tab or line
// break. An absolute path never starts with a quote, so the two are distinct.
func logPath(path string) string {
	if strings.ContainsAny(path, "\t\r\n") {
		return strconv.Quote(path)
	}
	return path
}

func oneLine(text string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(text)
}
