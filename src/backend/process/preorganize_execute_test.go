package process

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fixedPreOrganizeClock makes log names and lines predictable.
func fixedPreOrganizeClock(t *testing.T) time.Time {
	t.Helper()
	fixed := time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)
	previous := preOrganizeNow
	preOrganizeNow = func() time.Time { return fixed }
	t.Cleanup(func() { preOrganizeNow = previous })
	return fixed
}

func readLogLines(t *testing.T, path string) (comments, moves []string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			comments = append(comments, line)
		} else {
			moves = append(moves, line)
		}
	}
	return comments, moves
}

func dirEntries(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestExecutePreOrganizePlanMovesFilesWritesLogAndCleansOnlyInsideTheFolder(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "nested/deeper/new.nsp")
	f.update("0100000000020", "Owned Game", "owned-update.nsp", 65536)
	f.own("0100000000020")
	// Empty folders: one inside the compare folder, one beside it.
	inside := filepath.Join(f.root, "already-empty")
	beside := filepath.Join(filepath.Dir(f.root), "beside-empty")
	for _, folder := range []string{inside, beside} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	logFolder := t.TempDir()

	plan := f.mustBuild(preOrganizeOptions())
	result, err := ExecutePreOrganizePlan(plan, f.scanned, true, logFolder, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Moved != 2 || result.LogPath != filepath.Join(logFolder, "pre-organize-20261203-101500.log") {
		t.Fatalf("result = %#v", result)
	}
	for _, move := range plan.Moves {
		if _, err := os.Stat(move.Destination); err != nil {
			t.Fatalf("missing %q after move: %v", move.Destination, err)
		}
		if _, err := os.Lstat(move.Source); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("source %q still there: %v", move.Source, err)
		}
	}

	comments, moves := readLogLines(t, result.LogPath)
	wantComments := []string{
		"# Switch Library Manager pre-organize",
		"# started\t2026-12-03T10:15:00Z",
		"# folder\t" + f.root,
		"# plan\t" + plan.Fingerprint,
		"# planned moves\t2",
		"# columns\ttime\tcategory\tsource\tdestination\tsize",
		"# finished\t2026-12-03T10:15:00Z\tmoved 2 of 2",
	}
	if strings.Join(comments, "\n") != strings.Join(wantComments, "\n") {
		t.Fatalf("log comments:\n%s", strings.Join(comments, "\n"))
	}
	if len(moves) != 2 {
		t.Fatalf("log moves: %q", moves)
	}
	for i, move := range plan.Moves {
		want := strings.Join([]string{"2026-12-03T10:15:00Z", string(move.Category), move.Source, move.Destination, "9"}, "\t")
		if moves[i] != want {
			t.Fatalf("log line %d = %q, want %q", i, moves[i], want)
		}
	}

	// Empty folders inside the compare folder are gone; the folder itself,
	// its parent and anything beside it are kept.
	for _, gone := range []string{filepath.Join(f.root, "nested"), inside} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q was not removed: %v", gone, err)
		}
	}
	for _, kept := range []string{f.root, beside, f.library} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("%q was removed: %v", kept, err)
		}
	}
	// The scan model follows the moves.
	game := f.scanned.TitlesMap["0100000000010"]
	if filepath.Join(game.File.ExtendedInfo.BaseFolder, game.File.ExtendedInfo.FileName) != plan.Moves[0].Destination {
		t.Fatalf("scan model not updated: %#v", game.File.ExtendedInfo)
	}
}

func TestExecutePreOrganizePlanKeepsEmptyFoldersWhenNotAsked(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "nested/new.nsp")
	plan := f.mustBuild(preOrganizeOptions())
	if _, err := ExecutePreOrganizePlan(plan, f.scanned, false, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "nested")); err != nil {
		t.Fatalf("empty folder removed without being asked: %v", err)
	}
}

func TestExecutePreOrganizePlanLogsOnlyCompletedMovesWhenItStops(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	f.update("0100000000010", "New Game", "update.nsp", 65536)
	f.dlc("0100000000010", "New Game", "0100000000011001", "dlc.nsp")
	plan := f.mustBuild(preOrganizeOptions())
	if len(plan.Moves) != 3 {
		t.Fatalf("moves = %#v", plan.Moves)
	}
	// The second file disappears between preview and run.
	if err := os.Remove(plan.Moves[1].Source); err != nil {
		t.Fatal(err)
	}
	logFolder := t.TempDir()

	result, err := ExecutePreOrganizePlan(plan, f.scanned, true, logFolder, nil)
	if err == nil || !strings.Contains(err.Error(), plan.Moves[1].Source) {
		t.Fatalf("err = %v", err)
	}
	if result.Moved != 1 || result.LogPath == "" {
		t.Fatalf("result = %#v", result)
	}
	comments, moves := readLogLines(t, result.LogPath)
	if len(moves) != 1 || !strings.HasSuffix(moves[0], "\t"+plan.Moves[0].Source+"\t"+plan.Moves[0].Destination+"\t9") {
		t.Fatalf("log moves: %q", moves)
	}
	footer := comments[len(comments)-1]
	if !strings.HasPrefix(footer, "# stopped\t2026-12-03T10:15:00Z\tmoved 1 of 3\t") || strings.Count(footer, "\n") != 0 {
		t.Fatalf("footer = %q", footer)
	}
	// The unmoved third file stays where it was.
	if _, err := os.Stat(plan.Moves[2].Source); err != nil {
		t.Fatalf("third file moved after the stop: %v", err)
	}
}

func TestExecutePreOrganizePlanRefusesBadPlansWithoutWritingALog(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	plan := f.mustBuild(preOrganizeOptions())
	logFolder := t.TempDir()

	conflicted := plan
	conflicted.Conflicts = []OrganizationConflict{{Destination: plan.Moves[0].Destination, Reason: "test"}}
	var conflicts *OrganizationConflictsError
	if _, err := ExecutePreOrganizePlan(conflicted, f.scanned, true, logFolder, nil); !errors.As(err, &conflicts) {
		t.Fatalf("conflict err = %v", err)
	}

	outside := plan
	outside.Moves = append([]PreOrganizeMove{}, plan.Moves...)
	outside.Moves[0].Destination = filepath.Join(f.library, "escaped.nsp")
	if _, err := ExecutePreOrganizePlan(outside, f.scanned, true, logFolder, nil); err == nil || !strings.Contains(err.Error(), "outside the compare folder") {
		t.Fatalf("outside err = %v", err)
	}

	relativeRoot := plan
	relativeRoot.Root = "downloads"
	if _, err := ExecutePreOrganizePlan(relativeRoot, f.scanned, true, logFolder, nil); err == nil {
		t.Fatal("relative compare folder accepted")
	}
	if _, err := ExecutePreOrganizePlan(plan, f.scanned, true, "logs", nil); err == nil {
		t.Fatal("relative log folder accepted")
	}

	empty := PreOrganizePlan{Root: f.root}
	if result, err := ExecutePreOrganizePlan(empty, f.scanned, true, logFolder, nil); err != nil || result != (PreOrganizeResult{}) {
		t.Fatalf("empty plan: %#v, %v", result, err)
	}

	if names := dirEntries(t, logFolder); len(names) != 0 {
		t.Fatalf("logs written for refused plans: %v", names)
	}
	if _, err := os.Stat(plan.Moves[0].Source); err != nil {
		t.Fatalf("file moved by a refused plan: %v", err)
	}
}

func TestExecutePreOrganizePlanNeverOverwritesALog(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "new.nsp")
	plan := f.mustBuild(preOrganizeOptions())
	logFolder := t.TempDir()
	existing := filepath.Join(logFolder, "pre-organize-20261203-101500.log")
	if err := os.WriteFile(existing, []byte("earlier run\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := ExecutePreOrganizePlan(plan, f.scanned, false, logFolder, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.LogPath != filepath.Join(logFolder, "pre-organize-20261203-101500-2.log") {
		t.Fatalf("log path = %q", result.LogPath)
	}
	if content, err := os.ReadFile(existing); err != nil || string(content) != "earlier run\n" {
		t.Fatalf("earlier log changed: %q, %v", content, err)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := createMoveLog(missing, "pre-organize", preOrganizeNow()); err == nil {
		t.Fatal("log created in a missing folder")
	}
}

func TestPreOrganizeLogPathQuotesOnlyPathsThatWouldBreakALine(t *testing.T) {
	if got := logPath("/games/a b [v0].nsp"); got != "/games/a b [v0].nsp" {
		t.Fatalf("plain path = %q", got)
	}
	if got := logPath("/games/a\tb\n.nsp"); got != `"/games/a\tb\n.nsp"` {
		t.Fatalf("quoted path = %q", got)
	}
	if got := oneLine("a\nb\tc\rd"); got != "a b c d" {
		t.Fatalf("oneLine = %q", got)
	}
}

func TestPreOrganizeLogQuotesPathsWithTabsAndKeepsFiveColumns(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "odd\tname.nsp")
	plan := f.mustBuild(preOrganizeOptions())
	result, err := ExecutePreOrganizePlan(plan, f.scanned, false, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, moves := readLogLines(t, result.LogPath)
	if len(moves) != 1 {
		t.Fatalf("log moves: %q", moves)
	}
	fields := strings.Split(moves[0], "\t")
	if len(fields) != 5 {
		t.Fatalf("fields = %q", fields)
	}
	source, err := strconv.Unquote(fields[2])
	if err != nil || source != plan.Moves[0].Source {
		t.Fatalf("quoted source %q unquotes to %q, %v", fields[2], source, err)
	}
	if fields[3] != plan.Moves[0].Destination || fields[4] != "9" {
		t.Fatalf("destination and size = %q, %q", fields[3], fields[4])
	}
}

func TestPreOrganizeLogIsReadBackAsV2WithSizes(t *testing.T) {
	fixedPreOrganizeClock(t)
	f := newPreOrganizeFixture(t)
	f.base("0100000000010", "New Game", "odd\tname.nsp")
	f.update("0100000000020", "Owned Game", "owned-update.nsp", 65536)
	f.own("0100000000020")
	plan := f.mustBuild(preOrganizeOptions())
	result, err := ExecutePreOrganizePlan(plan, f.scanned, false, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ParseMoveLog(result.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if log.Version != 2 || log.Folder != f.root || log.Fingerprint != plan.Fingerprint || log.State != MoveLogFinished || len(log.Warnings) != 0 || len(log.Moves) != len(plan.Moves) {
		t.Fatalf("log = %#v", log)
	}
	for i, move := range plan.Moves {
		got := log.Moves[i]
		if got.Source != move.Source || got.Destination != move.Destination || got.Category != string(move.Category) || !got.HasSize || got.Size != move.SourceSize {
			t.Fatalf("move %d = %#v, want %#v", i, got, move)
		}
	}
}
