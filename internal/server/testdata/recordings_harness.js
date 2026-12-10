// Runs web/static/recordings.js in node with a fake page and server:
//   node recordings_harness.js <recordings.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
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
        focus() { document.activeElement = el; }, blur() {}, select() {}, setSelectionRange() {}, closest: () => null,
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
function clickOn(key, value) {
    // data-trash-backing -> dataset.trashBacking, as a browser does
    const el = { dataset: { [key.replace(/-(\w)/g, (_, c) => c.toUpperCase())]: value } };
    const target = { closest: sel => (sel === `[data-${key}]` ? el : null) };
    document.on_click({ target, preventDefault() {} });
}

// ----- fake server -----
let recordings = [];
const posts = [];
let backing = [
    { name: 'A.wav', is_selected: true, stream_url: '/api/backingtracks/stream/A.wav' },
    { name: 'B.mp3', is_selected: false, stream_url: '/api/backingtracks/stream/B.mp3' },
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
        posts.push('analyze ' + decodeURIComponent(url.slice('/api/mix/analyze/'.length)));
        body = { success: true, analysis: { filename: 'Blues.mkv', track_count: 2, tracks: [
            // as internal/mix: name is track_N, title is the config channel name
            { index: 0, name: 'track_0', title: 'guitar', channels: 1 },
            { index: 1, name: 'track_1', title: 'backingtrack', channels: 2 }] } };
    } else if (url === '/api/mix/render') {
        const req = JSON.parse(options.body);
        posts.push('render ' + JSON.stringify(req));
        body = { success: true, output_file: 'Blues.flac', stream_url: '/api/mix/stream/Blues.flac' };
    } else if (url === '/api/backingtracks') {
        body = { backingtracks: backing };
    } else if (url === '/api/backingtracks/select') {
        const name = JSON.parse(options.body).name;
        posts.push('select ' + name);
        backing.forEach(b => { b.is_selected = b.name === name; });
        body = { success: true };
    } else if (url === '/api/backingtracks/trash') {
        const name = JSON.parse(options.body).name;
        posts.push('trash ' + name);
        backing = backing.filter(b => b.name !== name);
        body = { success: true, files: [`/music/bt/.trash/${name}`] };
    } else if (url === '/api/backingtracks/convert') {
        const name = JSON.parse(options.body).recording_name;
        posts.push('convert ' + name);
        backing.push({ name, is_selected: false, stream_url: '/api/backingtracks/stream/' + name });
        body = { success: true, message: 'converted' };
    } else if (url === '/api/upload-local-file') {
        posts.push('upload ' + options.body.get('audio_file').name);
        body = { success: true, file_name: 'mine.mp3' };
    }
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) });
}

// The progress line (progress.js): the row it is shown under.
let progressRow = null;
const playButton = (data, row) => ({ dataset: data, setAttribute() {}, closest: () => row });

const context = {
    FormData: function () { const m = {}; this.append = (k, v) => { m[k] = v; }; this.get = k => m[k]; },
    decodeURIComponent,
    document, fetch, console, JSON, Promise, Object, Array, String, Math, Date, isFinite, encodeURIComponent,
    setTimeout: () => 0, clearTimeout: () => {}, setInterval: () => 0,
    localStorage: { getItem: () => null, setItem: () => {} },
    Audio: function () { return makeEl('probe', 'AUDIO'); },
    JCProgress: () => ({ show: row => { progressRow = row; } }),
    location: { hash: scenario === 'manage-link-scrolls' ? '#backing' : '' },
};
context.window = context;
let scrolledTo = null;
document.getElementById('backing').scrollIntoView = () => {
    // Only once both lists are in: earlier, the recordings push it down again.
    if (!document.getElementById('list').innerHTML.includes('Blues') ||
        !document.getElementById('backing-list').innerHTML.includes('A.wav')) scrolledTo = 'too early';
    else if (scrolledTo === null) scrolledTo = 'backing';
};

function fail(msg) { console.log(msg); process.exit(0); }
const list = () => document.getElementById('list').innerHTML;

(async () => {
    if (scenario === 'list-newest-first' || scenario === 'rename-songs-only') {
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
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
    await flush();

    if (scenario === 'list-newest-first') {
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
    } else if (scenario === 'backing-list-select') {
        const html = () => document.getElementById('backing-list').innerHTML;
        if (!html().includes('A.wav') || !html().includes('B.mp3')) fail('backing tracks not listed: ' + html());
        if (!/A\.wav[^]*✓/.test(html()) || /B\.mp3[^]*✓/.test(html())) fail('✓ not on A.wav only: ' + html());
        clickOn('select', 'B.mp3');
        await flush();
        if (!posts.includes('select B.mp3')) fail('select not posted: ' + posts);
        if (!/B\.mp3[^]*✓/.test(html())) fail('✓ not moved to B.mp3: ' + html());
    } else if (scenario === 'backing-delete-to-trash') {
        clickOn('trash-backing', 'B.mp3');
        await flush();
        if (!posts.includes('trash B.mp3')) fail('trash not posted: ' + posts);
        if (document.getElementById('backing-list').innerHTML.includes('B.mp3')) fail('B.mp3 still listed');
        if (!document.getElementById('note').textContent.includes('/music/bt/.trash')) fail('note does not say where it went');
    } else if (scenario === 'convert-recording') {
        clickOn('convert', 'Blues.flac');
        await flush();
        if (!posts.includes('convert Blues.flac')) fail('convert not posted: ' + posts);
        if (!document.getElementById('backing-list').innerHTML.includes('Blues.flac')) fail('library not refreshed');
    } else if (scenario === 'play-local-file') {
        const input = document.getElementById('local-file');
        input.files = [{ name: 'mine.mp3' }];
        input.fire('change', { target: input });
        await flush();
        if (!posts.includes('upload mine.mp3')) fail('upload not posted: ' + posts);
        if (!player.src.includes('/api/backingtrack/mine.mp3') || player.paused) fail('uploaded file not playing: ' + player.src);
    } else if (scenario === 'remix-opens-panel') {
        clickOn('remix', 'Blues.mkv');
        await flush();
        const panel = document.getElementById('remix');
        if (panel.classList.contains('hidden')) fail('remix panel hidden');
        if (!posts.includes('analyze Blues.mkv')) fail('analyze not called: ' + posts);
        for (const t of ['guitar', 'backingtrack']) {
            if (!panel.innerHTML.includes(`data-vol="${t}"`)) fail('no slider for ' + t + ': ' + panel.innerHTML);
        }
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
    } else if (scenario === 'manage-link-scrolls') {
        if (scrolledTo !== 'backing') fail('Backing tracks not scrolled into view after loading: ' + scrolledTo);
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
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
