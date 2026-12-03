// Display helpers for the pre-organize history and undo on the Compare tab.
// Logs are read, planned and undone in Go; these only describe the results.

const plural = (count, one, many) => count + " " + (count === 1 ? one : many);

export function moveLogKindLabel(log) {
    if (log?.error) return "Unreadable";
    return log?.kind === "undo" ? "Undo" : "Pre-organize";
}

// The date part (YYYY-MM-DD) and the clock time (HH:MM) the log was written
// with, or null.
export function moveLogStarted(log) {
    const match = /^([0-9]{4}-[0-9]{2}-[0-9]{2})T([0-9]{2}:[0-9]{2})/.exec(log?.started || "");
    return match ? {date: match[1], time: match[2]} : null;
}

export function moveLogMovesText(log) {
    if (log?.error) return "";
    const moves = Number(log?.moves) || 0;
    const planned = Number(log?.planned) || 0;
    return log?.state === "finished" || planned === moves ? String(moves) : moves + " of " + planned;
}

export function moveLogStatusText(log) {
    if (log?.error) return log.error;
    const parts = [];
    switch (log?.state) {
    case "finished":
        parts.push("Finished");
        break;
    case "stopped":
        parts.push("Stopped on an error");
        break;
    default:
        parts.push("Cut short (no end line)");
    }
    if (log?.undone) parts.push("undone");
    return parts.join(", ");
}

export const UNDO_CLASSES = Object.freeze({
    ready: "Will be moved back",
    missing: "Skipped: no longer where the log put it",
    occupied: "Skipped: the original path is in use",
    changed: "Skipped: changed since",
    in_place: "Already at the original path"
});

export function undoClassLabel(className) {
    return UNDO_CLASSES[className] || "Other";
}

// "3 moves: 2 will be moved back, 1 missing."
export function undoCountsText(counts) {
    const ready = Number(counts?.ready) || 0;
    const missing = Number(counts?.missing) || 0;
    const occupied = Number(counts?.occupied) || 0;
    const changed = Number(counts?.changed) || 0;
    const inPlace = Number(counts?.in_place) || 0;
    const total = ready + missing + occupied + changed + inPlace;
    const parts = [ready + " will be moved back"];
    if (missing) parts.push(missing + " missing");
    if (occupied) parts.push(occupied + " with the original path in use");
    if (changed) parts.push(changed + " changed");
    if (inPlace) parts.push(inPlace + " already in place");
    return plural(total, "move", "moves") + ": " + parts.join(", ") + ".";
}

export function undoRunLabel(preview) {
    return "Move " + plural(Number(preview?.counts?.ready) || 0, "file", "files") + " back";
}

export function undoResultText(result) {
    const moved = Number(result?.moved) || 0;
    const parts = [moved ? plural(moved, "file was", "files were") + " moved back." : "No files were moved back."];
    const skipped = (result?.skipped || []).length;
    if (skipped) parts.push(plural(skipped, "file was", "files were") + " skipped because " + (skipped === 1 ? "it" : "they") + " changed after the preview.");
    const removed = Number(result?.removed_folders) || 0;
    if (removed) parts.push(plural(removed, "empty folder was", "empty folders were") + " removed.");
    return parts.join(" ");
}
