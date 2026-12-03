import assert from "node:assert/strict";
import test from "node:test";
import {
    UNDO_CLASSES,
    moveLogKindLabel,
    moveLogMovesText,
    moveLogStarted,
    moveLogStatusText,
    undoClassLabel,
    undoCountsText,
    undoResultText,
    undoRunLabel,
} from "../frontend/undo_history.js";

test("history rows describe kind, start, moves and status", () => {
    assert.equal(moveLogKindLabel({kind: "pre-organize"}), "Pre-organize");
    assert.equal(moveLogKindLabel({kind: "undo"}), "Undo");
    assert.equal(moveLogKindLabel({error: "bad"}), "Unreadable");
    assert.deepEqual(moveLogStarted({started: "2026-12-03T20:07:41+01:00"}), {date: "2026-12-03", time: "20:07"});
    assert.equal(moveLogStarted({started: ""}), null);
    assert.equal(moveLogStarted(undefined), null);
    assert.equal(moveLogMovesText({state: "finished", moves: 1005, planned: 1005}), "1005");
    assert.equal(moveLogMovesText({state: "stopped", moves: 2, planned: 4}), "2 of 4");
    assert.equal(moveLogMovesText({state: "incomplete", moves: 3, planned: 3}), "3");
    assert.equal(moveLogMovesText({error: "bad"}), "");
    assert.equal(moveLogStatusText({state: "finished"}), "Finished");
    assert.equal(moveLogStatusText({state: "stopped", undone: true}), "Stopped on an error, undone");
    assert.equal(moveLogStatusText({state: "incomplete"}), "Cut short (no end line)");
    assert.equal(moveLogStatusText({error: "line 1: not a log"}), "line 1: not a log");
});

test("undo previews name each class and count the moves", () => {
    assert.deepEqual(Object.keys(UNDO_CLASSES), ["ready", "missing", "occupied", "changed", "in_place"]);
    assert.equal(undoClassLabel("ready"), "Will be moved back");
    assert.equal(undoClassLabel("occupied"), "Skipped: the original path is in use");
    assert.equal(undoClassLabel("new"), "Other");
    assert.equal(undoCountsText({ready: 2, missing: 1}), "3 moves: 2 will be moved back, 1 missing.");
    assert.equal(undoCountsText({ready: 1, missing: 0, occupied: 2, changed: 1, in_place: 3}),
        "7 moves: 1 will be moved back, 2 with the original path in use, 1 changed, 3 already in place.");
    assert.equal(undoCountsText(undefined), "0 moves: 0 will be moved back.");
    assert.equal(undoRunLabel({counts: {ready: 1}}), "Move 1 file back");
    assert.equal(undoRunLabel({counts: {ready: 1000}}), "Move 1000 files back");
});

test("undo results say what moved, what was skipped and which folders went", () => {
    assert.equal(undoResultText({moved: 2, skipped: [], removed_folders: 3}), "2 files were moved back. 3 empty folders were removed.");
    assert.equal(undoResultText({moved: 1, skipped: [{}], removed_folders: 1}),
        "1 file was moved back. 1 file was skipped because it changed after the preview. 1 empty folder was removed.");
    assert.equal(undoResultText({moved: 0, skipped: [{}, {}]}), "No files were moved back. 2 files were skipped because they changed after the preview.");
});
