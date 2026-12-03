// Display helpers for the Compare tab. The comparison itself runs in Go.

export const COMPARE_FILTERS = Object.freeze([
    {value: "all", label: "All"},
    {value: "new", label: "New"},
    {value: "in_library", label: "In library"}
]);

const plural = (count, one, many) => count + " " + (count === 1 ? one : many);

export function compareStatusLabel(status) {
    return status === "in_library" ? "In library" : "New";
}

export function compareFilterCounts(summary) {
    return {
        all: Number(summary?.base_games) || 0,
        new: Number(summary?.new) || 0,
        in_library: Number(summary?.in_library) || 0
    };
}

// One sentence per group, so each count reads on its own.
export function compareSummaryText(summary) {
    const counts = compareFilterCounts(summary);
    const parts = [
        plural(counts.all, "base game", "base games") + " found: " + counts.new + " new, " + counts.in_library + " in library."
    ];
    const ignored = Number(summary?.ignored_updates_dlc) || 0;
    if (ignored) parts.push(plural(ignored, "update/DLC file", "update/DLC files") + " not listed.");
    const skipped = Number(summary?.skipped) || 0;
    if (skipped) parts.push(plural(skipped, "file", "files") + " skipped (unsupported, unreadable or duplicate).");
    return parts.join(" ");
}

export function compareOverlapMessage(overlap) {
    const folder = overlap?.library_folder || "";
    switch (overlap?.kind) {
    case "same":
        return "This is one of your library folders (" + folder + "), so every game in it is already in the library.";
    case "inside":
        return "This folder is inside a library folder (" + folder + "), so its games are already part of the library.";
    case "contains":
        return "This folder contains a library folder (" + folder + "), so the library's own games are included and listed as in library.";
    default:
        return "";
    }
}

export function normalizeCompareFilter(value) {
    return COMPARE_FILTERS.some(filter => filter.value === value) ? value : "all";
}

// Row menu actions: the compared file, and the library copy when there is one.
export function compareRowActions(data) {
    const actions = [];
    if (data?.path) actions.push({type: "show-in-folder", path: data.path, label: "Show in folder"});
    if (data?.status === "in_library" && data.library_path) {
        actions.push({type: "show-in-folder", path: data.library_path, label: "Show library copy in folder"});
    }
    return actions;
}

// Container format plus how it is packaged, e.g. "nsp" or "xci, split".
export function compareTypeText(row) {
    const parts = [row?.format || "unknown"];
    if (row?.is_split) parts.push("split");
    if (row?.multi_content) parts.push("multi-content");
    return parts.join(", ");
}

// Pre-organize: Go builds and runs the plan; these only describe it.

// Why Pre-organize is unavailable for a comparison, or "" when it can run.
export function preOrganizeUnavailableReason(result) {
    if (!result) return "Compare the folder first.";
    if ((result.overlaps || []).length) return "Pre-organize is off because this folder overlaps a library folder.";
    return "";
}

const PRE_ORGANIZE_GROUPS = {
    new_game: "New games",
    updates_only: "Updates and DLC for games in your library",
    no_base: "Updates and DLC without a base game"
};

export function preOrganizeGroupLabel(group) {
    const label = PRE_ORGANIZE_GROUPS[group?.category] || "Other files";
    return group?.folder ? label + " → " + group.folder + "/" : label;
}

// One clause per nonzero count, e.g. "1 already in library, 2 duplicates".
export function preOrganizeUntouchedText(untouched) {
    const items = [
        [untouched?.in_library, "base game already in library", "base games already in library"],
        [untouched?.duplicates, "duplicate", "duplicates"],
        [untouched?.old_updates, "older update", "older updates"],
        [untouched?.no_base_game, "update/DLC without a base game (turned off in Settings)", "updates/DLC without a base game (turned off in Settings)"],
        [untouched?.split_content, "split update/DLC file", "split update/DLC files"],
        [untouched?.unrecognized, "unrecognized file", "unrecognized files"]
    ];
    const parts = items.filter(([count]) => Number(count) > 0).map(([count, one, many]) => plural(Number(count), one, many));
    return parts.length ? parts.join(", ") + "." : "Nothing.";
}

// The warning for a folder laid out like an organized library, or "".
export function preOrganizeLibraryWarning(preview) {
    if (!preview?.looks_like_library) return "";
    const inFolders = Number(preview.games_in_folders) || 0;
    const games = Number(preview.base_games) || 0;
    return "This folder looks like an organized library: " + inFolders + " of " + plural(games, "game is", "games are") +
        " already in a folder named with the title ID. Pre-organize would rename and move them. Check that this is not your library.";
}

export function preOrganizeConflictText(conflict) {
    let text = (conflict?.source || "") + " → " + (conflict?.destination || "") + ": " + (conflict?.reason || "conflict");
    if (conflict?.other_source && conflict.other_source !== conflict.source) text += " (also " + conflict.other_source + ")";
    return text;
}

export function preOrganizeRunLabel(preview) {
    return "Move " + plural(Number(preview?.move_count) || 0, "file", "files");
}

export function preOrganizeResultText(result) {
    const moved = Number(result?.moved) || 0;
    if (!moved) return "Nothing needed moving.";
    return plural(moved, "file was", "files were") + " moved and renamed inside the folder. No files were deleted.";
}
