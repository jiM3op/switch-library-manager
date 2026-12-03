import {test, expect, fixtures} from './app-fixture.mjs';

const compareRows = page => page.locator('#compare-table .tabulator-row');
const folderInput = page => page.locator('#compare-folder');

function withLastFolder(folder = '/synthetic/downloads') {
    const data = structuredClone(fixtures);
    data.settings.paths.last_compare_folder = folder;
    return data;
}

test('compare pre-fills the last folder, lists base games and filters by status', async ({app, page}) => {
    await app.open({data: withLastFolder()});
    await app.tab('Compare');
    await expect(folderInput(page)).toHaveValue('/synthetic/downloads');
    await expect(page.locator('#compare-table')).toHaveCount(0);
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await app.called('CompareFolder');
    expect((await app.calls('CompareFolder'))[0].args).toEqual(['/synthetic/downloads']);

    await expect(page.locator('.compare-summary')).toHaveText(
        '3 base games found: 2 new, 1 in library. 1 update/DLC file not listed. 1 file skipped (unsupported, unreadable or duplicate).');
    // Rows per page is 2 in the fixture settings.
    await expect(compareRows(page)).toHaveCount(2);
    await expect(compareRows(page).first()).toContainText('Amber Adventure');
    await expect(compareRows(page).first()).toContainText('In library');
    await expect(compareRows(page).nth(1)).toContainText('New');

    await page.getByText('New (2)').click();
    await expect(compareRows(page)).toHaveCount(2);
    await expect(compareRows(page).first()).toContainText('Distant Demo');
    await expect(compareRows(page).nth(1)).toContainText('Elm Escape');
    await expect(compareRows(page).nth(1)).toContainText('nsz, split');
    await page.getByText('In library (1)').click();
    await expect(compareRows(page)).toHaveCount(1);
    await expect(compareRows(page)).toContainText('Amber Adventure');

    // The filter and result survive switching tabs.
    await app.tab('Library');
    await app.tab('Compare');
    await expect(page.locator('#compare-filter-in_library')).toBeChecked();
    await expect(compareRows(page)).toHaveCount(1);
    expect(await app.calls('CompareFolder')).toHaveLength(1);
    await page.getByText('All (3)').click();
    await expect(compareRows(page)).toHaveCount(2);
});

test('row menu shows the compared file and the library copy in their folders', async ({app, page}) => {
    await app.open({data: withLastFolder()});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(compareRows(page)).toHaveCount(2);

    await compareRows(page).first().click({button: 'right'});
    const menu = page.getByRole('menu', {name: 'Row actions'});
    await expect(menu.getByRole('menuitem')).toHaveText(['Show in folder', 'Show library copy in folder']);
    await menu.getByRole('menuitem', {name: 'Show library copy in folder'}).click();
    await app.called('ShowInFolder');
    expect((await app.calls('ShowInFolder'))[0].args).toEqual(['/synthetic/library/Amber Adventure.nsp']);

    await compareRows(page).nth(1).focus();
    await page.keyboard.press('Shift+F10');
    await expect(menu.getByRole('menuitem')).toHaveText(['Show in folder']);
    await page.keyboard.press('Enter');
    await app.called('ShowInFolder', 2);
    expect((await app.calls('ShowInFolder'))[1].args).toEqual(['/synthetic/downloads/Distant Demo [0100000000040000][v0].nsp']);

    // A row click opens game details like the other game tables.
    await compareRows(page).first().click();
    await expect(page.getByRole('dialog', {name: 'Game details'})).toBeVisible();
    await page.keyboard.press('Escape');
});

test('browse fills the folder; cancelling keeps it; progress blocks commands while comparing', async ({app, page}) => {
    await app.open();
    await page.keyboard.press('Control+8');
    await expect(page.locator('#compare-tab')).toHaveAttribute('aria-selected', 'true');
    await expect(folderInput(page)).toHaveValue('');

    await page.getByRole('button', {name: 'Browse…'}).click();
    await app.called('SelectFolder');
    await expect(folderInput(page)).toHaveValue('');
    await app.queue('SelectFolder', [{result: '/synthetic/new downloads'}]);
    await page.getByRole('button', {name: 'Browse…'}).click();
    await expect(folderInput(page)).toHaveValue('/synthetic/new downloads');
    expect(await app.calls('CompareFolder')).toHaveLength(0);

    await app.queue('CompareFolder', [{defer: 'compare'}]);
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('.wrapper')).toHaveClass(/is-loading/);
    await expect(page.locator('.progress-type')).toHaveText('Comparing folder with the library...');
    await app.emit('updateProgress', {curr: 1, total: 2, message: 'scanning files in /synthetic/new downloads'});
    await expect(page.locator('.progress-bar')).toHaveText('50%');
    await page.keyboard.press('Control+1');
    await app.resolve('compare');
    await app.ready();
    await expect(page.locator('#compare-tab')).toHaveAttribute('aria-selected', 'true');
    await expect(page.locator('.compare-folder-name code')).toHaveText('/synthetic/new downloads');
    await expect(folderInput(page)).toHaveValue('/synthetic/new downloads');
});

test('errors, empty input, overlap warnings and folders without base games are shown in the tab', async ({app, page}) => {
    await app.open();
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('#compare-result .alert-danger')).toHaveText('Choose a folder to compare.');
    expect(await app.calls('CompareFolder')).toHaveLength(0);

    await folderInput(page).fill('/synthetic/missing');
    await app.queue('CompareFolder', [{error: 'open folder "/synthetic/missing": no such file or directory'}]);
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('#compare-result .alert-danger')).toContainText('no such file or directory');
    await expect(folderInput(page)).toHaveValue('/synthetic/missing');
    await app.ready();

    const overlapping = {
        ...structuredClone(fixtures.comparison),
        folder: '/synthetic/library',
        rows: [],
        summary: {base_games: 0, new: 0, in_library: 0, ignored_updates_dlc: 2, skipped: 0},
        overlaps: [{kind: 'same', library_folder: '/synthetic/library'}]
    };
    await app.queue('CompareFolder', [{result: overlapping}]);
    await folderInput(page).fill('/synthetic/library');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('.compare-overlap')).toContainText('one of your library folders (/synthetic/library)');
    await expect(page.locator('#compare-result')).toContainText('No base games were found in this folder.');
    await expect(page.locator('.compare-summary')).toContainText('2 update/DLC files not listed.');
    await expect(page.locator('#compare-table')).toHaveCount(0);
});

test('compare needs a library folder', async ({app, page}) => {
    const data = structuredClone(fixtures);
    data.settings.paths.library_folder = '';
    await app.open({data});
    await app.tab('Compare');
    await expect(page.locator('#compare')).toContainText('Local games folder is not set');
    await expect(page.locator('#compare-form')).toHaveCount(0);
});

test('a failed library refresh disables Compare until the library loads', async ({app, page}) => {
    await app.open({responses: {UpdateLocalLibrary: [{error: 'synthetic scan failure'}]}});
    await app.tab('Compare');
    await expect(page.locator('#compare-result')).toContainText('The library is not loaded yet');
    await expect(page.getByRole('button', {name: 'Compare', exact: true})).toBeDisabled();
});

for (const theme of ['light', 'dark']) for (const width of [1280, 800]) {
    test(`compare layout ${theme} ${width}`, async ({app, page}, testInfo) => {
        const data = withLastFolder('/synthetic/a very long download folder name/that keeps going/to test wrapping');
        data.settings.gui.theme = theme;
        data.comparison.overlaps = [{kind: 'contains', library_folder: '/synthetic/a very long download folder name/that keeps going/to test wrapping/library'}];
        await page.setViewportSize({width, height: width === 800 ? 600 : 800});
        await app.open({data});
        await app.tab('Compare');
        await page.getByRole('button', {name: 'Compare', exact: true}).click();
        await expect(compareRows(page)).toHaveCount(2);
        for (const selector of ['#compare-tab', '#compare-folder', '.compare-browse', '.compare-run', '.compare-filter', '#compare-table']) {
            const box = await page.locator(selector).first().boundingBox();
            expect(box, selector).not.toBeNull();
            expect(box.x, selector).toBeGreaterThanOrEqual(0);
            expect(box.x + box.width, selector).toBeLessThanOrEqual(width + 1);
        }
        const filename = testInfo.outputPath(`compare-${theme}-${width}.png`);
        await page.screenshot({path: filename, fullPage: true});
        await testInfo.attach('compare', {path: filename, contentType: 'image/png'});
    });
}

async function compareThenPreview(app, page, data = withLastFolder()) {
    await app.open({data});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(compareRows(page)).toHaveCount(2);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.locator('.preorganize-panel')).toBeVisible();
}

test('pre-organize previews the moves, then runs only on request and shows the log', async ({app, page}) => {
    await compareThenPreview(app, page);
    expect((await app.calls('PreviewPreOrganize'))[0].args).toEqual(['/synthetic/downloads']);
    const panel = page.locator('.preorganize-panel');
    await expect(page.locator('#preorganize-heading')).toBeFocused();
    await expect(panel.locator('.preorganize-folders')).toHaveText('Your library: /synthetic/library · This folder: /synthetic/downloads');
    await expect(panel.locator('.preorganize-library-warning')).toHaveCount(0);
    await expect(panel).toContainText('moved and renamed inside this folder');
    await expect(panel).toContainText('No files are deleted and nothing leaves the folder.');
    await expect(panel.locator('.preorganize-group-heading')).toHaveText([
        'New games (2)',
        'Updates and DLC for games in your library → _Updates only/ (1)'
    ]);
    await expect(panel.locator('.preorganize-moves tbody tr').first()).toContainText(
        'Distant Demo [0100000000040000][v0].nsp' + 'Distant Demo [0100000000040000]/Distant Demo [0100000000040000][v0].nsp');
    await expect(panel.locator('.preorganize-untouched')).toHaveText('Left where they are: 1 base game already in library, 1 unrecognized file.');
    const deleteEmpty = page.getByLabel('Delete folders left empty afterwards (only inside this folder)');
    await expect(deleteEmpty).not.toBeChecked();
    expect(await app.calls('PreOrganize')).toHaveLength(0);

    await deleteEmpty.check();
    await app.queue('PreOrganize', [{defer: 'run'}]);
    await page.getByRole('button', {name: 'Move 3 files'}).click();
    await expect(page.locator('.wrapper')).toHaveClass(/is-loading/);
    await expect(page.locator('.progress-type')).toHaveText('Pre-organizing folder...');
    await app.resolve('run');
    await app.ready();
    expect((await app.calls('PreOrganize'))[0].args).toEqual(['/synthetic/downloads', 'synthetic-fingerprint', true, false]);

    await expect(panel).toHaveCount(0);
    const notice = page.locator('.compare-notice');
    await expect(notice).toHaveClass(/alert-success/);
    await expect(notice).toContainText('3 files were moved and renamed inside the folder. No files were deleted.');
    await expect(notice).toContainText('Move log: /synthetic/data/pre-organize-20261203-101500.log');
    await page.getByRole('button', {name: 'Show log in folder'}).click();
    await app.called('ShowInFolder');
    expect((await app.calls('ShowInFolder'))[0].args).toEqual(['/synthetic/data/pre-organize-20261203-101500.log']);
    await expect(compareRows(page)).toHaveCount(2);
    await expect(page.getByRole('button', {name: 'Pre-organize…'})).toBeEnabled();

    // A new comparison clears the outcome.
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await app.called('CompareFolder', 2);
    await expect(notice).toHaveCount(0);
});

test('cancelling the preview moves nothing and forgets the checkbox', async ({app, page}) => {
    await compareThenPreview(app, page);
    await page.getByLabel('Delete folders left empty afterwards (only inside this folder)').check();
    await page.getByRole('button', {name: 'Cancel'}).click();
    await expect(page.locator('.preorganize-panel')).toHaveCount(0);
    await expect(page.getByRole('button', {name: 'Pre-organize…'})).toBeFocused();
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.getByLabel('Delete folders left empty afterwards (only inside this folder)')).not.toBeChecked();
    expect(await app.calls('PreOrganize')).toHaveLength(0);
});

test('conflicts and empty plans block the run; overlaps disable pre-organize', async ({app, page}) => {
    const data = withLastFolder();
    await app.open({data});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await app.queue('PreviewPreOrganize', [{result: fixtures.blockedPreOrganize}]);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    const conflicts = page.locator('.preorganize-conflicts');
    await expect(conflicts).toContainText('Pre-organize is blocked: 1 file conflict.');
    await expect(conflicts).toContainText('Distant Demo copy.nsp → Distant Demo [0100000000040000]/Distant Demo [0100000000040000][v0].nsp: multiple files would be organized to the same destination (also Distant Demo [0100000000040000][v0].nsp)');
    await expect(page.getByRole('button', {name: 'Move 1 file'})).toBeDisabled();
    await expect(page.getByLabel('Delete folders left empty afterwards (only inside this folder)')).toBeDisabled();
    await page.getByRole('button', {name: 'Cancel'}).click();

    const empty = {...structuredClone(fixtures.preOrganizePreview), groups: [], move_count: 0};
    await app.queue('PreviewPreOrganize', [{result: empty}]);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.locator('.preorganize-panel')).toContainText('Everything is already in place; nothing needs moving.');
    await expect(page.getByRole('button', {name: 'Move 0 files'})).toBeDisabled();
    await page.getByRole('button', {name: 'Cancel'}).click();
    expect(await app.calls('PreOrganize')).toHaveLength(0);

    const overlapping = {...structuredClone(fixtures.comparison), overlaps: [{kind: 'contains', library_folder: '/synthetic/downloads/library'}]};
    await app.queue('CompareFolder', [{result: overlapping}]);
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(page.locator('.compare-overlap')).toBeVisible();
    await expect(page.getByRole('button', {name: 'Pre-organize…'})).toBeDisabled();
    await expect(page.locator('#compare-preorganize-reason')).toHaveText('Pre-organize is off because this folder overlaps a library folder.');
    expect(await app.calls('PreviewPreOrganize')).toHaveLength(2);
});

test('a folder that looks like a library runs only after confirming it is not the library', async ({app, page}) => {
    await app.open({data: withLastFolder()});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(compareRows(page)).toHaveCount(2);
    await app.queue('PreviewPreOrganize', [{result: fixtures.libraryLikePreOrganize}, {result: fixtures.libraryLikePreOrganize}]);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    const warning = page.locator('.preorganize-library-warning');
    await expect(warning).toHaveAttribute('role', 'alert');
    await expect(warning).toContainText('This folder looks like an organized library: 11 of 12 games are already in a folder named with the title ID.');
    await expect(page.locator('.preorganize-folders')).toHaveText('Your library: /synthetic/library · This folder: /synthetic/downloads');
    const confirm = page.getByLabel('I know this is not my library');
    const run = page.getByRole('button', {name: 'Move 2 files'});
    await expect(confirm).not.toBeChecked();
    await expect(run).toBeDisabled();
    await expect(page.getByLabel('Delete folders left empty afterwards (only inside this folder)')).toBeEnabled();

    // Cancelling forgets the confirmation.
    await confirm.check();
    await expect(run).toBeEnabled();
    await expect(page.getByLabel('I know this is not my library')).toBeFocused();
    await page.getByRole('button', {name: 'Cancel'}).click();
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.getByLabel('I know this is not my library')).not.toBeChecked();
    await expect(run).toBeDisabled();
    expect(await app.calls('PreOrganize')).toHaveLength(0);

    await page.getByLabel('I know this is not my library').check();
    await page.getByLabel('Delete folders left empty afterwards (only inside this folder)').check();
    await run.click();
    await app.called('PreOrganize');
    expect((await app.calls('PreOrganize'))[0].args).toEqual(['/synthetic/downloads', 'synthetic-library-like-fingerprint', true, true]);
    await expect(page.locator('.compare-notice')).toHaveClass(/alert-success/);
});

test('without a library folder the panel says so', async ({app, page}) => {
    await app.open({data: withLastFolder()});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await expect(compareRows(page)).toHaveCount(2);
    await app.queue('PreviewPreOrganize', [{result: {...structuredClone(fixtures.preOrganizePreview), library_folder: ''}}]);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.locator('.preorganize-folders')).toHaveText('Your library: not set · This folder: /synthetic/downloads');
});

test('preview and run errors are shown in the tab', async ({app, page}) => {
    await app.open({data: withLastFolder()});
    await app.tab('Compare');
    await page.getByRole('button', {name: 'Compare', exact: true}).click();
    await app.queue('PreviewPreOrganize', [{error: "the library's organization settings neither rename files nor create a folder per game"}]);
    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.locator('.compare-notice')).toHaveClass(/alert-danger/);
    await expect(page.locator('.compare-notice')).toContainText('neither rename files nor create a folder per game');
    await expect(page.locator('.preorganize-panel')).toHaveCount(0);
    await app.ready();

    await page.getByRole('button', {name: 'Pre-organize…'}).click();
    await expect(page.locator('.preorganize-panel')).toBeVisible();
    await expect(page.locator('.compare-notice')).toHaveCount(0);
    await app.queue('PreOrganize', [{error: 'the folder "/synthetic/downloads" changed since the preview; preview again before pre-organizing'}]);
    await page.getByRole('button', {name: 'Move 3 files'}).click();
    await expect(page.locator('.compare-notice')).toContainText('Pre-organize did not finish: the folder "/synthetic/downloads" changed since the preview');
    await expect(page.locator('.compare-notice')).toContainText('Select Compare to see the folder as it is now.');
    await expect(page.locator('.preorganize-panel')).toHaveCount(0);
    await expect(page.getByRole('button', {name: 'Show log in folder'})).toHaveCount(0);
});

for (const theme of ['light', 'dark']) for (const width of [1280, 800]) {
    test(`pre-organize layout ${theme} ${width}`, async ({app, page}, testInfo) => {
        const data = withLastFolder();
        data.settings.gui.theme = theme;
        await page.setViewportSize({width, height: width === 800 ? 600 : 800});
        await compareThenPreview(app, page, data);
        for (const selector of ['.preorganize-panel', '.preorganize-folders', '.preorganize-moves', '#preorganize-delete-empty', '.preorganize-cancel', '.preorganize-run']) {
            const box = await page.locator(selector).first().boundingBox();
            expect(box, selector).not.toBeNull();
            expect(box.x, selector).toBeGreaterThanOrEqual(0);
            expect(box.x + box.width, selector).toBeLessThanOrEqual(width + 1);
        }
        const filename = testInfo.outputPath(`preorganize-${theme}-${width}.png`);
        await page.screenshot({path: filename, fullPage: true});
        await testInfo.attach('preorganize', {path: filename, contentType: 'image/png'});

        await page.getByRole('button', {name: 'Cancel'}).click();
        await app.queue('PreviewPreOrganize', [{result: fixtures.libraryLikePreOrganize}]);
        await page.getByRole('button', {name: 'Pre-organize…'}).click();
        for (const selector of ['.preorganize-library-warning', '#preorganize-not-library', '.preorganize-run']) {
            const box = await page.locator(selector).first().boundingBox();
            expect(box, selector).not.toBeNull();
            expect(box.x + box.width, selector).toBeLessThanOrEqual(width + 1);
        }
        const warningShot = testInfo.outputPath(`preorganize-library-${theme}-${width}.png`);
        await page.screenshot({path: warningShot, fullPage: true});
        await testInfo.attach('preorganize-library', {path: warningShot, contentType: 'image/png'});
    });
}
