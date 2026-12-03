# Pre-organize

Pre-organize arranges a folder outside your library, such as a download folder, the way Organize would arrange the library. It is on the GUI **Compare** tab, after you compare a folder.

Files are only moved and renamed **inside the compared folder**. Nothing is copied into the library, nothing leaves the folder, and no file is deleted. Folders left empty are removed only if you tick the option in the preview; it is off by default.

## What moves where

Each game in the folder is checked against the loaded library:

| In the folder | Result |
|---|---|
| A base game that is not in the library, with its updates and DLC | Organized at the top of the folder, like a new library game. |
| A base game that is already in the library | Left where it is. |
| Updates or DLC for a game the library has, whether or not its base is also in the folder | Organized into `_Updates only/`. |
| Updates or DLC for a game whose base is in neither the folder nor the library | Organized into `_No base game/` when `organization.process_when_missing_base_game` is on; otherwise left where it is. |
| Duplicates, older updates, split update/DLC files, unsupported and unrecognized files | Left where they are. |

A game counts as being in the library only if its base game is there. A game the library has only updates or DLC for is a new game.

A file that holds a base game together with updates or DLC moves as one file, with its base game.

For example, with a folder per game, the folder template `{TITLE_NAME} [{TITLE_ID}]`, the file template `{TITLE_NAME} ({DLC_NAME}) [{TITLE_ID}][v{VERSION}]` and `Updates` as both the updates and the DLC folder, a download folder could end up like this:

```text
Downloads/
  New Game [0100000000010000]/
    New Game [0100000000010000][v0].nsp
    Updates/
      New Game [0100000000010800][v65536].nsp
  _Updates only/
    Owned Game [0100000000020000]/
      Updates/
        Owned Game [0100000000020800][v131072].nsp
  Owned Game [0100000000020000][v0].nsp      (already in library: left alone)
```

The leading underscore keeps `_Updates only` and `_No base game` at the top of the folder and marks them as made by Switch Library Manager. Running Pre-organize again on an arranged folder finds nothing to move.

## Settings it uses

Pre-organize uses the library's `organization` settings and has no naming options of its own: the folder and file templates, `create_folder_per_game`, `rename_files`, `updates_folder`, `dlc_folder`, `allow_unicode_file_names`, `include_base_type`, `process_when_missing_base_game` and your game name overrides. See the [settings reference](settings.md) and the [naming template guide](naming.md).

- At least one of `rename_files` and `create_folder_per_game` must be on.
- `updates_folder` and `dlc_folder` must be relative folder names, so files stay inside the compared folder.
- `move_scan_files_to_library`, `delete_old_update_files` and `delete_empty_folders` are ignored. The preview's checkbox decides about empty folders.

## Safety

- **Preview first.** Pre-organize scans the folder and shows every planned move grouped by kind, with paths relative to the folder, and counts what stays where it is. Nothing moves until you select **Move N files**.
- **A library folder must be set.** Without `paths.library_folder`, Pre-organize refuses to run: every game would look new.
- **Library folders are refused.** If the folder is a library or scan folder, lies inside one or contains one, Pre-organize is not offered. The preview shows both paths ("Your library: … · This folder: …"), so a library folder that points somewhere else is easy to spot.
- **A folder that looks like a library needs a confirmation.** When the folder holds at least 10 base games and most of them already sit in a folder named with their title ID (such as `Name [0100…000]/`), the preview warns that it looks like an organized library. **Move N files** stays off until you tick **I know this is not my library**. Cancelling clears the tick.
- **Conflicts block the whole run.** If two files would get the same name, or a destination already exists, the conflicts are listed and nothing is moved. Rename or remove the files, then preview again.
- **The folder must not change after the preview.** The folder is scanned again before anything moves. If the plan differs from the preview, for example because a file was added, nothing is moved and you are asked to preview again.
- **Nothing is overwritten.** A destination that appears during the run stops it.

## Move log

Every run that moves files writes a new log, `pre-organize-YYYYMMDD-HHMMSS.log`, next to `slm.log`. On macOS that is `~/Library/Application Support/Switch Library Manager`; on Windows and Linux it is the app folder. Select **Show log in folder** after a run to open it.

The log is tab-separated text:

```text
# Switch Library Manager pre-organize
# started	2026-12-03T10:15:00+01:00
# folder	/Users/me/Downloads
# plan	<fingerprint>
# planned moves	2
# columns	time	category	source	destination	size
2026-12-03T10:15:01+01:00	new_game	/Users/me/Downloads/new.nsp	/Users/me/Downloads/New Game [0100000000010000]/New Game [0100000000010000][v0].nsp	272629760
2026-12-03T10:15:01+01:00	updates_only	/Users/me/Downloads/upd.nsp	/Users/me/Downloads/_Updates only/Owned Game [0100000000020000]/Updates/Owned Game [0100000000020800][v131072].nsp	52428800
# finished	2026-12-03T10:15:01+01:00	moved 2 of 2
```

The category is `new_game`, `updates_only` or `no_base` (and `undo` in an undo log); the size is the file's size in bytes when the plan was made. A line is written as soon as each file has moved, so if a run stops, the log lists exactly the files that did move and ends with `# stopped`, the count and the error. A log without a `# finished` or `# stopped` line was cut short, for example by a crash; its move lines are still valid. A path that contains a tab or line break is written in double quotes with Go-style escapes.

There are two versions of the format, told apart by the `# columns` line:

| Version | Columns after `# columns` | Written by |
|---|---|---|
| 1 | time, category, source, destination | Pre-organize before the size column was added |
| 2 | time, category, source, destination, size | Pre-organize and Undo now |

Both versions can be undone, and version 1 stays supported. Version 1 logs have no sizes, so undo cannot tell whether a file was replaced by another one with the same name; it still checks that the file is there, is a regular file and that its original path is free.

Undo logs (`undo-YYYYMMDD-HHMMSS.log`) use the same format, start with `# Switch Library Manager undo` and add an `# undoes` line naming the log they undid.

## Undo

The **Pre-organize history** on the **Compare** tab lists the pre-organize and undo logs next to `slm.log`, newest first, with their folder, number of moves and whether they finished. Select **Undo…** on a pre-organize run to preview its undo. Undo works only from the paths in the log; it does not scan the folder or use the naming settings.

The preview sorts every logged move into one of these groups:

| Group | Meaning |
|---|---|
| Will be moved back | The file is still where the run put it (with the logged size, for version 2 logs) and its original path is free. |
| Skipped: no longer where the log put it | The file was moved or deleted since. |
| Skipped: the original path is in use | Something is at the original path, or a file sits where one of its folders should be. Nothing is overwritten. |
| Skipped: changed since | The file has a different size, is no longer a regular file, or the move only changed letter case. |
| Already at the original path | Nothing needs moving, for example a case-only rename on a drive that ignores case. |

Moves are undone last move first. If the run moved a file twice, the second move is undone before the first; when the later one is skipped, so is the earlier one. Select **Move N files back** to run it.

- **The folder must be available.** If the log's folder is missing, for example because its drive is not connected, the undo is refused rather than listing every file as missing. A log that names a path outside its folder is refused too.
- **Each file is checked again right before it moves.** A file that changed after the preview is skipped and listed in the result. If the files to move back are no longer the ones previewed, nothing moves and you are asked to preview again.
- **Empty folders.** With **Delete empty folders created by this run** ticked, folders the run moved files into are removed once they are empty, deepest first, but never the logged folder itself or anything outside it. A folder that holds only `.DS_Store` files, or `._name` files whose `name` is gone, counts as empty; those leftovers are removed with it.
- **Each undo is logged** in its own `undo-*.log`, so you can see what it moved back. Undoing an undo is not supported.
- **The original log is never changed.** When an undo gets to the end, also when some files were skipped, it writes a marker file next to the log, `<log name>.undone`, and the run shows as undone. It cannot be undone again. The marker is plain text with the time, the undo log's name and the counts of files moved back, skipped and not planned. If an undo stops on an error, no marker is written: preview it again to move the rest back.
- **The library.** If the log's folder overlaps a library or scan folder, the preview says so. After the undo, the saved library list is cleared and you are asked to rescan.

## Notes

- Hidden files and folders, those whose names start with `.`, are skipped when a folder or the library is scanned. This includes the `._` files macOS creates on non-Apple drives: they are 4 KB metadata files, but their names copy the real file's name, title ID included, so earlier versions took them for games. Generated folder and file names never start with `.` or `_`, so nothing Switch Library Manager creates is hidden.

- Moved files are read again on the next scan or comparison, because the scan cache is keyed by path. With many large files, the first comparison after a pre-organize takes longer.
- The library and its saved scan are not changed. Compare the folder again later to see what is still new.
