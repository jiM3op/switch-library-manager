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
- **Library folders are refused.** If the folder is a library or scan folder, lies inside one or contains one, Pre-organize is not offered.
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

The category is `new_game`, `updates_only` or `no_base`; the size is the file's size in bytes when the plan was made. Logs written before the size column was added have four columns. A line is written as soon as each file has moved, so if a run stops, the log lists exactly the files that did move and ends with `# stopped`, the count and the error. A path that contains a tab or line break is written in double quotes with escapes.

There is no undo yet. To put files back by hand, move each destination back to its source, starting from the last line.

## Notes

- Moved files are read again on the next scan or comparison, because the scan cache is keyed by path. With many large files, the first comparison after a pre-organize takes longer.
- The library and its saved scan are not changed. Compare the folder again later to see what is still new.
