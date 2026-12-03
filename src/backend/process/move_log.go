package process

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Move logs are written by ExecutePreOrganizePlan. Version 1 has four columns;
// version 2 adds the moved file's size. Both are read for as long as logs of
// either version may exist: support for version 1 is permanent.
var moveLogColumns = map[int][]string{
	1: {"time", "category", "source", "destination"},
	2: {"time", "category", "source", "destination", "size"},
}

const (
	moveLogTitlePrefix = "# Switch Library Manager "
	// maxMoveLogSize bounds how much of an untrusted file is read.
	maxMoveLogSize = 64 << 20
)

// MoveLogState says how a move log ends.
type MoveLogState string

const (
	// MoveLogFinished means the run completed and wrote "# finished".
	MoveLogFinished MoveLogState = "finished"
	// MoveLogStopped means the run stopped on an error and wrote "# stopped".
	MoveLogStopped MoveLogState = "stopped"
	// MoveLogIncomplete means the log has no footer, for example after a
	// crash. Every move line in it is still a completed move.
	MoveLogIncomplete MoveLogState = "incomplete"
)

// MoveLogEntry is one completed move.
type MoveLogEntry struct {
	// Line is the entry's line number in the file, counted from 1.
	Line        int
	Time        time.Time
	Category    string
	Source      string
	Destination string
	// Size is the file's size in bytes when the move was planned; HasSize is
	// false for version 1 logs, which do not record it.
	Size    int64
	HasSize bool
}

// MoveLogFooter is the parsed "# finished" or "# stopped" line.
type MoveLogFooter struct {
	Time    time.Time
	Moved   int
	Planned int
	// Error is the reason a stopped run gave.
	Error string
}

// MoveLog is a parsed move log.
type MoveLog struct {
	Path string
	// Kind is the word after "# Switch Library Manager ", e.g. "pre-organize".
	Kind         string
	Version      int
	Started      time.Time
	Folder       string
	Fingerprint  string
	PlannedMoves int
	Moves        []MoveLogEntry
	State        MoveLogState
	// Footer is set unless State is MoveLogIncomplete.
	Footer *MoveLogFooter
	// Warnings lists problems that do not make the log unusable, such as a
	// last line cut off by a crash.
	Warnings []string
}

// MoveLogLineError reports a line that cannot be read.
type MoveLogLineError struct {
	Path   string
	Line   int
	Reason string
}

func (e *MoveLogLineError) Error() string {
	return fmt.Sprintf("move log %q, line %d: %s", e.Path, e.Line, e.Reason)
}

// ParseMoveLog reads a move log. The file is untrusted input: it must have
// the known title line, a supported "# columns" line before any move, and
// only absolute paths. A log without a footer is accepted as incomplete; if
// its last line was cut off before the line break and cannot be read, that
// line is reported in Warnings instead of failing the whole log. The file is
// only read, never changed.
func ParseMoveLog(path string) (MoveLog, error) {
	result := MoveLog{Path: path, Moves: []MoveLogEntry{}, State: MoveLogIncomplete, Warnings: []string{}}
	info, err := os.Stat(path)
	if err != nil {
		return MoveLog{}, fmt.Errorf("open move log %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return MoveLog{}, fmt.Errorf("move log %q is not a regular file", path)
	}
	if info.Size() > maxMoveLogSize {
		return MoveLog{}, fmt.Errorf("move log %q is too large (%d bytes)", path, info.Size())
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return MoveLog{}, fmt.Errorf("read move log %q: %w", path, err)
	}
	if len(bytes.TrimSpace(content)) == 0 {
		return MoveLog{}, fmt.Errorf("move log %q is empty", path)
	}

	lineErr := func(line int, format string, args ...any) error {
		return &MoveLogLineError{Path: path, Line: line, Reason: fmt.Sprintf(format, args...)}
	}
	cutOff := content[len(content)-1] != '\n'
	lines := strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	var columns []string
	for index, raw := range lines {
		number := index + 1
		line := strings.TrimSuffix(raw, "\r")
		last := index == len(lines)-1
		if index == 0 {
			kind, ok := strings.CutPrefix(line, moveLogTitlePrefix)
			if !ok || strings.TrimSpace(kind) == "" || strings.ContainsAny(kind, "\t") {
				return MoveLog{}, lineErr(number, "not a Switch Library Manager move log")
			}
			result.Kind = kind
			continue
		}
		if result.Footer != nil {
			if line == "" {
				continue
			}
			return MoveLog{}, lineErr(number, "text after the end of the log")
		}
		if comment, ok := strings.CutPrefix(line, "#"); ok {
			fields := strings.Split(strings.TrimPrefix(comment, " "), "\t")
			switch fields[0] {
			case "finished", "stopped":
				if columns == nil {
					return MoveLog{}, lineErr(number, "the log ends before its columns line")
				}
				footer, err := parseMoveLogFooter(fields)
				if err != nil {
					if last && cutOff {
						result.Warnings = append(result.Warnings, fmt.Sprintf("line %d is cut off: %v", number, err))
						continue
					}
					return MoveLog{}, lineErr(number, "%v", err)
				}
				result.Footer = &footer
				result.State = MoveLogState(fields[0])
				continue
			}
			if columns != nil {
				// A header line after the columns line is not part of v1 or v2.
				return MoveLog{}, lineErr(number, "unexpected header line %q after the columns line", fields[0])
			}
			if err := result.setHeader(fields, &columns); err != nil {
				return MoveLog{}, lineErr(number, "%v", err)
			}
			continue
		}
		if columns == nil {
			return MoveLog{}, lineErr(number, "move line before the columns line")
		}
		entry, err := parseMoveLogEntry(line, len(columns))
		if err != nil {
			if last && cutOff {
				// The run stopped while writing this line; the move itself
				// completed, but its paths cannot be trusted.
				result.Warnings = append(result.Warnings, fmt.Sprintf("line %d is cut off and was not read: %v", number, err))
				continue
			}
			return MoveLog{}, lineErr(number, "%v", err)
		}
		entry.Line = number
		result.Moves = append(result.Moves, entry)
	}
	if columns == nil {
		return MoveLog{}, fmt.Errorf("move log %q has no columns line", path)
	}
	if result.Folder == "" {
		return MoveLog{}, fmt.Errorf("move log %q has no folder line", path)
	}
	if result.Footer != nil && result.Footer.Moved != len(result.Moves) {
		result.Warnings = append(result.Warnings, fmt.Sprintf("the footer says %d moves, but the log lists %d", result.Footer.Moved, len(result.Moves)))
	}
	return result, nil
}

func (log *MoveLog) setHeader(fields []string, columns *[]string) error {
	key := fields[0]
	values := fields[1:]
	value := strings.Join(values, "\t")
	switch key {
	case "started":
		started, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return fmt.Errorf("start time %q is not valid", value)
		}
		log.Started = started
	case "folder":
		folder, err := parseMoveLogPath(value)
		if err != nil {
			return fmt.Errorf("folder: %v", err)
		}
		log.Folder = folder
	case "plan":
		log.Fingerprint = value
	case "planned moves":
		planned, err := strconv.Atoi(value)
		if err != nil || planned < 0 {
			return fmt.Errorf("planned moves %q is not a count", value)
		}
		log.PlannedMoves = planned
	case "columns":
		for version, known := range moveLogColumns {
			if strings.Join(values, "\t") == strings.Join(known, "\t") {
				log.Version = version
				*columns = known
				return nil
			}
		}
		return fmt.Errorf("unsupported columns %q; this version of Switch Library Manager cannot read this log", strings.Join(values, ", "))
	default:
		// Other header lines carry information this reader does not need.
	}
	return nil
}

func parseMoveLogEntry(line string, columns int) (MoveLogEntry, error) {
	fields := strings.Split(line, "\t")
	if len(fields) != columns {
		return MoveLogEntry{}, fmt.Errorf("expected %d columns, found %d", columns, len(fields))
	}
	moved, err := time.Parse(time.RFC3339, fields[0])
	if err != nil {
		return MoveLogEntry{}, fmt.Errorf("time %q is not valid", fields[0])
	}
	if strings.TrimSpace(fields[1]) == "" {
		return MoveLogEntry{}, errors.New("the category is empty")
	}
	source, err := parseMoveLogPath(fields[2])
	if err != nil {
		return MoveLogEntry{}, fmt.Errorf("source: %v", err)
	}
	destination, err := parseMoveLogPath(fields[3])
	if err != nil {
		return MoveLogEntry{}, fmt.Errorf("destination: %v", err)
	}
	entry := MoveLogEntry{Time: moved, Category: fields[1], Source: source, Destination: destination}
	if columns == 5 {
		size, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil || size < 0 {
			return MoveLogEntry{}, fmt.Errorf("size %q is not a byte count", fields[4])
		}
		entry.Size, entry.HasSize = size, true
	}
	return entry, nil
}

// parseMoveLogPath undoes logPath: a value starting with a double quote is
// Go-quoted. The path must be absolute and clean.
func parseMoveLogPath(value string) (string, error) {
	path := value
	if strings.HasPrefix(value, `"`) {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return "", fmt.Errorf("quoted path %s is not valid", value)
		}
		path = unquoted
	}
	if path == "" {
		return "", errors.New("the path is empty")
	}
	if strings.ContainsRune(path, 0) {
		return "", errors.New("the path contains a NUL character")
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%q is not a full path", path)
	}
	if filepath.Clean(path) != path {
		return "", fmt.Errorf("%q is not a clean path", path)
	}
	return path, nil
}

// parseMoveLogFooter reads "finished<TAB>time<TAB>moved N of M" and
// "stopped<TAB>time<TAB>moved N of M<TAB>error".
func parseMoveLogFooter(fields []string) (MoveLogFooter, error) {
	want := 3
	if fields[0] == "stopped" {
		want = 4
	}
	if len(fields) != want {
		return MoveLogFooter{}, fmt.Errorf("the %s line has %d fields, expected %d", fields[0], len(fields), want)
	}
	ended, err := time.Parse(time.RFC3339, fields[1])
	if err != nil {
		return MoveLogFooter{}, fmt.Errorf("end time %q is not valid", fields[1])
	}
	footer := MoveLogFooter{Time: ended}
	if _, err := fmt.Sscanf(fields[2], "moved %d of %d", &footer.Moved, &footer.Planned); err != nil ||
		fields[2] != fmt.Sprintf("moved %d of %d", footer.Moved, footer.Planned) || footer.Moved < 0 || footer.Planned < footer.Moved {
		return MoveLogFooter{}, fmt.Errorf("%q is not a move count", fields[2])
	}
	if fields[0] == "stopped" {
		footer.Error = fields[3]
	}
	return footer, nil
}
