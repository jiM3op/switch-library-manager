import {test, expect, fixtures} from './app-fixture.mjs';

const history = page => page.locator('.compare-history');
const historyRows = page => page.locator('.history-row');

async function openHistory(app, page, options) {
    await app.open(options);
    await app.tab('Compare');
    await app.called('ListMoveLogs');
    await history(page).locator('summary').first().click();
    await expect(historyRows(page)).toHaveCount(4);
}

test('history lists runs and offers undo only for undoable pre-organize runs', async ({app, page}) => {
    await app.open();
    await app.tab('Compare');
    await app.called('ListMoveLogs');
    // Folded until opened; the count is in the summary.
    await expect(history(page).locator('summary').first()).toHaveText('Pre-organize history (4)');
    await expect(history(page)).not.toHaveAttribute('open', '');
    await history(page).locator('summary').first().click();
    const rows = historyRows(page);
    await expect(rows.nth(0)).toContainText('2026-12-03 11:15');
    await expect(rows.nth(0)).toContainText('Undo');
    await expect(rows.nth(1)).toContainText('Pre-organize');
    await expect(rows.nth(1)).toContainText('/synthetic/downloads');
    await expect(rows.nth(1)).toContainText('Finished');
    await expect(rows.nth(2)).toContainText('2 of 4');
    await expect(rows.nth(2)).toContainText('Stopped on an error, undone');
    await expect(rows.nth(3)).toContainText('Unreadable');
    await expect(rows.nth(3)).toContainText('not a Switch Library Manager move log');
    await expect(page.locator('.history-undo')).toHaveCount(1);
    await expect(rows.nth(1).locator('.history-undo')).toHaveText('Undo…');

    // The open state survives switching tabs.
    await app.tab('Library');
    await app.tab('Compare');
    await expect(history(page)).toHaveAttribute('open', '');
    expect(await app.calls('ListMoveLogs')).toHaveLength(1);
});

test('undo previews the moves, runs on request and reports the result', async ({app, page}) => {
    await openHistory(app, page);
    await page.locator('.history-undo').click();
    await app.called('PreviewUndo');
    expect((await app.calls('PreviewUndo'))[0].args).toEqual(['pre-organize-20261203-101500.log']);
    const panel = page.locator('.undo-panel');
    await expect(page.locator('#undo-heading')).toBeFocused();
    await expect(page.locator('#undo-heading')).toHaveText('Undo pre-organize of 2026-12-03 10:15');
    await expect(historyRows(page).nth(1)).toHaveClass(/table-active/);
    await expect(panel).toContainText('will be moved back to where they were before this run. Nothing is overwritten');
    await expect(panel).toContainText('No files are deleted.');
    await expect(panel.locator('.undo-counts')).toHaveText('3 moves: 2 will be moved back, 1 missing.');
    const groups = panel.locator('.undo-group');
    await expect(groups.locator('summary')).toHaveText(['Will be moved back (2)', 'Skipped: no longer where the log put it (1)']);
    // Ready moves are folded; skipped ones are open with their reason.
    await expect(groups.nth(0)).not.toHaveAttribute('open', '');
    await expect(groups.nth(1)).toHaveAttribute('open', '');
    await expect(groups.nth(1)).toContainText('the file is no longer at /synthetic/downloads/Distant Demo');
    await groups.nth(0).locator('summary').click();
    await expect(groups.nth(0).locator('tbody tr').first()).toContainText('amber-update.nsp');
    const deleteEmpty = page.getByLabel('Delete empty folders created by this run (only folders it moved files into)');
    await expect(deleteEmpty).not.toBeChecked();
    expect(await app.calls('RunUndo')).toHaveLength(0);

    await deleteEmpty.check();
    await app.queue('RunUndo', [{defer: 'undo'}]);
    await page.getByRole('button', {name: 'Move 2 files back'}).click();
    await expect(page.locator('.wrapper')).toHaveClass(/is-loading/);
    await expect(page.locator('.progress-type')).toHaveText('Moving files back...');
    await app.resolve('undo');
    await app.ready();
    expect((await app.calls('RunUndo'))[0].args).toEqual(['pre-organize-20261203-101500.log', 'synthetic-undo-fingerprint', true]);

    const notice = page.locator('.history-notice');
    await expect(notice).toHaveClass(/alert-success/);
    await expect(notice).toBeFocused();
    await expect(notice).toContainText('2 files were moved back. 3 empty folders were removed.');
    await expect(notice).toContainText('Undo log: undo-20261203-121500.log');
    await expect(notice.getByRole('button', {name: 'Rescan library'})).toHaveCount(0);
    await expect(panel).toHaveCount(0);
    // The history is read again.
    await app.called('ListMoveLogs', 2);
});

test('an undo in the library asks for a rescan and lists skipped files', async ({app, page}) => {
    const data = structuredClone(fixtures);
    data.undoPreview.library_overlap = true;
    data.undoResult = {...data.undoResult, moved: 1, removed_folders: 0, library_changed: true,
        skipped: [{line: 8, from: 'Elm Escape [0100000000050000]/Elm Escape [0100000000050000][v0].nsz', to: 'Elm Escape.nsz', reason: 'something is already at /synthetic/downloads/Elm Escape.nsz'}]};
    await openHistory(app, page, {data});
    await page.locator('.history-undo').click();
    await expect(page.locator('.undo-panel')).toContainText('This folder is part of your library. After the undo, rescan the library.');
    await page.getByRole('button', {name: 'Move 2 files back'}).click();
    const notice = page.locator('.history-notice');
    await expect(notice).toHaveClass(/alert-warning/);
    await expect(notice).toContainText('1 file was moved back. 1 file was skipped because it changed after the preview.');
    await expect(notice).toContainText('Files in your library were moved');
    await notice.getByText('Skipped files (1)').click();
    await expect(notice).toContainText('something is already at /synthetic/downloads/Elm Escape.nsz');
    await app.ready();
    await notice.getByRole('button', {name: 'Rescan library'}).click();
    await app.called('RescanLibrary');
});

test('a finished comparison is cleared after an undo', async ({app, page}) => {
    const data = structuredClone(fixtures);
    data.settings.paths.last_compare_folder = '/synthetic/downloads';
    await app.open({data});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('#compare-table')).toBeVisible();
    await history(page).locator('summary').first().click();
    await page.locator('.history-undo').click();
    await page.getByRole('button', {name: 'Move 2 files back'}).click();
    await expect(page.locator('.history-notice')).toBeVisible();
    await expect(page.locator('#compare-table')).toHaveCount(0);
    await expect(page.locator('.compare-summary')).toHaveCount(0);
});

test('cancel, a preview with nothing to move and errors', async ({app, page}) => {
    await openHistory(app, page);
    await page.locator('.history-undo').click();
    await page.getByLabel('Delete empty folders created by this run (only folders it moved files into)').check();
    await page.getByRole('button', {name: 'Cancel'}).click();
    await expect(page.locator('.undo-panel')).toHaveCount(0);
    await expect(page.locator('.history-undo')).toBeFocused();
    await page.locator('.history-undo').click();
    await expect(page.getByLabel('Delete empty folders created by this run (only folders it moved files into)')).not.toBeChecked();
    await page.getByRole('button', {name: 'Cancel'}).click();

    const nothing = {...structuredClone(fixtures.undoPreview), counts: {ready: 0, missing: 1}, groups: [fixtures.undoPreview.groups[1]], state: 'stopped', warnings: ['line 12 is cut off and was not read']};
    await app.queue('PreviewUndo', [{result: nothing}]);
    await page.locator('.history-undo').click();
    const panel = page.locator('.undo-panel');
    await expect(panel).toContainText('This run did not finish; only the moves it completed are undone.');
    await expect(panel.locator('.undo-warning')).toHaveText('line 12 is cut off and was not read');
    await expect(page.getByRole('button', {name: 'Move 0 files back'})).toBeDisabled();
    await expect(page.getByLabel('Delete empty folders created by this run (only folders it moved files into)')).toBeDisabled();
    await page.getByRole('button', {name: 'Cancel'}).click();

    await app.queue('PreviewUndo', [{error: 'undo refused: the folder "/synthetic/downloads" is not available; connect its drive and try again'}]);
    await page.locator('.history-undo').click();
    await expect(page.locator('.history-notice')).toHaveClass(/alert-danger/);
    await expect(page.locator('.history-notice')).toContainText('connect its drive');
    await expect(page.locator('.undo-panel')).toHaveCount(0);
    await app.ready();

    await page.locator('.history-undo').click();
    await app.queue('RunUndo', [{error: 'the folder "/synthetic/downloads" changed since the preview; preview the undo again'}]);
    await page.getByRole('button', {name: 'Move 2 files back'}).click();
    await expect(page.locator('.history-notice')).toContainText('Undo did not finish: the folder "/synthetic/downloads" changed since the preview');
    await expect(page.locator('.history-notice')).toContainText('Preview it again to undo the rest.');
    await expect(page.locator('.undo-panel')).toHaveCount(0);
});

test('history shows empty and failed loads', async ({app, page}) => {
    await app.open({responses: {ListMoveLogs: [{result: []}]}});
    await app.tab('Compare');
    await history(page).locator('summary').first().click();
    await expect(history(page)).toContainText('No pre-organize runs yet.');
    await expect(history(page).locator('summary').first()).toHaveText('Pre-organize history');

});
test('history shows a failed load', async ({app, page}) => {
    await app.open({responses: {ListMoveLogs: [{error: 'read the app data folder: permission denied'}]}});
    await app.tab('Compare');
    await history(page).locator('summary').first().click();
    await expect(history(page).locator('.alert-danger')).toHaveText('The history could not be loaded: read the app data folder: permission denied');
});

for (const theme of ['light', 'dark']) for (const width of [1280, 800]) {
    test(`undo layout ${theme} ${width}`, async ({app, page}, testInfo) => {
        const data = structuredClone(fixtures);
        data.settings.gui.theme = theme;
        await page.setViewportSize({width, height: width === 800 ? 600 : 800});
        await openHistory(app, page, {data});
        await page.locator('.history-undo').click();
        await page.locator('.undo-group summary').first().click();
        for (const selector of ['.compare-history', '.history-table', '.undo-panel', '.undo-moves', '#undo-delete-empty', '.undo-cancel', '.undo-run']) {
            const box = await page.locator(selector).first().boundingBox();
            expect(box, selector).not.toBeNull();
            expect(box.x, selector).toBeGreaterThanOrEqual(0);
            expect(box.x + box.width, selector).toBeLessThanOrEqual(width + 1);
        }
        const filename = testInfo.outputPath(`undo-${theme}-${width}.png`);
        await page.screenshot({path: filename, fullPage: true});
        await testInfo.attach('undo', {path: filename, contentType: 'image/png'});
    });
}
