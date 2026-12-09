// Runs web/static/record.js in node with a fake page, for one scenario:
//   node record_harness.js <record.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;

// ----- fake timers -----
let now = 0;
let timers = [];
let timerId = 0;
function setTimer(fn, ms, every) {
    const id = ++timerId;
    timers.push({ id, fn, at: now + ms, every: every ? ms : 0 });
    return id;
}
function clearTimer(id) { timers = timers.filter(t => t.id !== id); }
async function advance(ms) {
    const end = now + ms;
    for (;;) {
        timers.sort((a, b) => a.at - b.at);
        const t = timers[0];
        if (!t || t.at > end) break;
        now = t.at;
        if (t.every) t.at += t.every; else clearTimer(t.id);
        t.fn();
        await flush();
    }
    now = end;
    await flush();
}
async function flush() { for (let i = 0; i < 20; i++) await Promise.resolve(); }

// ----- fake DOM -----
const elements = {};
function makeEl(id, tag) {
    const classes = new Set(['hidden', 'popover', 'switch'].includes(id) ? [] : []);
    const listeners = {};
    const el = {
        id, tagName: tag || 'DIV', dataset: {}, textContent: '', innerHTML: '', value: '', disabled: false,
        style: {},
        classList: {
            add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c),
            toggle: (c, on) => { const v = on === undefined ? !classes.has(c) : !!on; v ? classes.add(c) : classes.delete(c); return v; },
        },
        setAttribute(k, v) { this['attr_' + k] = v; },
        addEventListener: (n, f) => { (listeners[n] = listeners[n] || []).push(f); },
        dispatch: n => (listeners[n] || []).forEach(f => f({ target: el })),
        querySelectorAll: () => [],
        closest(sel) { return sel === '#' + id ? el : null; },
        focus() {}, blur() {},
    };
    return el;
}
const document = {
    hidden: false,
    activeElement: null,
    getElementById: id => elements[id] || (elements[id] = makeEl(id, id === 'song' ? 'INPUT' : id === 'player' ? 'AUDIO' : 'DIV')),
    querySelectorAll: () => [],
    addEventListener: (n, f) => { document['on_' + n] = f; },
};

// ----- fake audio player -----
const player = document.getElementById('player');
player.paused = true;
player.currentTime = 0;
player.volume = 1;
player.plays = 0;
player.play = () => { player.paused = false; player.plays++; return Promise.resolve(); };
player.pause = () => { player.paused = true; };

// ----- fake server -----
let state = { status: 'STANDBY', session: null };
let statusCalls = 0;
let holdStatus = false;
const held = [];
let holdStop = false;        // /stop answers once the mix is written
const heldStop = [];
let latestFile = '';
const routes = {
    '/status': () => ({ status: state.status, session: state.session, suggested_song: 'Jam',
        resolved_config: { channels: [{ name: 'guitar', role: 'instrument' }, { name: 'backingtrack', role: 'backing' }] } }),
    '/api/backingtracks': () => ({ backingtracks: [{ name: 'Blues.mp3', stream_url: '/bt/Blues.mp3', is_selected: true }] }),
    '/config/lock': () => ({ success: true }),
    '/ready': () => { state = { status: 'READY', session: { song_name: 'Blues' } }; return { success: true, song: 'Blues' }; },
    '/stop': () => { state = { status: 'STANDBY', session: null }; return { success: true }; },
    '/cancel': () => { state = { status: 'STANDBY', session: null }; return { success: true }; },
    '/api/takes-mode': () => ({ auto_takes: false, keep_full: false }),
    '/api/latest-recording': () => (latestFile ? { success: true, file_name: latestFile } : { success: false }),
    '/config/active': () => ({ active_profile: 'p' }),
    '/api/backing-sources': () => ({ sources: [] }),
    '/sources': () => ({ sources: [{ name: 'guitar', status: 'available' }] }),
};
function fetch(url, options) {
    const path = url.split('?')[0];
    const route = routes[path];
    const body = route ? route() : {};
    const response = { json: () => Promise.resolve(body) };
    if (path === '/stop' && holdStop) {
        return new Promise(resolve => heldStop.push(() => resolve(response)));
    }
    if (path === '/status') {
        statusCalls++;
        if (holdStatus) {
            return new Promise((resolve, reject) => {
                held.push(() => resolve(response));
                const signal = options && options.signal;
                if (signal) signal.addEventListener('abort', () => reject(new Error('aborted')));
            });
        }
    }
    return Promise.resolve(response);
}

const context = {
    document, fetch, console, AbortController, URLSearchParams, JSON, Promise, Object, Array, String, Math, isFinite,
    Date: { now: () => now, parse: Date.parse },
    setTimeout: (f, ms) => setTimer(f, ms, false), clearTimeout: clearTimer,
    setInterval: (f, ms) => setTimer(f, ms, true), clearInterval: clearTimer,
    localStorage: { getItem: () => null, setItem: () => {} },
    Audio: function () { return makeEl('probe', 'AUDIO'); },
};
context.window = context;

function fail(msg) { console.log(msg); process.exit(0); }

async function pressRec() {
    document.on_keydown({ key: ' ', code: 'Space', repeat: false, preventDefault() {} });
    await flush();
}

(async () => {
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
    await flush();
    await advance(600);

    if (scenario === 'backing-restarts') {
        // The track ends while the session waits in READY: RECORDING must
        // play it again from the top, not only rewind it.
        await pressRec();
        await advance(600);
        if (player.paused) fail('backing track not started muted on REC');
        player.paused = true; // ended during READY
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(600);
        await advance(2500);
        if (player.paused) fail('backing track stays paused after the countdown');
        if (player.volume !== 1) fail('volume not restored: ' + player.volume);
    } else if (scenario === 'backing-locked') {
        // Mid-take, the backing chooser must not be usable.
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(600);
        if (!document.getElementById('backing-group').classList.contains('hidden')) fail('backing section usable while recording');
        state = { status: 'STANDBY', session: null };
        await advance(600);
        if (document.getElementById('backing-group').classList.contains('hidden')) fail('backing section still hidden after the take');
    } else if (scenario === 'no-overlapping-polls') {
        // A slow /status answer must not pile up more requests behind it.
        holdStatus = true;
        const before = statusCalls;
        await advance(2000);
        if (statusCalls - before > 1) fail(`${statusCalls - before} /status requests in flight at once`);
        holdStatus = false;
        held.splice(0).forEach(f => f());
        await advance(600);
        if (statusCalls - before < 2) fail('polling did not resume after the slow answer');
    } else if (scenario === 'hung-status-recovers') {
        // A request that never answers (laptop back from sleep) must not
        // stop the polling for good.
        holdStatus = true;
        const before = statusCalls;
        await advance(6000);
        if (statusCalls - before < 2) fail('polling stuck behind a request that never answers');
    } else if (scenario === 'rec-refresh-not-lost') {
        // REC asks for a fresh status while an older poll is in flight: the
        // older STANDBY answer must not be the last word.
        holdStatus = true;
        await advance(600);
        await pressRec();
        holdStatus = false;
        held.splice(0).forEach(f => f());
        await flush();
        const song = document.getElementById('song').value;
        if (song !== 'Blues') fail('song shows "' + song + '" after REC, want the session\'s "Blues"');
    } else if (scenario === 'latest-after-stop') {
        // STOP: the recorder is STANDBY at once, but /stop answers only once
        // the mix is written. Latest takes must show the new mix.
        latestFile = 'Old.flac';
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(5000);
        holdStop = true;
        await pressRec();
        await advance(1200);
        latestFile = 'Blues.flac';
        heldStop.splice(0).forEach(f => f());
        await flush();
        const list = document.getElementById('latest-list').innerHTML;
        if (!list.includes('Blues')) fail('latest takes not refreshed after STOP: ' + list);
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
