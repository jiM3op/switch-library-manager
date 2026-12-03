package app

type Pair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type LocalLibraryData struct {
	LibraryData []LibraryTemplateData `json:"library_data"`
	Issues      []Pair                `json:"issues"`
	NumFiles    int                   `json:"num_files"`
}

type OrganizationResult struct {
	Status        string           `json:"status"`
	ConflictCount int              `json:"conflict_count"`
	Library       LocalLibraryData `json:"library"`
}

type SwitchTitle struct {
	Name        string `json:"name"`
	TitleId     string `json:"titleId"`
	Icon        string `json:"icon"`
	Region      string `json:"region"`
	ReleaseDate string `json:"release_date"`
	TitleMetadata
}

// TitleMetadata is optional catalog information shown in extra table columns.
// List values are sent as received; the frontend joins them for display.
type TitleMetadata struct {
	Publisher     string   `json:"publisher"`
	Genres        []string `json:"genres"`
	Languages     []string `json:"languages"`
	Players       int      `json:"players"`
	AgeRating     int      `json:"age_rating"`
	RatingContent []string `json:"rating_content"`
}

type LibraryTemplateData struct {
	Id      int    `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Dlc     string `json:"dlc"`
	TitleId string `json:"titleId"`
	Path    string `json:"path"`
	Icon    string `json:"icon"`
	Update  int    `json:"update"`
	Region  string `json:"region"`
	Type    string `json:"type"`
	// UpdateID is the title ID of the installed update, empty without one.
	UpdateID string `json:"update_id"`
	// FileSize is the base file's size in bytes; zero when it is unknown,
	// such as for split files.
	FileSize    int64  `json:"file_size"`
	ReleaseDate string `json:"release_date"`
	TitleMetadata
}

type ProgressUpdate struct {
	Curr    int    `json:"curr"`
	Total   int    `json:"total"`
	Message string `json:"message"`
}

type OrganizationPreview struct {
	RootFolder string                     `json:"root_folder"`
	Entries    []OrganizationPreviewEntry `json:"entries"`
}

type OrganizationPreviewEntry struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// FolderComparisonData is the Compare tab's result for one folder.
type FolderComparisonData struct {
	Folder   string                  `json:"folder"`
	Rows     []FolderComparisonRow   `json:"rows"`
	Summary  FolderComparisonSummary `json:"summary"`
	Overlaps []FolderOverlap         `json:"overlaps"`
	// NumFiles is the number of files found in the folder.
	NumFiles int `json:"num_files"`
}

// FolderComparisonRow is one base game found in the compared folder.
type FolderComparisonRow struct {
	// Status is "new" or "in_library".
	Status  string `json:"status"`
	Name    string `json:"name"`
	TitleId string `json:"titleId"`
	Icon    string `json:"icon"`
	Region  string `json:"region"`
	// Format is nsp, nsz, xci or xcz, or empty when unknown.
	Format string `json:"format"`
	// FileSize is in bytes; zero when unknown, such as for split files.
	FileSize int64  `json:"file_size"`
	Path     string `json:"path"`
	// LibraryPath is the library's copy, set only for "in_library" rows.
	LibraryPath  string `json:"library_path"`
	MultiContent bool   `json:"multi_content"`
	IsSplit      bool   `json:"is_split"`
}

// FolderComparisonSummary counts every file in the folder once.
type FolderComparisonSummary struct {
	BaseGames            int `json:"base_games"`
	New                  int `json:"new"`
	InLibrary            int `json:"in_library"`
	IgnoredUpdatesAndDLC int `json:"ignored_updates_dlc"`
	Skipped              int `json:"skipped"`
}

// FolderOverlap is a library or scan folder that overlaps the compared
// folder. Kind is "same", "inside" (the compared folder is inside it) or
// "contains" (it is inside the compared folder).
type FolderOverlap struct {
	Kind          string `json:"kind"`
	LibraryFolder string `json:"library_folder"`
}

// PreOrganizePreview is the plan PreviewPreOrganize shows before anything is
// moved. Paths are relative to Folder where they lie inside it.
type PreOrganizePreview struct {
	Folder string `json:"folder"`
	// Groups holds the moves by category, in the order new_game,
	// updates_only, no_base; empty categories are left out.
	Groups    []PreOrganizeGroup    `json:"groups"`
	MoveCount int                   `json:"move_count"`
	Conflicts []PreOrganizeConflict `json:"conflicts"`
	Untouched PreOrganizeUntouched  `json:"untouched"`
	// LibraryFolder is the configured library folder, shown next to Folder so
	// the two cannot be confused.
	LibraryFolder string `json:"library_folder"`
	// LooksLikeLibrary is true when most base games are already in per-game
	// folders named with their title ID. PreOrganize then needs notLibrary.
	LooksLikeLibrary bool `json:"looks_like_library"`
	GamesInFolders   int  `json:"games_in_folders"`
	BaseGames        int  `json:"base_games"`
	// Fingerprint must be passed back to PreOrganize unchanged.
	Fingerprint string `json:"fingerprint"`
}

// PreOrganizeGroup is the moves of one category: "new_game",
// "updates_only" or "no_base". Folder is the category's top folder relative
// to the compare folder, or empty for new games.
type PreOrganizeGroup struct {
	Category string                 `json:"category"`
	Folder   string                 `json:"folder"`
	Moves    []PreOrganizeMoveEntry `json:"moves"`
}

// PreOrganizeMoveEntry is one planned move.
type PreOrganizeMoveEntry struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// PreOrganizeConflict is a planned move that cannot be made safely; any
// conflict blocks the whole run.
type PreOrganizeConflict struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	OtherSource string `json:"other_source"`
	Reason      string `json:"reason"`
}

// PreOrganizeUntouched counts files that pre-organize leaves where they are.
type PreOrganizeUntouched struct {
	InLibrary    int `json:"in_library"`
	Duplicates   int `json:"duplicates"`
	OldUpdates   int `json:"old_updates"`
	NoBaseGame   int `json:"no_base_game"`
	SplitContent int `json:"split_content"`
	Unrecognized int `json:"unrecognized"`
}

// PreOrganizeResult reports a completed pre-organize run.
type PreOrganizeResult struct {
	Moved int `json:"moved"`
	// LogPath is the move log, or empty when nothing was moved.
	LogPath string `json:"log_path"`
	// Comparison is the compare folder compared again after the moves.
	Comparison FolderComparisonData `json:"comparison"`
}

// MoveLogInfo describes one move log in the app data folder.
type MoveLogInfo struct {
	Name string `json:"name"`
	// Kind is "pre-organize" or "undo".
	Kind string `json:"kind"`
	// Started is the start time in RFC 3339, or empty when unknown.
	Started string `json:"started"`
	Folder  string `json:"folder"`
	Moves   int    `json:"moves"`
	Planned int    `json:"planned"`
	// State is "finished", "stopped" or "incomplete".
	State  string `json:"state"`
	Undone bool   `json:"undone"`
	// Undoable is true for a readable pre-organize log not yet undone.
	Undoable bool     `json:"undoable"`
	Warnings []string `json:"warnings"`
	// Error is set when the log cannot be read; the other fields may be empty.
	Error string `json:"error"`
}

// UndoCounts counts a preview's moves per class.
type UndoCounts struct {
	Ready    int `json:"ready"`
	Missing  int `json:"missing"`
	Occupied int `json:"occupied"`
	Changed  int `json:"changed"`
	InPlace  int `json:"in_place"`
}

// UndoPreviewItem is one logged move seen backwards. From and To are relative
// to the log's folder.
type UndoPreviewItem struct {
	Line   int    `json:"line"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// UndoGroup is the moves of one class: "ready", "missing", "occupied",
// "changed" or "in_place", in the order undo handles them.
type UndoGroup struct {
	Class string            `json:"class"`
	Items []UndoPreviewItem `json:"items"`
}

// UndoPreview is what PreviewUndo shows before anything is moved back.
type UndoPreview struct {
	LogName string     `json:"log_name"`
	Folder  string     `json:"folder"`
	State   string     `json:"state"`
	Counts  UndoCounts `json:"counts"`
	// Groups lists the classes that have moves, ready first.
	Groups   []UndoGroup `json:"groups"`
	Warnings []string    `json:"warnings"`
	// LibraryOverlap is true when the folder is, holds or lies in a library
	// folder, so undo changes the library.
	LibraryOverlap bool `json:"library_overlap"`
	// Fingerprint must be passed back to RunUndo unchanged.
	Fingerprint string `json:"fingerprint"`
}

// UndoResult reports a completed undo.
type UndoResult struct {
	Moved int `json:"moved"`
	// Skipped lists moves not made because the files changed after the
	// preview, with the reason.
	Skipped        []UndoPreviewItem `json:"skipped"`
	UndoLogName    string            `json:"undo_log_name"`
	RemovedFolders int               `json:"removed_folders"`
	// LibraryChanged means files in a library folder moved: the saved library
	// snapshot was cleared and the library should be rescanned.
	LibraryChanged bool `json:"library_changed"`
}
