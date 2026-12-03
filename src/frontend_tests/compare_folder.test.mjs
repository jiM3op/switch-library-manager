import assert from "node:assert/strict";
import test from "node:test";
import {
    COMPARE_FILTERS,
    compareFilterCounts,
    compareOverlapMessage,
    compareRowActions,
    compareStatusLabel,
    compareSummaryText,
    compareTypeText,
    normalizeCompareFilter,
    preOrganizeConflictText,
    preOrganizeGroupLabel,
    preOrganizeLibraryWarning,
    preOrganizeResultText,
    preOrganizeRunLabel,
    preOrganizeUnavailableReason,
    preOrganizeUntouchedText,
} from "../frontend/compare_folder.js";

test("summary counts base games and mentions ignored and skipped files only when present", () => {
    assert.equal(compareSummaryText({base_games: 3, new: 2, in_library: 1, ignored_updates_dlc: 0, skipped: 0}),
        "3 base games found: 2 new, 1 in library.");
    assert.equal(compareSummaryText({base_games: 1, new: 1, in_library: 0, ignored_updates_dlc: 1, skipped: 1}),
        "1 base game found: 1 new, 0 in library. 1 update/DLC file not listed. 1 file skipped (unsupported, unreadable or duplicate).");
    assert.equal(compareSummaryText({base_games: 0, new: 0, in_library: 0, ignored_updates_dlc: 4, skipped: 2}),
        "0 base games found: 0 new, 0 in library. 4 update/DLC files not listed. 2 files skipped (unsupported, unreadable or duplicate).");
    assert.equal(compareSummaryText(undefined), "0 base games found: 0 new, 0 in library.");
});

test("filters count rows and fall back to all for unknown values", () => {
    assert.deepEqual(COMPARE_FILTERS.map(filter => filter.value), ["all", "new", "in_library"]);
    assert.deepEqual(compareFilterCounts({base_games: 5, new: 3, in_library: 2}), {all: 5, new: 3, in_library: 2});
    assert.deepEqual(compareFilterCounts(null), {all: 0, new: 0, in_library: 0});
    for (const value of ["all", "new", "in_library"]) assert.equal(normalizeCompareFilter(value), value);
    for (const value of [undefined, "", "missing", "ALL"]) assert.equal(normalizeCompareFilter(value), "all");
});

test("status labels, type text and overlap messages", () => {
    assert.equal(compareStatusLabel("in_library"), "In library");
    assert.equal(compareStatusLabel("new"), "New");
    assert.equal(compareTypeText({format: "nsp"}), "nsp");
    assert.equal(compareTypeText({format: "xci", is_split: true, multi_content: true}), "xci, split, multi-content");
    assert.equal(compareTypeText({format: ""}), "unknown");
    assert.match(compareOverlapMessage({kind: "same", library_folder: "/lib"}), /one of your library folders \(\/lib\)/);
    assert.match(compareOverlapMessage({kind: "inside", library_folder: "/lib"}), /inside a library folder \(\/lib\)/);
    assert.match(compareOverlapMessage({kind: "contains", library_folder: "/lib/a"}), /contains a library folder \(\/lib\/a\)/);
    assert.equal(compareOverlapMessage({kind: "other"}), "");
});

test("row actions show the compared file and, for owned games, the library copy", () => {
    assert.deepEqual(compareRowActions({status: "new", path: "/dl/a.nsp", library_path: ""}),
        [{type: "show-in-folder", path: "/dl/a.nsp", label: "Show in folder"}]);
    assert.deepEqual(compareRowActions({status: "in_library", path: "C:\\dl\\b.xci", library_path: "C:\\lib\\b.nsp"}), [
        {type: "show-in-folder", path: "C:\\dl\\b.xci", label: "Show in folder"},
        {type: "show-in-folder", path: "C:\\lib\\b.nsp", label: "Show library copy in folder"}
    ]);
    assert.deepEqual(compareRowActions({status: "in_library", path: ""}), []);
    assert.deepEqual(compareRowActions(undefined), []);
});

test("pre-organize is offered only for a comparison without library overlaps", () => {
    assert.equal(preOrganizeUnavailableReason(undefined), "Compare the folder first.");
    assert.equal(preOrganizeUnavailableReason({overlaps: []}), "");
    assert.equal(preOrganizeUnavailableReason({}), "");
    assert.match(preOrganizeUnavailableReason({overlaps: [{kind: "inside"}]}), /overlaps a library folder/);
});

test("pre-organize groups name their category and target folder", () => {
    assert.equal(preOrganizeGroupLabel({category: "new_game", folder: ""}), "New games");
    assert.equal(preOrganizeGroupLabel({category: "updates_only", folder: "_Updates only"}), "Updates and DLC for games in your library → _Updates only/");
    assert.equal(preOrganizeGroupLabel({category: "no_base", folder: "_No base game"}), "Updates and DLC without a base game → _No base game/");
    assert.equal(preOrganizeGroupLabel({category: "surprise"}), "Other files");
});

test("pre-organize texts count untouched files, conflicts, moves and results", () => {
    assert.equal(preOrganizeUntouchedText({in_library: 1, duplicates: 2, old_updates: 0, no_base_game: 1, split_content: 0, unrecognized: 3}),
        "1 base game already in library, 2 duplicates, 1 update/DLC without a base game (turned off in Settings), 3 unrecognized files.");
    assert.equal(preOrganizeUntouchedText({old_updates: 1, split_content: 2}), "1 older update, 2 split update/DLC files.");
    assert.equal(preOrganizeUntouchedText(undefined), "Nothing.");
    assert.equal(preOrganizeConflictText({source: "a.nsp", destination: "A/a.nsp", other_source: "b.nsp", reason: "same destination"}),
        "a.nsp → A/a.nsp: same destination (also b.nsp)");
    assert.equal(preOrganizeConflictText({source: "a.nsp", destination: "A/a.nsp", other_source: "a.nsp", reason: ""}), "a.nsp → A/a.nsp: conflict");
    assert.equal(preOrganizeRunLabel({move_count: 1}), "Move 1 file");
    assert.equal(preOrganizeRunLabel({move_count: 4}), "Move 4 files");
    assert.equal(preOrganizeResultText({moved: 0}), "Nothing needed moving.");
    assert.equal(preOrganizeResultText({moved: 1}), "1 file was moved and renamed inside the folder. No files were deleted.");
    assert.equal(preOrganizeResultText({moved: 3}), "3 files were moved and renamed inside the folder. No files were deleted.");
});

test("pre-organize warns only about folders that look like a library", () => {
    assert.equal(preOrganizeLibraryWarning(undefined), "");
    assert.equal(preOrganizeLibraryWarning({looks_like_library: false, games_in_folders: 9, base_games: 10}), "");
    assert.equal(preOrganizeLibraryWarning({looks_like_library: true, games_in_folders: 812, base_games: 840}),
        "This folder looks like an organized library: 812 of 840 games are already in a folder named with the title ID. " +
        "Pre-organize would rename and move them. Check that this is not your library.");
});
