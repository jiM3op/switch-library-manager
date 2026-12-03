package process

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const goldenV1MoveLog = "testdata/movelog/v1-golden.log"

// writeMoveLog writes text as a log file and returns its path.
func writeMoveLog(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pre-organize-20261203-101500.log")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// moveLogText builds a log in the format ExecutePreOrganizePlan writes, with
// the given column count (4 for v1, 5 for v2) and move lines.
func moveLogText(folder string, version int, moves ...string) string {
	columns := "# columns\ttime\tcategory\tsource\tdestination\n"
	if version == 2 {
		columns = "# columns\ttime\tcategory\tsource\tdestination\tsize\n"
	}
	text := "# Switch Library Manager pre-organize\n# started\t2026-12-03T10:15:00Z\n# folder\t" + logPath(folder) +
		"\n# plan\tabc\n# planned moves\t" + strconv.Itoa(len(moves)) + "\n" + columns
	for _, move := range moves {
		text += move + "\n"
	}
	return text
}

func moveLine(category, source, destination string, size ...string) string {
	return strings.Join(append([]string{"2026-12-03T10:15:01Z", category, logPath(source), logPath(destination)}, size...), "\t")
}

func TestParseMoveLogReadsTheV1GoldenFixture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture holds macOS paths, which are not absolute on Windows")
	}
	before := fileHash(t, goldenV1MoveLog)
	log, err := ParseMoveLog(goldenV1MoveLog)
	if err != nil {
		t.Fatal(err)
	}
	if fileHash(t, goldenV1MoveLog) != before {
		t.Fatal("parsing changed the log")
	}
	if log.Kind != "pre-organize" || log.Version != 1 || log.Folder != "/synthetic/downloads" || log.PlannedMoves != 5 ||
		log.Fingerprint != "d3658dd2ed347e6cbd82d58d149ccb59abf3d147102b2e802a405b00580de5f4" ||
		!log.Started.Equal(time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)) {
		t.Fatalf("header = %#v", log)
	}
	if log.State != MoveLogFinished || log.Footer == nil || log.Footer.Moved != 5 || log.Footer.Planned != 5 || len(log.Warnings) != 0 {
		t.Fatalf("footer = %#v %#v %v", log.State, log.Footer, log.Warnings)
	}
	if len(log.Moves) != 5 {
		t.Fatalf("moves = %#v", log.Moves)
	}
	root := "/synthetic/downloads/"
	want := []MoveLogEntry{
		{Line: 7, Category: "new_game", Source: root + "Razion EX [0100000000010000]/Razion EX [0100000000010000].nsp", Destination: root + "Razion EX - [0100000000010000]/Razion EX [0100000000010000][v0].nsp"},
		{Line: 8, Category: "new_game", Source: root + "Razion EX [0100000000010000]/Updates/Razion_EX_eShop_NSW-FLY/._Razion EX [0100000000010800] [v65536].nsp", Destination: root + "Razion EX - [0100000000010000]/Updates/Razion EX [0100000000010800][v65536].nsp"},
		{Line: 9, Category: "new_game", Source: root + "Razion EX [0100000000010000]/DLC: Extra - Pack [0100000000011001].nsp", Destination: root + "Razion EX - [0100000000010000]/Updates/Razion EX [0100000000011001][v0].nsp"},
		{Line: 10, Category: "new_game", Source: root + "odd\tname [0100000000030000].nsp", Destination: root + "Tab Game - [0100000000030000]/Tab Game [0100000000030000][v0].nsp"},
		{Line: 11, Category: "updates_only", Source: root + "Owned Game [0100000000020000]/Owned Game [0100000000020800][v131072].nsp", Destination: root + "_Updates only/Owned Game - [0100000000020000]/Updates/Owned Game [0100000000020800][v131072].nsp"},
	}
	for i, move := range log.Moves {
		if move.Line != want[i].Line || move.Category != want[i].Category || move.Source != want[i].Source || move.Destination != want[i].Destination ||
			move.HasSize || move.Size != 0 || !move.Time.Equal(time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)) {
			t.Fatalf("move %d = %#v, want %#v", i, move, want[i])
		}
	}
}

// TestParseMoveLogReadsLocalIncidentLogs checks the owner's real logs, kept
// out of the repository under <repo>/build/incident. It is skipped elsewhere.
// Failures name line numbers only, so no file names reach shared output.
func TestParseMoveLogReadsLocalIncidentLogs(t *testing.T) {
	logs, err := filepath.Glob(filepath.Join("..", "..", "..", "build", "incident", "*.log"))
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 {
		t.Skip("no local incident logs in build/incident")
	}
	for _, path := range logs {
		t.Run(filepath.Base(path), func(t *testing.T) {
			before := fileHash(t, path)
			log, err := ParseMoveLog(path)
			if err != nil {
				var lineErr *MoveLogLineError
				if errors.As(err, &lineErr) {
					t.Fatalf("line %d: %s", lineErr.Line, lineErr.Reason)
				}
				t.Fatal("the log cannot be read")
			}
			if fileHash(t, path) != before {
				t.Fatal("parsing changed the log")
			}
			if log.Footer == nil {
				t.Fatalf("the log has no footer (state %s)", log.State)
			}
			if len(log.Moves) != log.Footer.Moved {
				t.Fatalf("%d move lines, footer says %d", len(log.Moves), log.Footer.Moved)
			}
			prefix := log.Folder + string(filepath.Separator)
			for _, move := range log.Moves {
				if !strings.HasPrefix(move.Source, prefix) || !strings.HasPrefix(move.Destination, prefix) {
					t.Fatalf("line %d has a path outside the log's folder", move.Line)
				}
			}
			t.Logf("version %d, %s, %d moves", log.Version, log.State, len(log.Moves))
		})
	}
}

func TestParseMoveLogReadsV2SizesAndQuotedPaths(t *testing.T) {
	root := t.TempDir()
	odd := filepath.Join(root, "odd\tname\nhere.nsp")
	path := writeMoveLog(t, moveLogText(root, 2,
		moveLine("new_game", filepath.Join(root, "a.nsp"), filepath.Join(root, "A", "a.nsp"), "272629760"),
		moveLine("no_base", odd, filepath.Join(root, "_No base game", "b.nsp"), "0"),
	)+"# finished\t2026-12-03T10:15:02Z\tmoved 2 of 2\n")
	log, err := ParseMoveLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if log.Version != 2 || log.Folder != root || len(log.Moves) != 2 || log.State != MoveLogFinished {
		t.Fatalf("log = %#v", log)
	}
	if first := log.Moves[0]; !first.HasSize || first.Size != 272629760 || first.Source != filepath.Join(root, "a.nsp") {
		t.Fatalf("first = %#v", first)
	}
	if second := log.Moves[1]; second.Source != odd || !second.HasSize || second.Size != 0 || second.Category != "no_base" {
		t.Fatalf("second = %#v", second)
	}
}

func TestParseMoveLogReadsStoppedAndUnfinishedLogs(t *testing.T) {
	root := t.TempDir()
	move := moveLine("new_game", filepath.Join(root, "a.nsp"), filepath.Join(root, "A", "a.nsp"))
	base := moveLogText(root, 1, move)

	stopped, err := ParseMoveLog(writeMoveLog(t, base+"# stopped\t2026-12-03T10:15:02Z\tmoved 1 of 3\tmove \"x\": file exists\n"))
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != MoveLogStopped || stopped.Footer.Moved != 1 || stopped.Footer.Planned != 3 || stopped.Footer.Error != `move "x": file exists` {
		t.Fatalf("stopped = %#v %#v", stopped.State, stopped.Footer)
	}

	crashed, err := ParseMoveLog(writeMoveLog(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if crashed.State != MoveLogIncomplete || crashed.Footer != nil || len(crashed.Moves) != 1 || len(crashed.Warnings) != 0 {
		t.Fatalf("crashed = %#v", crashed)
	}

	// A crash in the middle of writing a line leaves it without a line break.
	cut, err := ParseMoveLog(writeMoveLog(t, base+"2026-12-03T10:15:02Z\tnew_game\t"+filepath.Join(root, "b")))
	if err != nil {
		t.Fatal(err)
	}
	if cut.State != MoveLogIncomplete || len(cut.Moves) != 1 || len(cut.Warnings) != 1 || !strings.Contains(cut.Warnings[0], "line 8 is cut off") {
		t.Fatalf("cut = %#v", cut)
	}
	cutFooter, err := ParseMoveLog(writeMoveLog(t, base+"# finished\t2026-12-03T10:1"))
	if err != nil || cutFooter.State != MoveLogIncomplete || len(cutFooter.Warnings) != 1 {
		t.Fatalf("cut footer = %#v, %v", cutFooter, err)
	}

	// Windows line endings, and a footer whose count disagrees.
	crlf, err := ParseMoveLog(writeMoveLog(t, strings.ReplaceAll(base+"# finished\t2026-12-03T10:15:02Z\tmoved 2 of 2\n", "\n", "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	if crlf.State != MoveLogFinished || len(crlf.Moves) != 1 || crlf.Moves[0].Destination != filepath.Join(root, "A", "a.nsp") ||
		len(crlf.Warnings) != 1 || !strings.Contains(crlf.Warnings[0], "footer says 2 moves, but the log lists 1") {
		t.Fatalf("crlf = %#v", crlf)
	}

	// A header-only log and unknown header lines are fine.
	empty, err := ParseMoveLog(writeMoveLog(t, strings.Replace(moveLogText(root, 2), "# plan", "# undoes\tsomething.log\n# plan", 1)+"# finished\t2026-12-03T10:15:02Z\tmoved 0 of 0\n"))
	if err != nil || len(empty.Moves) != 0 || empty.State != MoveLogFinished {
		t.Fatalf("empty = %#v, %v", empty, err)
	}
}

func TestParseMoveLogRejectsMalformedLogsWithTheLineNumber(t *testing.T) {
	root := t.TempDir()
	good := moveLine("new_game", filepath.Join(root, "a.nsp"), filepath.Join(root, "A", "a.nsp"))
	header := moveLogText(root, 1)
	cases := map[string]struct {
		text string
		line int
		want string
	}{
		"other file":            {"hello\n", 1, "not a Switch Library Manager move log"},
		"title without kind":    {"# Switch Library Manager \n", 1, "not a Switch Library Manager move log"},
		"move before columns":   {strings.Replace(header, "# columns", good+"\n# columns", 1), 6, "move line before the columns line"},
		"unknown columns":       {strings.Replace(header, "destination\n", "destination\tchecksum\n", 1), 6, "unsupported columns"},
		"bad start time":        {strings.Replace(header, "2026-12-03T10:15:00Z", "yesterday", 1), 2, "start time"},
		"relative folder":       {strings.Replace(header, logPath(root), "downloads", 1), 3, "not a full path"},
		"bad planned count":     {strings.Replace(header, "# planned moves\t0", "# planned moves\tmany", 1), 5, "not a count"},
		"too few columns":       {header + "2026-12-03T10:15:01Z\tnew_game\t" + filepath.Join(root, "a") + "\n", 7, "expected 4 columns, found 3"},
		"bad move time":         {header + strings.Replace(good, "2026-12-03T10:15:01Z", "soon", 1) + "\n", 7, "time \"soon\""},
		"empty category":        {header + strings.Replace(good, "new_game", " ", 1) + "\n", 7, "category is empty"},
		"relative source":       {header + moveLine("new_game", "a.nsp", filepath.Join(root, "A")) + "\n", 7, "source: \"a.nsp\" is not a full path"},
		"unclean destination":   {header + moveLine("new_game", filepath.Join(root, "a"), root+string(filepath.Separator)+".."+string(filepath.Separator)+"x") + "\n", 7, "is not a clean path"},
		"bad quoting":           {header + strings.Replace(good, logPath(filepath.Join(root, "a.nsp")), `"`+filepath.ToSlash(root)+`\q"`, 1) + "\n", 7, "quoted path"},
		"empty path":            {header + "2026-12-03T10:15:01Z\tnew_game\t\t" + filepath.Join(root, "a") + "\n", 7, "source: the path is empty"},
		"bad size":              {moveLogText(root, 2) + good + "\t-1\n", 7, "size \"-1\""},
		"header after columns":  {header + "# folder\t" + logPath(root) + "\n", 7, "unexpected header line \"folder\""},
		"bad footer":            {header + "# finished\t2026-12-03T10:15:02Z\tmoved all\n", 7, "is not a move count"},
		"footer count backward": {header + "# finished\t2026-12-03T10:15:02Z\tmoved 3 of 2\n", 7, "is not a move count"},
		"footer fields":         {header + "# stopped\t2026-12-03T10:15:02Z\tmoved 0 of 1\n", 7, "has 3 fields, expected 4"},
		"text after footer":     {header + "# finished\t2026-12-03T10:15:02Z\tmoved 0 of 0\n" + good + "\n", 8, "text after the end of the log"},
		"footer before columns": {"# Switch Library Manager pre-organize\n# finished\t2026-12-03T10:15:02Z\tmoved 0 of 0\n", 2, "ends before its columns line"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseMoveLog(writeMoveLog(t, test.text))
			var lineErr *MoveLogLineError
			if !errors.As(err, &lineErr) {
				t.Fatalf("err = %v", err)
			}
			if lineErr.Line != test.line || !strings.Contains(lineErr.Reason, test.want) {
				t.Fatalf("line %d %q, want line %d containing %q", lineErr.Line, lineErr.Reason, test.line, test.want)
			}
			if !strings.Contains(err.Error(), "line "+strconv.Itoa(test.line)+":") {
				t.Fatalf("message = %q", err.Error())
			}
		})
	}
}

func TestParseMoveLogRejectsFilesThatAreNotLogs(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"empty":      "",
		"blank":      "\n \n",
		"no columns": "# Switch Library Manager pre-organize\n# folder\t" + logPath(root) + "\n",
		"no folder":  "# Switch Library Manager pre-organize\n# columns\ttime\tcategory\tsource\tdestination\n",
	} {
		if _, err := ParseMoveLog(writeMoveLog(t, text)); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	if _, err := ParseMoveLog(filepath.Join(root, "missing.log")); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := ParseMoveLog(root); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("folder err = %v", err)
	}
}

func fileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(content)
}
