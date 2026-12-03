# Plan: Undo from move log + pre-organize incident fixes

Fork only. Continue on branch `feature/pre-organize` (it is not merged to `master`; keep it that way until this plan
is done and verified).

## Background: the incident (2026-12-03)

Pre-organize was run on the owner's real library `/Volumes/<external drive>/…/Library` (exFAT/NTFS external drive).
A read-only inspection afterwards showed **nothing was deleted**, but the library is in a mixed state:

1. **~800 new game folders** named `Name - [ID]` were created next to the existing `Name [ID]` folders; base games moved
   into the new folders, while `.nfo` files and many real updates stayed in the old ones.
2. **macOS AppleDouble files (`._*`) were treated as Switch content.** The library holds ~980 `._*` files whose names
   contain a title ID (macOS creates them on non-APFS/HFS+ drives). They were identified via the filename fallback in
   `db.getGameMetadata`. 317 of them were moved and renamed **without** the `._` prefix: they are now 4096-byte fake
   files with real-looking names (14 base, 124 update, 179 DLC). In those cases the real file was treated as a duplicate
   and left in the old folder. Every fake still has a real file with the same title ID in the library.
3. **9 hidden folders**: for fake base games the title name came from the filename (`._DRAGON QUEST TREASURES`);
   sanitizing removed `_` and produced `.DRAGON QUEST TREASURES - [ID]`, hidden in Finder.
4. **Pre-organize ran on the library at all**: the log marks the games `new_game`, i.e. the comparison believed they
   were not in the library, and `process.FolderOverlaps` did not block it. The overlap code itself looks correct, so
   the likely cause is that the configured `paths.library_folder` (or the loaded library) is not this folder.
   Must be confirmed (step 7).

Example from the log (tab-separated): `time  category  source  destination`
```
new_game  .../Library/Razion EX [010032B013CE4000]/Razion EX [010032B013CE4000].nsp
          -> .../Library/Razion EX - [010032B013CE4000]/Razion EX [010032B013CE4000][v0].nsp      (272 MB, real)
new_game  .../Library/Razion EX [010032B013CE4000]/Updates/Razion_EX_eShop_NSW-FLY/._Razion EX [010032B013CE4800] [v65536].nsp
          -> .../Library/Razion EX - [010032B013CE4000]/Updates/Razion EX [010032B013CE4800][v65536].nsp  (4 KB, fake)
```

The owner's library must not be organized/pre-organized again until steps 1–10 are done. The real undo of the incident
is step 11.

## Compatibility guarantee for the incident log (must hold in every step)

The owner's existing incident log is a **v1 log** (4 columns, written by the current `ExecutePreOrganizePlan`) and is
the only record of the moves. Nothing in this plan may make it unusable:

1. **Back it up before any code changes.** The owner copies the incident `pre-organize-*.log` (from
   `~/Library/Application Support/Switch Library Manager/`) to `<repo>/build/incident/` (gitignored: the repo is
   public and the log contains the owner's file names) **and** to a second place outside the repo. The original in the
   app data folder is never edited, renamed or moved by any step; undo only adds a `.undone` sidecar next to it.
2. **Parser before writer.** The v1 parser (step 1) is written and tested before the log writer changes (step 2).
   v1 support is permanent, not a migration: never drop it.
3. **v1 golden fixture.** A committed synthetic fixture with exactly the current v1 header lines
   (`# Switch Library Manager pre-organize`, `# started`, `# folder`, `# plan`, `# planned moves`,
   `# columns\ttime\tcategory\tsource\tdestination`), v1 move lines incl. Go-quoted paths and paths with `._`,
   spaces, `[`, `]`, `:` and ` - `, and the `# finished` footer. Generate it with the **current** writer code
   (before step 2) so it is byte-identical to real v1 output.
4. **Local real-log test.** A test that parses `build/incident/*.log` when present (skipped when absent, so CI and
   other machines are unaffected) and asserts: parses without error, number of moves equals the footer's
   `moved N of M`, every source/destination is an absolute path under the log's `# folder`.
5. **Undo does not depend on scanning or naming.** Undo works purely from the paths in the log. The scanner change
   (`._*` ignored, step 8) and the naming change (no leading dot, step 9) must not be used by the undo code path, so the
   fake 4 KB files and the hidden `.Name - [ID]` folders are moved back by path regardless.
6. **Read-only first contact.** The first time the new code touches the real log is the preview (dry run) in step 11,
   which changes nothing. Run only after the owner reviewed the preview.

## Undo design (agreed)

- Source of truth: the move logs written by `ExecutePreOrganizePlan` (`process/preorganize_execute.go`) into the app
  data folder: header lines starting with `#` (`started`, `folder`, `plan`, `planned moves`, `columns`), then one line per
  **completed** move `time\tcategory\tsource\tdestination` (paths Go-quoted when they contain tab/newline, see `logPath`),
  then a `# finished` or `# stopped` footer. A log without footer (crash) is still valid: every line is a completed move.
- Undo = the log's moves in **reverse order**, each `destination -> source`.
- **Preview first** (dry run), then explicit confirmation, then run.
- Per line, classify:
  - `ready`: destination exists (and matches the logged size, when the log has sizes) and the source path is free.
  - `missing`: destination no longer exists (moved/deleted since) -> skipped.
  - `occupied`: something already exists at the source path -> skipped, **never overwritten**.
  - `changed`: destination exists but size differs from the log (v2 logs only) -> skipped.
- **Partial undo allowed**: skipped lines are listed with reasons; all `ready` lines are undone.
- Recreate missing source parent folders. Reuse the existing safe move (`moveOrganizationFile` / `moveFile`:
  no overwrite, cross-volume copy+verify fallback).
- The undo writes its **own log** (`undo-YYYYMMDD-HHMMSS.log`, same format, category `undo`), so it is traceable.
- Mark the original log as undone with a sidecar file `<log>.undone` (contains the undo log name and time). A log with a
  sidecar shows as "undone" and cannot be undone again (the undo log itself could be, later).
- Optional checkbox "Delete empty folders created by this run" (off by default): only folders that are destination
  parents in the log, deepest first, never the log's root folder or above it. A folder counts as empty if it contains
  only `.DS_Store` and/or `._*` files whose main file does not exist next to them; those may be removed with it.
  Anything else in the folder -> keep the folder.
- Logs are selected **by name from the app data folder only** (no arbitrary file paths from the frontend).

## Steps (one commit each)

### 0. Back up the incident log (owner)
- See compatibility guarantee 1. Do not start step 1 before the log is in `build/incident/`.


### 1. Log parser, v1 first (`src/backend/process`)
- `ParseMoveLog(path) (MoveLog, error)`: header fields, moves (with optional size), footer state
  (`finished` / `stopped` / `incomplete`). Accept v1 (4 columns, owner's existing log) and v2 (5 columns) via the
  `# columns` line; reject unknown formats with a clear error. Unquote Go-quoted paths.
- First commit the v1 golden fixture generated by the current writer, and the local real-log test (see
  compatibility guarantee 3 and 4).
- Tests: v1, v2, quoted paths, missing footer, stopped footer, malformed lines (error with line number), empty log.

### 2. Log format v2 (`src/backend/process`)
- Add a `size` column: `# columns\ttime\tcategory\tsource\tdestination\tsize` (bytes of the moved file, from the plan's
  `SourceSize`). Keep everything else identical.
- Tests: v2 lines written; quoting unchanged; the v1 golden fixture and the local real-log test (step 1) still pass.

### 3. Undo planner (`src/backend/process`)
- `BuildUndoPlan(log MoveLog) UndoPlan`: reverse order, classification above, counts per class, fingerprint
  (hash of the ready pairs, like the pre-organize fingerprint).
- Detect a source path claimed twice within the log (a file moved twice) and undo in the correct reverse chain.
- Tests in temp dirs: all ready; missing; occupied; size changed (v2); moved-twice chain; nothing outside the paths in
  the log is touched.

### 4. Undo executor (`src/backend/process`)
- `ExecuteUndoPlan(plan, logFolder, deleteEmptyFolders, progress) (UndoResult, error)`: re-checks each line right before
  moving (state may change between preview and run), writes the undo log (header incl. original log name + footer),
  writes the `.undone` sidecar at the end (also after a partial undo; it records the counts), optional empty-folder
  cleanup as defined above.
- Tests: full undo restores the exact original tree (compare file list + sizes before pre-organize and after undo);
  partial undo; interrupted run leaves a valid undo log; sidecar prevents a second undo; empty-folder rule with
  `._*`/`.DS_Store` leftovers; a folder with any other file is kept.

### 5. GUI bindings (`src/backend/app`)
- `ListMoveLogs() ([]MoveLogInfo, error)`: name, kind (pre-organize/undo), started, folder, moves, footer state, undone.
- `PreviewUndo(logName string) (UndoPreview, error)`: parse + plan; returns counts, lists per class (relative paths for
  display) and fingerprint.
- `RunUndo(logName, fingerprint string, deleteEmptyFolders bool) (UndoResult, error)`: rebuild plan, refuse if the
  fingerprint differs ("the folder changed since the preview"), execute; hold `a.state.mu`; afterwards clear cached
  compare results and mark the library as needing a rescan (do not silently rescan a large library).
- Validate `logName` is a plain file name inside the app data folder.
- `wails generate module`.

### 6. Frontend (`src/frontend`)
- In the Compare tab a "History" section (or button "Undo pre-organize…"): table of logs (date, folder, moves, status).
- Undo preview: counts per class, expandable lists, the skipped reasons, checkbox "Delete empty folders created by
  this run" (off), Cancel / Undo. Confirmation text: files will be moved back, nothing is overwritten or deleted
  (except empty folders if ticked).
- Progress via `updateProgress`; result summary with the undo log name.
- Fixtures + headless UI tests (ready/partial/undone states).

### 8. Scanner: ignore AppleDouble and hidden files (`src/backend/db`)
- In `scanFolderWithWalker`, skip files whose name starts with `._` on **all** platforms (exFAT drives are shared with
  Windows/Linux too), and skip other dot-files (hidden files) as well. Today only `.DS_Store` on darwin is skipped.
- Skip hidden directories (name starting with `.`) when walking recursively.
- This also changes normal library scans (they currently count these files too): intended; note it in the commit.
- Tests: `._Game [ID][v0].nsp` and `.hidden.nsp` are ignored; real files next to them are found; a `.folder` is not
  descended into.

### 9. Naming + safety guards (`src/backend/process`, `src/backend/app`)
- Generated folder names and file stems must never start with `.`: strip leading dots (and leading `_`) after
  sanitization in `applyTemplate`; reject the name if it becomes empty (existing rule). Tests.
- Investigate why the overlap guard did not stop pre-organize on the library (compare the owner's
  `paths.library_folder`, scan folders and the folder that was pre-organized; check symlinks / `/Volumes` paths and
  `organizationPathKey`). If it is a code bug, fix it with a regression test. If it is configuration (library folder
  points elsewhere), add guards:
  - refuse pre-organize when `paths.library_folder` is empty or the library is not loaded;
  - show the configured library folder in the pre-organize confirmation ("Your library: …; this folder: …");
  - refuse when the compare folder itself looks like an organized library (e.g. the majority of base games are already
    in `Name [ID]`-style per-game folders) unless the user ticks an explicit "I know this is not my library" box.
- Owner check (not code): the folder name template that produced `Name - [ID]` (Settings -> Organization ->
  Folder name template) — confirm the intended template before the next pre-organize run.

### 10. Docs
- `docs/` page for Pre-organize: add "Undo", the log format (v1/v2), the `.undone` sidecar, and the `._` behaviour.
- README feature bullet.

### 11. Verify, then undo the incident on the real library
- `npm test`, `npm run test:coverage`, `npm run test:race`, `wails build`.
- Synthetic end-to-end test: pre-organize a temp copy with `._` files and dot-folders, undo, compare trees.
- Real undo (owner present): open History, select the incident's `pre-organize-*.log`, review the preview. Expected:
  almost all lines `ready`, no `occupied`. Any `missing`/`occupied` lines must be reviewed before running.
  Run with "Delete empty folders created by this run" ticked. Spot-check: `Razion EX [010032B013CE4000]` again holds
  the 272 MB base, `Razion EX - [010032B013CE4000]` is gone, the 4 KB fakes are back to their `._` names, the 9 hidden
  `.Name - [ID]` folders are gone. Then rescan the library.
- Only after that: pre-organize may be tested again, first on a **copy** of a download folder.

## Later
- Undo for library Organize (same log format, written by `OrganizeLibrary`).
- Clean-up tool for stray `._*` files on non-Apple drives (optional, with preview).
