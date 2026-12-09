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
    return {
        id, tagName: tag || 'DIV', dataset: {}, textContent: '', innerHTML: '', value: '', style: {},
        classList: {
            add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c),
            toggle: (c, on) => { const v = on === undefined ? !classes.has(c) : !!on; v ? classes.add(c) : classes.delete(c); return v; },
        },
        setAttribute() {}, removeAttribute() {},
        addEventListener: (n, f) => { (listeners[n] = listeners[n] || []).push(f); },
        fire: (n, e) => (listeners[n] || []).forEach(f => f(e)),
        querySelectorAll: () => [],
        focus() {}, blur() {},
    };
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
    const el = { dataset: { [key]: value } };
    const target = { closest: sel => (sel === `[data-${key}]` ? el : null) };
    document.on_click({ target, preventDefault() {} });
}

// ----- fake server -----
let recordings = [];
const posts = [];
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
    }
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) });
}

const context = {
    document, fetch, console, JSON, Promise, Object, Array, String, Math, Date, isFinite, encodeURIComponent,
    setTimeout: () => 0, clearTimeout: () => {}, setInterval: () => 0,
    localStorage: { getItem: () => null, setItem: () => {} },
    Audio: function () { return makeEl('probe', 'AUDIO'); },
};
context.window = context;

function fail(msg) { console.log(msg); process.exit(0); }
const list = () => document.getElementById('list').innerHTML;

(async () => {
    if (scenario === 'list-newest-first') {
        recordings = [song('New', 30, { takes: [song('New-take01', 29), song('New-take02', 30)] }), song('Old', 1)];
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
