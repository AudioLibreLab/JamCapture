// Runs web/static/recordings.js in node with a fake page and server:
//   node recordings_harness.js <recordings.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;

async function flush() { for (let i = 0; i < 30; i++) await Promise.resolve(); }

// ----- fake DOM: elements by id; innerHTML is kept as a string -----
const elements = {};
function makeEl(id, tag) {
    const classes = new Set();
    const listeners = {};
    const el = {
        id, tagName: tag || 'DIV', dataset: {}, textContent: '', innerHTML: '', value: '', style: {},
        classList: {
            add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c),
            toggle: (c, on) => { const v = on === undefined ? !classes.has(c) : !!on; v ? classes.add(c) : classes.delete(c); return v; },
        },
        setAttribute() {}, removeAttribute() {},
        addEventListener: (n, f) => { (listeners[n] = listeners[n] || []).push(f); },
        fire: (n, e) => (listeners[n] || []).forEach(f => f(e)),
        querySelectorAll: () => [],
        focus() { document.activeElement = el; }, scrollIntoView() { el.seen = true; }, blur() {}, select() {}, setSelectionRange() {}, closest: () => null,
    };
    return el;
}
const document = {
    hidden: false,
    getElementById: id => elements[id] || (elements[id] = makeEl(id, id === 'player' ? 'AUDIO' : id === 'search' ? 'INPUT' : 'DIV')),
    querySelectorAll: () => [],
    addEventListener: (n, f) => { document['on_' + n] = f; },
};
const player = document.getElementById('player');
player.paused = true;
player.src = '';
player.play = () => { player.paused = false; return Promise.resolve(); };
player.pause = () => { player.paused = true; };
player.removeAttribute = k => { if (k === 'src') player.src = ''; };
player.load = () => {};

// A click on an element carrying data-<key>=<value>.
function clickOn(key, value, more) {
    // data-trash-backing -> dataset.trashBacking, as a browser does
    const el = { dataset: { [key.replace(/-(\w)/g, (_, c) => c.toUpperCase())]: value }, closest: () => null };
    Object.assign(el.dataset, more);
    const target = { closest: sel => (sel === `[data-${key}]` ? el : null) };
    document.on_click({ target, preventDefault() {} });
}

// ----- fake server -----
let recordings = [];
const posts = [];
let backing = [
    { name: 'A.wav', is_selected: true, stream_url: '/api/backingtracks/stream/A.wav', mod_time: '2026-12-01T10:00:00Z' },
    { name: 'B.mp3', is_selected: false, stream_url: '/api/backingtracks/stream/B.mp3', mod_time: '2026-11-30T10:00:00Z' },
];
function song(name, minute, extra) {
    return Object.assign({ name, mixed: name + '.flac', mkv: name + '.mkv',
        mod_time: `2026-12-09T20:${String(minute).padStart(2, '0')}:00Z` }, extra || {});
}
function fetch(url, options) {
    const method = (options && options.method) || 'GET';
    let body = {};
    if (url === '/api/recordings') {
        body = { success: true, recordings };
    } else if (url === '/api/recordings/delete' && method === 'POST') {
        const name = JSON.parse(options.body).name;
        if (refused[name]) {
            return Promise.resolve({ ok: false, json: () => Promise.resolve({ success: false, error: refused[name] }) });
        }
        posts.push(name);
        recordings = recordings.filter(r => r.name !== name);
        body = { success: true, files: [`/music/out/.trash/${name}.flac`] };
    } else if (url === '/api/recordings/rename') {
        const req = JSON.parse(options.body);
        posts.push('rename ' + req.name + ' -> ' + req.new_name);
        if (!recordings.some(r => r.name === req.name)) {
            body = { success: false, error: 'no recording named ' + req.name };
        } else if (recordings.some(r => r.name === req.new_name)) {
            body = { success: false, error: 'name already used' };
        } else {
            recordings = recordings.map(r => (r.name === req.name ? song(req.new_name, 20) : r));
            body = { success: true, name: req.new_name };
        }
    } else if (url.startsWith('/api/mix/analyze/')) {
        const file = decodeURIComponent(url.slice('/api/mix/analyze/'.length));
        posts.push('analyze ' + file);
        body = { success: true, analysis: { filename: 'Blues.mkv', track_count: 2, tracks: [
            // as internal/mix: name is track_N, title is the config channel name
            { index: 0, name: 'track_0', title: 'guitar', channels: 1 },
            { index: 1, name: 'track_1', title: 'backingtrack', channels: 2 }] }, saved: savedMix[file] || null };
        if (slowAnalyze[file]) {
            return slowAnalyze[file].then(() => ({ ok: true, json: () => Promise.resolve(body) }));
        }
    } else if (url === '/api/mix/render') {
        const req = JSON.parse(options.body);
        posts.push('render ' + JSON.stringify(req));
        body = { success: true, output_file: 'Blues.flac', stream_url: '/api/mix/stream/Blues.flac' };
        if (slowRender) {
            return slowRender.then(() => ({ ok: true, json: () => Promise.resolve(body) }));
        }
    } else if (url === '/api/backingtracks') {
        body = backingFails ? { success: false, error: 'disk' } : { backingtracks: backing };
    } else if (url === '/api/backingtracks/select') {
        const name = JSON.parse(options.body).name;
        posts.push('select ' + name);
        backing.forEach(b => { b.is_selected = b.name === name; });
        body = { success: true };
    } else if (url === '/api/backingtracks/trash') {
        const name = JSON.parse(options.body).name;
        posts.push('trash ' + name);
        const gone = backing.find(b => b.name === name);
        backing = backing.filter(b => b.name !== name);
        if (gone && gone.is_selected && backing.length) backing[0].is_selected = true; // as the service
        body = { success: true, files: [`/music/bt/.trash/${name}`] };
    } else if (url === '/api/backingtracks/convert') {
        const name = JSON.parse(options.body).recording_name;
        posts.push('convert ' + name);
        backing.forEach(b => { b.is_selected = false; });
        backing.push({ name, is_selected: true, mod_time: '2026-12-10T10:00:00Z', stream_url: '/api/backingtracks/stream/' + name });
        body = { success: true, message: 'converted' };
    }
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) });
}

// The progress line (progress.js): the row it is shown under.
let progressRow = null;
const playButton = (data, row) => ({ dataset: data, setAttribute() {}, closest: () => row });

const stored = {};
let backingFails = false;
const slowAnalyze = {}; // file -> promise that holds the answer
let slowRender = null;
const refused = {}; // recording -> why it cannot be deleted
const savedMix = {}; // file -> the volumes of its last mix
const freed = []; // the files of this device that the browser let go
const context = {
    URL: { createObjectURL: file => 'blob:' + file.name, revokeObjectURL: url => { freed.push(url); } },
    decodeURIComponent,
    document, fetch, console, JSON, Promise, Object, Array, String, Math, Date, isFinite, encodeURIComponent,
    setTimeout: () => 0, clearTimeout: () => {}, setInterval: () => 0,
    localStorage: { getItem: () => null, setItem: (k, v) => { stored[k] = v; } },
    Audio: function () { return makeEl('probe', 'AUDIO'); },
    JCProgress: () => ({ show: row => { progressRow = row; } }),
    URLSearchParams,
    location: { search: { 'remix-from-link': '?remix=Blues.mkv', 'remix-from-stale-link': '?remix=Gone.mkv' }[scenario] || '' },
};
context.window = context;
function fail(msg) { console.log(msg); process.exit(0); }
const list = () => document.getElementById('list').innerHTML;
// The song whose row comes right before the mixer, '' without a mixer.
function mixerUnder() {
    const parts = list().split('id="remix"');
    if (parts.length > 2) fail('several mixers: ' + list());
    if (parts.length < 2) return '';
    const deletes = [...parts[0].matchAll(/data-delete="([^"]*)"/g)];
    return deletes.length ? deletes.pop()[1] : 'nothing';
}
const note = () => document.getElementById('note').textContent;
// The selection: what is ticked, the text of the bar, and its links.
const tick = (key, checked) => { document.on_change({ target: { checked, dataset: { tick: key }, closest: () => null } }); };
const ticked = () => [...list().matchAll(/data-tick="([^"]*)" checked/g)].map(m => m[1]).join();
const bar = () => document.getElementById('select-bar').innerHTML;
const barText = () => bar().replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
// The row of a song or an added file, by the name shown.
const rowOf = name => list().split('<div class="row').find(row => row.includes('>' + name + '<')) || '';

(async () => {
    if (scenario === 'list-newest-first' || scenario.startsWith('select-') || scenario === 'rename-songs-only' || scenario === 'remix-of-a-take') {
        recordings = [song('New', 30, { takes: [song('New-take01', 29), song('New-take02', 30)] }), song('Old', 1)];
    } else if (scenario === 'remix-needs-mkv') {
        recordings = [song('Blues', 20), song('Old', 1, { mkv: '' })];
    } else if (scenario === 'search-hidden-for-10') {
        for (let i = 0; i < 10; i++) recordings.push(song('S' + i, i));
    } else if (scenario === 'search-shown-for-11') {
        for (let i = 0; i < 11; i++) recordings.push(song('S' + i, i));
    } else {
        recordings = [song('Blues', 20), song('Old', 1)];
    }
    if (scenario === 'link-of-a-track') backing[1].settings = { link: 'https://example.com/b' };
    if (scenario === 'plain-names') recordings = [song('Blues_20261209_101500', 15)];
    if (scenario === 'select-download') recordings[1] = song('R&B #1', 1, { mixed: '' });
    if (scenario.startsWith('search-')) {
        backing = [];
    } else if (scenario === 'added-files-listed' || scenario.startsWith('backing-off') || scenario === 'delete-keeps-backing' || scenario === 'backing-added-explained') {
        backing[0].is_selected = scenario === 'backing-off-other';
        backing.unshift({ name: 'Blues.flac', is_selected: scenario !== 'backing-off-other',
            stream_url: '/api/backingtracks/stream/Blues.flac', mod_time: '2026-12-10T10:00:00Z' });
    } else if (scenario === 'sort-backing-first') {
        recordings = [song('New', 30), song('Split', 20, { mixed: '', mkv: 'Split.mkv',
            takes: [song('Split-take01', 19), song('Split-take02', 20)] }), song('Old', 1)];
        backing = [backing[0], { name: 'Split-take01.flac', is_selected: false, stream_url: '/x', mod_time: '2026-12-10T10:00:00Z' }];
    } else if (scenario === 'backing-no-mix') {
        recordings = [song('Raw', 20, { mixed: '' })];
    }
    vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'icons.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'names.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
    await flush();

    if (scenario === 'plain-names') {
        // The date is under the name, not in it; the files keep it.
        if (!list().includes('>Blues<') || list().includes('>Blues_20261209_101500<')) fail('date in the name: ' + list());
        clickOn('rename', 'Blues_20261209_101500');
        const input = document.getElementById('rename-input');
        if (!list().includes('value="Blues"')) fail('date in the field: ' + list());
        input.value = 'Slow';
        clickOn('rename-save', '1');
        await flush();
        if (posts.join() !== 'rename Blues_20261209_101500 -> Slow_20261209_101500') fail('posted ' + posts);
        clickOn('rename', 'Slow_20261209_101500');
        input.value = ' ';
        clickOn('rename-save', '1');
        await flush();
        if (!posts.pop().endsWith('-> ')) fail('an empty name must stay empty, for the server to refuse it');
    } else if (scenario === 'mixer-percent') {
        clickOn('remix', 'Blues.mkv');
        await flush();
        if (!/>100 %</.test(list()) || !/>150 %</.test(list()) || />1\.\d</.test(list())) fail('volumes: ' + list());
        if (!/>backing track</.test(list()) || !list().includes('data-vol="backingtrack"')) fail('track name: ' + list());
        const value = { textContent: '' };
        document.on_input({ target: { id: '', dataset: { vol: 'guitar' }, value: '1.3', nextElementSibling: value } });
        if (value.textContent !== '130 %') fail('moved: ' + value.textContent);
    } else if (scenario === 'list-newest-first') {
        const html = list();
        const iNew = html.indexOf('>New<'), iTake = html.indexOf('take 1'), iOld = html.indexOf('>Old<');
        if (iNew < 0 || iOld < 0) fail('songs missing from the list: ' + html);
        if (!(iNew < iTake && iTake < iOld)) fail('want New, its takes, then Old: ' + html);
    } else if (scenario === 'delete-to-trash') {
        clickOn('delete', 'Blues');
        await flush();
        if (posts.join() !== 'Blues') fail('delete posted ' + JSON.stringify(posts));
        if (list().includes('data-delete="Blues"')) fail('Blues still listed after delete');
        const note = document.getElementById('note').textContent;
        if (!note.includes('/music/out/.trash')) fail('note does not say where the files went: ' + note);
    } else if (scenario === 'search-hidden-for-10') {
        if (!document.getElementById('search-row').classList.contains('hidden')) fail('search shown for 10 songs');
    } else if (scenario === 'search-shown-for-11') {
        if (document.getElementById('search-row').classList.contains('hidden')) fail('search hidden for 11 songs');
    } else if (scenario === 'backing-on' || scenario === 'backing-click-twice') {
        clickOn('backing-on', 'Blues.flac');
        if (scenario === 'backing-click-twice') clickOn('backing-on', 'Blues.flac'); // before the answer
        await flush();
        if (posts.join() !== 'convert Blues.flac') fail('posted ' + posts);
        if (!rowOf('Blues').includes('data-backing-off="Blues.flac"')) fail('icon not on: ' + rowOf('Blues'));
        if (!rowOf('Blues').includes('>current<') || rowOf('A').includes('>current<')) fail('wrong current: ' + list());
        if (note() !== 'REC will play Blues') fail('note: ' + note());
        if (stored['jamcapture-backing-on'] !== 'true') fail('backing switch not turned on');
    } else if (scenario === 'backing-off') {
        clickOn('backing-off', 'Blues.flac');
        await flush();
        if (posts.join() !== 'trash Blues.flac') fail('posted ' + posts);
        if (!rowOf('Blues').includes('data-backing-on="Blues.flac"')) fail('icon not off: ' + rowOf('Blues'));
        if (!rowOf('A').includes('>current<')) fail('no new current: ' + list());
        if (note() !== 'REC will play A') fail('note: ' + note());
        clickOn('trash-backing', 'A.wav');
        await flush();
        if (!note().includes('/music/bt/.trash') || !note().includes('REC will play B')) fail('note: ' + note());
        clickOn('trash-backing', 'B.mp3');
        await flush();
        if (!note().includes('No track selected')) fail('note: ' + note());
        if (list().includes('>B<')) fail('B still listed: ' + list());
    } else if (scenario === 'backing-list-error') {
        // A list that cannot be read is not an empty one.
        backingFails = true;
        clickOn('backing-on', 'Blues.flac');
        await flush();
        if (!rowOf('A').includes('data-trash-backing')) fail('backing tracks lost: ' + list());
        if (note() !== 'disk') fail('note: ' + note());
    } else if (scenario === 'backing-off-other') {
        clickOn('backing-off', 'Blues.flac');
        await flush();
        if (!rowOf('A').includes('>current<')) fail('current moved: ' + list());
        if (note() !== 'Blues removed from the backing tracks') fail('note: ' + note());
    } else if (scenario === 'backing-added-explained') {
        clickOn('backing-added', 'A.wav');
        await flush();
        if (note() !== 'Imported backing track: it can’t be switched off, only deleted.' || posts.length) fail('note: ' + note() + ', posted ' + posts);
    } else if (scenario === 'backing-off-says-loops') {
        const loop = name => ({ name, start: 1, end: 2, speed: 100 });
        const saved = (file, ...names) => { backing.find(b => b.name === file).settings = { loops: names.map(loop) }; };
        saved('Blues.flac', 'a', 'b', 'c');
        saved('A.wav', 'a');
        clickOn('backing-off', 'x.flac'); // the list is read again
        await flush();
        clickOn('backing-off', 'Blues.flac');
        await flush();
        if (note() !== 'Blues removed from the backing tracks. Its 3 loops are kept: they come back if you switch it on again. REC will play A') fail('note: ' + note());
        clickOn('trash-backing', 'A.wav');
        await flush();
        if (!/^Moved A\.wav to the trash \(.*\)\. Its loop is kept: it comes back if you add the file again\. REC will play B$/.test(note())) fail('note: ' + note());
    } else if (scenario === 'backing-no-mix') {
        clickOn('backing-nomix', 'Raw');
        await flush();
        if (note() !== 'Mix this take first' || posts.length) fail('note: ' + note() + ', posted ' + posts);
    } else if (scenario === 'backing-off-stops-player') {
        clickOn('play', 'bt:A.wav', { url: '/api/backingtracks/stream/A.wav' });
        if (player.paused || player.src !== '/api/backingtracks/stream/A.wav') fail('A does not play: ' + player.src);
        clickOn('trash-backing', 'A.wav');
        await flush();
        if (!player.paused || player.src) fail('player still on a deleted file: ' + player.src);
    } else if (scenario === 'added-files-listed') {
        if (!rowOf('A').includes('data-play="bt:A.wav"') || !rowOf('A').includes('2026-12-01')) fail('A.wav not listed: ' + list());
        if (rowOf('A').includes('data-rename')) fail('an added file cannot be renamed: ' + rowOf('A'));
        if (list().split('>Blues<').length !== 2) fail('the copy of Blues is a second row: ' + list());
    } else if (scenario === 'sort-backing-first') {
        const sort = document.getElementById('sort');
        sort.value = 'backing';
        sort.fire('change');
        const at = ['Split', 'A', 'New', 'Old'].map(n => list().indexOf('>' + n + '<'));
        if (at.some((x, i) => x < 0 || (i && x < at[i - 1]))) fail('wrong order: ' + at + ' ' + list());
    } else if (scenario === 'remix-from-link') {
        if (!posts.includes('analyze Blues.mkv')) fail('panel not opened: ' + posts);
        if (mixerUnder() !== 'Blues') fail('mixer under ' + mixerUnder());
        if (!document.getElementById('remix').seen) fail('page not moved to the mixer');
    } else if (scenario === 'remix-from-stale-link') {
        if (posts.length) fail('a missing file was opened: ' + posts);
    } else if (scenario === 'delete-keeps-backing') {
        clickOn('delete', 'Blues');
        await flush();
        if (!rowOf('Blues').includes('data-trash-backing="Blues.flac"')) fail('copy not shown as an added file: ' + list());
    } else if (scenario === 'play-local-file') {
        const input = document.getElementById('local-file');
        input.files = [{ name: 'mine.mp3' }];
        input.fire('change', { target: input });
        await flush();
        if (posts.length) fail('sent: ' + posts);
        if (player.src !== 'blob:mine.mp3' || player.paused) fail('not playing: ' + player.src);
        input.files = [{ name: 'other.mp3' }];
        input.fire('change', { target: input });
        if (player.src !== 'blob:other.mp3' || player.paused) fail('the second one: ' + player.src);
        if (String(freed) !== 'blob:mine.mp3') fail('the first one stays in memory: ' + freed);
    } else if (scenario === 'remix-opens-panel') {
        clickOn('remix', 'Blues.mkv');
        await flush();
        if (mixerUnder() !== 'Blues') fail('mixer under ' + mixerUnder());
        if (!/class="row mixing"/.test(list()) || list().match(/mixing/g).length !== 1) fail('row not highlighted: ' + list());
        if (!posts.includes('analyze Blues.mkv')) fail('analyze not called: ' + posts);
        for (const t of ['guitar', 'backingtrack']) {
            if (!list().includes(`data-vol="${t}"`)) fail('no slider for ' + t + ': ' + list());
        }
        if (!list().includes('>Save mix<')) fail('no Save mix: ' + list());
        clickOn('remix', 'Old.mkv'); // one at a time
        await flush();
        if (mixerUnder() !== 'Old') fail('second mixer under ' + mixerUnder());
        clickOn('remix', 'Old.mkv'); // the same icon closes it
        await flush();
        if (mixerUnder()) fail('still open under ' + mixerUnder());
    } else if (scenario === 'remix-of-a-take') {
        clickOn('remix', 'New-take01.mkv');
        await flush();
        if (mixerUnder() !== 'New-take01') fail('mixer under ' + mixerUnder());
        if (!list().includes('Remix take 1<')) fail('take not named: ' + list());
        clickOn('delete', 'New'); // its song, with the takes
        await flush();
        recordings = [song('New', 30, { takes: [song('New-take01', 29)] })];
        clickOn('backing-off', 'x.flac'); // the list is read again
        await flush();
        if (mixerUnder()) fail('mixer of a deleted take is back');
    } else if (scenario === 'remix-kept-on-redraw') {
        clickOn('remix', 'Blues.mkv');
        await flush();
        document.on_input({ target: { dataset: { vol: 'guitar' }, value: '1.6' } });
        const search = document.getElementById('search');
        search.value = 'old';
        search.fire('input');
        if (mixerUnder()) fail('mixer without its song, under ' + mixerUnder());
        search.value = '';
        search.fire('input');
        if (mixerUnder() !== 'Blues') fail('after the search, mixer under ' + mixerUnder());
        clickOn('delete', 'Old');
        await flush();
        if (mixerUnder() !== 'Blues' || !/value="1.6" data-vol="guitar"/.test(list())) fail('slider lost: ' + list());
    } else if (scenario === 'remix-last-click-wins') {
        let answer;
        slowAnalyze['Blues.mkv'] = new Promise(r => { answer = r; });
        clickOn('remix', 'Blues.mkv');
        clickOn('remix', 'Old.mkv');
        await flush();
        answer();
        await flush();
        if (mixerUnder() !== 'Old') fail('mixer under ' + mixerUnder());
        clickOn('remix', 'Blues.mkv');
        clickOn('remix', 'Blues.mkv'); // changed their mind
        await flush();
        if (mixerUnder()) fail('open after the second click, under ' + mixerUnder());
    } else if (scenario === 'remix-save-once') {
        let answer;
        slowRender = new Promise(r => { answer = r; });
        clickOn('remix', 'Blues.mkv');
        await flush();
        clickOn('render', '1');
        clickOn('render', '1');
        await flush();
        if (!/disabled[^>]*>Saving…</.test(list())) fail('nothing says it is saving: ' + list());
        document.getElementById('remix').seen = false;
        answer();
        await flush();
        if (!document.getElementById('remix').seen) fail('the song moves in the list, not the page');
        if (posts.filter(p => p.startsWith('render')).length !== 1) fail('posted ' + posts);
        if (!list().includes('>Save mix<')) fail('cannot save again: ' + list());
    } else if (scenario === 'remix-saved-volumes') {
        savedMix['Blues.mkv'] = { tracks: { guitar: 1.6, gone: 2 }, global: 2.1 }; // backingtrack: not set then
        clickOn('remix', 'Blues.mkv');
        await flush();
        const at = (g, b, all) => [`value="${g}" data-vol="guitar"`, `value="${b}" data-vol="backingtrack"`, `value="${all}" data-global`]
            .filter(x => !list().includes(x));
        if (at(1.6, 1, 2.1).length) fail('last volumes not there: ' + at(1.6, 1, 2.1));
        clickOn('render', '1');
        await flush();
        const want = 'render {"filename":"Blues.mkv","track_volumes":{"guitar":1.6,"backingtrack":1},"global_volume":2.1}';
        if (!posts.includes(want)) fail('posted ' + posts);
        clickOn('remix-reset', '1');
        if (at(1, 1, 1.5).length) fail('not reset: ' + at(1, 1, 1.5));
        clickOn('remix', 'Old.mkv'); // never mixed by hand
        await flush();
        if (at(1, 1, 1.5).length) fail('volumes of another song: ' + at(1, 1, 1.5));
    } else if (scenario === 'remix-render') {
        clickOn('remix', 'Blues.mkv');
        await flush();
        document.on_input({ target: { dataset: { vol: 'guitar' }, value: '1.6' } });
        clickOn('render', '1');
        await flush();
        const want = 'render {"filename":"Blues.mkv","track_volumes":{"guitar":1.6,"backingtrack":1},"global_volume":1.5}';
        if (!posts.includes(want)) fail('render posted ' + posts.filter(p => p.startsWith('render')) + ', want ' + want);
        if (!player.src.includes('/api/mix/stream/Blues.flac') || player.paused) fail('new mix not playing: ' + player.src);
        clickOn('play', 'Blues.flac');
        if (!player.paused) fail('the song\'s button does not pause its new mix: ' + player.src);
    } else if (scenario === 'remix-needs-mkv') {
        if (!list().includes('data-remix="Blues.mkv"')) fail('no remix for a song with its MKV');
        if (/data-remix="(Old[^"]*)?"/.test(list())) fail('remix offered for Old, which has no MKV');
    } else if (scenario === 'rename-song') {
        if (!/<a [^>]*data-rename="Blues"[^>]*>Blues<\/a>/.test(list())) fail('the name itself is not clickable: ' + list());
        clickOn('play', 'Blues.flac');
        clickOn('rename', 'Blues');
        await flush();
        if (!/<input[^>]*id="rename-input"[^>]*value="Blues"/.test(list())) fail('no field holding the name: ' + list());
        const input = document.getElementById('rename-input');
        input.value = 'Old';
        document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
        await flush();
        if (!document.getElementById('note').textContent.includes('already used')) fail('refusal not shown');
        if (!list().includes('rename-input') || input.value !== 'Old') fail('field closed or typed name lost after a refusal: ' + list());
        input.value = ' Slow Blues ';
        document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
        document.on_keydown({ key: 'Enter', target: input, preventDefault() {} }); // again, before the answer
        await flush();
        if (posts.filter(p => p === 'rename Blues -> Slow Blues').length !== 1) fail('rename posted ' + posts);
        if (list().includes('rename-input') || !list().includes('>Slow Blues<')) fail('list not refreshed: ' + list());
        if (!player.paused || player.src) fail('player still on the old file name: ' + player.src);
    } else if (scenario === 'progress-line') {
        document.querySelectorAll = sel => (sel === '[data-play]'
            ? [playButton({ play: 'Old.flac' }, 'Old row'), playButton({ play: 'Blues.flac' }, 'Blues row')] : []);
        clickOn('play', 'Blues.flac');
        if (progressRow !== 'Blues row') fail('line under ' + progressRow);
        player.pause();
        player.fire('pause');
        if (progressRow !== 'Blues row') fail('line lost on pause');
        clickOn('delete', 'Blues');
        await flush();
        if (progressRow !== null) fail('line still there after the delete: ' + progressRow);
    } else if (scenario === 'rename-after-remix' || scenario === 'delete-after-remix') {
        // The new mix plays from its own address, it is still the song's.
        clickOn('remix', 'Blues.mkv');
        await flush();
        clickOn('render', '1');
        await flush();
        if (player.paused) fail('new mix not playing');
        if (scenario === 'delete-after-remix') {
            clickOn('delete', 'Blues');
        } else {
            clickOn('rename', 'Blues');
            const input = document.getElementById('rename-input');
            input.value = 'Slow';
            document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
        }
        await flush();
        if (!player.paused || player.src) fail('player still on the old mix: ' + player.src);
    } else if (scenario === 'rename-keeps-focus') {
        // The list is drawn again (another song was deleted): keep typing.
        clickOn('rename', 'Blues');
        const el = document.getElementById('list');
        let drawn = el.innerHTML;
        Object.defineProperty(el, 'innerHTML', { get: () => drawn, set: v => { drawn = v; document.activeElement = null; } });
        clickOn('delete', 'Old');
        await flush();
        if (list().includes('>Old<')) fail('list not drawn again');
        if (!document.activeElement || document.activeElement.id !== 'rename-input') fail('field without focus');
    } else if (scenario === 'rename-cancel') {
        clickOn('rename', 'Blues');
        document.on_keydown({ key: 'Escape', target: document.getElementById('rename-input'), preventDefault() {} });
        await flush();
        if (list().includes('rename-input') || posts.length) fail('Escape did not cancel: ' + posts);
    } else if (scenario === 'rename-songs-only') {
        if (!list().includes('data-rename="New"') || list().includes('data-rename="New-take01"')) fail('want rename on songs, not on takes: ' + list());
    } else if (scenario === 'delete-stops-player') {
        clickOn('play', 'Blues.flac');
        await flush();
        if (player.paused) fail('play did not start');
        clickOn('delete', 'Blues');
        await flush();
        if (!player.paused || player.src) fail('player still on a deleted file: ' + player.src);
    } else if (scenario === 'select-ticks') {
        if (list().includes('data-tick')) fail('checkboxes before "select"');
        clickOn('select', '1');
        if (!list().includes('data-tick="r:Old"') || list().includes('data-delete')) fail('no checkbox, or the icons still there');
        if (!barText().startsWith('0 selected')) fail('bar: ' + barText());
        tick('r:New', true);
        if (ticked() !== 'r:New,r:New-take01,r:New-take02') fail('a song without its takes: ' + ticked());
        tick('r:New-take01', false); // to keep it: the song must not go
        if (ticked() !== 'r:New-take02') fail('a take kept: ' + ticked());
        clickOn('select-all', '1');
        if (!barText().startsWith('6 selected')) fail('all: ' + barText()); // 2 songs, 2 takes, 2 added files
        clickOn('select-all', '1');
        if (ticked()) fail('none: ' + ticked());
        tick('b:B.mp3', true);
        clickOn('select-cancel', '1');
        if (list().includes('data-tick') || !document.getElementById('select-bar').classList.contains('hidden')) fail('not closed');
        clickOn('select', '1');
        if (ticked()) fail('still ticked the next time: ' + ticked());
        if (posts.length) fail('posted ' + posts);
    } else if (scenario === 'select-delete') {
        clickOn('play', 'Old.flac');
        clickOn('select', '1');
        ['r:New', 'r:Old', 'b:B.mp3'].forEach(key => tick(key, true));
        clickOn('select-delete', '1');
        await flush();
        if (posts.length) fail('deleted without asking: ' + posts);
        if (!barText().includes('Move 5 to the trash?')) fail('asks: ' + barText());
        clickOn('select-keep', '1');
        if (!barText().startsWith('5 selected')) fail('after keep: ' + barText());
        clickOn('select-delete', '1');
        refused.New = 'being recorded';
        clickOn('select-confirm', '1');
        clickOn('select-confirm', '1'); // twice: once
        for (let i = 0; i < 5; i++) await flush();
        if (posts.join() !== 'Old,trash B.mp3') fail('posted ' + posts); // the takes go with their song
        if (!player.paused || player.src) fail('plays a deleted file');
        if (!/Moved 2 to the trash/.test(note()) || !/New: being recorded/.test(note())) fail('note: ' + note());
        if (ticked() !== 'r:New,r:New-take01,r:New-take02') fail('the one refused is not ticked any more: ' + ticked());
        delete refused.New;
        clickOn('select-delete', '1');
        clickOn('select-confirm', '1');
        for (let i = 0; i < 5; i++) await flush();
        if (posts.join() !== 'Old,trash B.mp3,New') fail('then posted ' + posts);
        if (list().includes('data-tick')) fail('still selecting when all is done');
    } else if (scenario === 'select-download') {
        clickOn('select', '1');
        if (bar().includes('href=')) fail('downloads nothing');
        tick('r:R&B #1', true); // never mixed: its MKV
        tick('b:B.mp3', true);
        if (bar().includes('mix only')) fail('no track is left out: ' + bar());
        tick('r:New-take02', true);
        if (!bar().includes('Downloads the mix only; the separate tracks stay in the Recordings folder')) fail('left out tracks not told: ' + bar());
        const href = (bar().match(/href="([^"]*)"/) || [])[1];
        if (href !== '/api/recordings/download?file=New-take02.flac&amp;file=R%26B+%231.mkv&amp;backing=B.mp3') fail(href);
    } else if (scenario === 'link-of-a-track') {
        if (!/<a href="https:\/\/example.com\/b"[^>]*>B<\/a>/.test(list())) fail('no link on B: ' + list());
        if ((list().match(/class="source"/g) || []).length !== 1) fail('a link on another row');
    } else if (scenario === 'select-and-search') {
        clickOn('select', '1');
        tick('r:Old', true);
        document.getElementById('search').value = 'new';
        document.getElementById('search').fire('input');
        clickOn('select-all', '1');
        if (!barText().startsWith('4 selected')) fail('ticks: ' + barText());
        clickOn('select-delete', '1');
        if (!barText().includes('Move 4 to the trash? 1 is hidden by the search')) fail('hidden one not told: ' + barText());
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
