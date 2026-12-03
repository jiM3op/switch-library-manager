package process

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// UndoClass says what undo will do with one logged move.
type UndoClass string

const (
	// UndoReady means the file is where the log put it, unchanged as far as
	// the log can tell, and its original path is free: it will be moved back.
	UndoReady UndoClass = "ready"
	// UndoMissing means the file is no longer where the log put it.
	UndoMissing UndoClass = "missing"
	// UndoOccupied means something is at the original path. It is never
	// overwritten.
	UndoOccupied UndoClass = "occupied"
	// UndoChanged means the file is there but differs from the log: another
	// size (logs with sizes only), or no longer a regular file.
	UndoChanged UndoClass = "changed"
	// UndoInPlace means the logged source and destination are the same file,
	// for example a change of letter case only that a case-insensitive drive
	// did not apply. Nothing needs moving.
	UndoInPlace UndoClass = "in_place"
)

// UndoItem is one logged move, seen backwards: undo moves From (where the log
// put the file) back to To (where it was before).
type UndoItem struct {
	// Line is the move's line in the log.
	Line     int
	Category string
	From     string
	To       string
	// Size is the logged size; HasSize is false for version 1 logs.
	Size    int64
	HasSize bool
	Class   UndoClass
	// Reason explains a class other than ready.
	Reason string
	// After is the line of a later move that took this file away from From
	// again, or 0. That move must be undone first for this one to run.
	After int
}

// UndoCounts counts the items per class.
type UndoCounts struct {
	Ready    int
	Missing  int
	Occupied int
	Changed  int
	InPlace  int
}

// UndoPlan lists a log's moves in the order undo runs them: last move first.
type UndoPlan struct {
	LogPath string
	Folder  string
	Items   []UndoItem
	Counts  UndoCounts
	// Fingerprint identifies the log and the ready moves, so a caller can
	// refuse to run a plan that differs from the one it showed.
	Fingerprint string
}

// undoPathState is what the plan expects at a path after the undo moves
// planned so far.
type undoPathState struct {
	exists bool
	size   int64
	line   int
}

// BuildUndoPlan classifies every move in log for undo, last move first. It
// only reads the file system. Each move is checked against the state the
// earlier undo moves of this plan leave behind, so a file moved twice in the
// log (A to B, later B to C) is moved back along the same chain (C to B, then
// B to A), and when a link of the chain is skipped, the rest of it is too.
//
// The log must name an existing folder, and every path in it must lie inside
// that folder; otherwise the whole log is refused. A folder that is gone, as
// when a drive is not connected, would make every move look missing.
func BuildUndoPlan(log MoveLog) (UndoPlan, error) {
	plan := UndoPlan{LogPath: log.Path, Folder: log.Folder, Items: make([]UndoItem, 0, len(log.Moves))}
	if !filepath.IsAbs(log.Folder) {
		return UndoPlan{}, fmt.Errorf("undo refused: the log's folder %q is not a full path", log.Folder)
	}
	info, err := os.Stat(log.Folder)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return UndoPlan{}, fmt.Errorf("undo refused: the folder %q is not available; connect its drive and try again", log.Folder)
		}
		return UndoPlan{}, fmt.Errorf("undo refused: open folder %q: %w", log.Folder, err)
	}
	if !info.IsDir() {
		return UndoPlan{}, fmt.Errorf("undo refused: %q is not a folder", log.Folder)
	}
	for _, move := range log.Moves {
		for _, path := range []string{move.Source, move.Destination} {
			inside, err := organizationPathWithin(log.Folder, path)
			if err != nil {
				return UndoPlan{}, fmt.Errorf("undo refused: check line %d: %w", move.Line, err)
			}
			if !inside || sameOrganizationPathKey(path, log.Folder) {
				return UndoPlan{}, fmt.Errorf("undo refused: line %d names a path outside the folder %q", move.Line, log.Folder)
			}
		}
	}

	state := map[string]undoPathState{}
	lookup := func(path string) (undoPathState, os.FileInfo, bool, error) {
		key, err := organizationPathKey(path)
		if err != nil {
			return undoPathState{}, nil, false, err
		}
		if planned, ok := state[key]; ok {
			return planned, nil, true, nil
		}
		return diskUndoLookup(path)
	}
	setState := func(path string, value undoPathState) {
		state[undoPathKey(path)] = value
	}

	// movedOnBy[i] is the index of the next move that took move i's file
	// away from its destination again, or -1.
	movedOnBy := make([]int, len(log.Moves))
	nextSource := map[string]int{}
	for index := len(log.Moves) - 1; index >= 0; index-- {
		movedOnBy[index] = -1
		if next, ok := nextSource[undoPathKey(log.Moves[index].Destination)]; ok {
			movedOnBy[index] = next
		}
		nextSource[undoPathKey(log.Moves[index].Source)] = index
	}

	for index := len(log.Moves) - 1; index >= 0; index-- {
		move := log.Moves[index]
		item := UndoItem{Line: move.Line, Category: move.Category, From: move.Destination, To: move.Source, Size: move.Size, HasSize: move.HasSize}
		if next := movedOnBy[index]; next >= 0 {
			item.After = log.Moves[next].Line
			// The file only comes back to From if the later move is undone
			// first; whatever is at From otherwise is not this file.
			if planned, ok := state[undoPathKey(item.From)]; !ok || !planned.exists || planned.line != log.Moves[next].Line {
				item.Class, item.Reason = UndoMissing, fmt.Sprintf("line %d moved this file on, and that move is not undone", log.Moves[next].Line)
				plan.Items = append(plan.Items, item)
				continue
			}
		}
		if err := classifyUndoItem(&item, lookup); err != nil {
			return UndoPlan{}, fmt.Errorf("check line %d: %w", move.Line, err)
		}
		if item.Class == UndoReady {
			from, _, _, _ := lookup(item.From)
			setState(item.From, undoPathState{line: item.Line})
			setState(item.To, undoPathState{exists: true, size: from.size, line: item.Line})
		}
		plan.Items = append(plan.Items, item)
	}
	for _, item := range plan.Items {
		switch item.Class {
		case UndoReady:
			plan.Counts.Ready++
		case UndoMissing:
			plan.Counts.Missing++
		case UndoOccupied:
			plan.Counts.Occupied++
		case UndoChanged:
			plan.Counts.Changed++
		case UndoInPlace:
			plan.Counts.InPlace++
		}
	}
	plan.Fingerprint = undoFingerprint(log, plan.Items)
	return plan, nil
}

func classifyUndoItem(item *UndoItem, lookup func(string) (undoPathState, os.FileInfo, bool, error)) error {
	from, fromInfo, fromPlanned, err := lookup(item.From)
	if err != nil {
		return err
	}
	if !from.exists {
		item.Class, item.Reason = UndoMissing, "the file is no longer at "+item.From
		if fromPlanned {
			item.Reason = fmt.Sprintf("line %d moves the file away from %s first", from.line, item.From)
		}
		return nil
	}
	if sameOrganizationPathKey(item.From, item.To) {
		to, toInfo, _, err := lookup(item.To)
		if err != nil {
			return err
		}
		if fromInfo != nil && toInfo != nil && os.SameFile(fromInfo, toInfo) && to.exists {
			item.Class, item.Reason = UndoInPlace, "the file is already at its original path"
			return nil
		}
		item.Class, item.Reason = UndoChanged, "the paths differ only in letter case; move this file back by hand"
		return nil
	}
	if fromInfo != nil && !fromInfo.Mode().IsRegular() {
		item.Class, item.Reason = UndoChanged, item.From+" is no longer a regular file"
		return nil
	}
	if item.HasSize && from.size != item.Size {
		item.Class, item.Reason = UndoChanged, fmt.Sprintf("the file is %d bytes, but the log recorded %d", from.size, item.Size)
		return nil
	}
	to, _, toPlanned, err := lookup(item.To)
	if err != nil {
		return err
	}
	if to.exists {
		item.Class, item.Reason = UndoOccupied, "something is already at "+item.To
		if toPlanned {
			item.Reason = fmt.Sprintf("line %d moves another file back to %s", to.line, item.To)
		}
		return nil
	}
	if blocker, err := undoParentBlocker(item.To); err != nil {
		return err
	} else if blocker != "" {
		item.Class, item.Reason = UndoOccupied, "a file is in the way at "+blocker
		return nil
	}
	item.Class = UndoReady
	return nil
}

// diskUndoLookup reports what is at path on disk now. A missing path, or one
// with a file where a parent folder should be, does not exist.
func diskUndoLookup(path string) (undoPathState, os.FileInfo, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return undoPathState{}, nil, false, nil
	}
	if err != nil {
		// A file where a parent folder should be also means "not here"; the
		// parent check reports it.
		if blocker, blockerErr := undoParentBlocker(path); blockerErr == nil && blocker != "" {
			return undoPathState{}, nil, false, nil
		}
		return undoPathState{}, nil, false, fmt.Errorf("inspect %q: %w", path, err)
	}
	return undoPathState{exists: true, size: info.Size()}, info, false, nil
}

// undoParentBlocker returns the nearest existing parent of path that is not a
// folder, or "" when the parents are folders or do not exist yet.
func undoParentBlocker(path string) (string, error) {
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err == nil {
			if info.IsDir() {
				return "", nil
			}
			return parent, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect %q: %w", parent, err)
		}
		if filepath.Dir(parent) == parent {
			return "", nil
		}
	}
}

// undoPathKey is organizationPathKey for paths already known to be absolute
// and clean, where it cannot fail.
func undoPathKey(path string) string {
	key, err := organizationPathKey(path)
	if err != nil {
		return path
	}
	return key
}

func sameOrganizationPathKey(left, right string) bool {
	leftKey, leftErr := organizationPathKey(left)
	rightKey, rightErr := organizationPathKey(right)
	return leftErr == nil && rightErr == nil && leftKey == rightKey
}

func undoFingerprint(log MoveLog, items []UndoItem) string {
	lines := []string{log.Path, log.Fingerprint, strconv.Itoa(len(log.Moves))}
	for _, item := range items {
		if item.Class == UndoReady {
			lines = append(lines, strconv.Itoa(item.Line)+"\x00"+item.From+"\x00"+item.To)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}
