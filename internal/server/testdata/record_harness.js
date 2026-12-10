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
        focus() { document.activeElement = el; }, blur() { if (document.activeElement === el) document.activeElement = null; }, select() {},
    };
    return el;
}
const document = {
    hidden: false,
    activeElement: null,
    getElementById: id => elements[id] || (elements[id] = makeEl(id, id === 'song' || id === 'rename-input' ? 'INPUT' : id === 'player' ? 'AUDIO' : 'DIV')),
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
let recordings = [];
let suggested = 'Jam';
const posts = [];
const routes = {
    '/status': () => ({ status: state.status, session: state.session, suggested_song: suggested,
        resolved_config: { channels: [{ name: 'guitar', role: 'instrument' }, { name: 'backingtrack', role: 'backing' }] } }),
    '/api/backingtracks': () => ({ backingtracks: [{ name: 'Blues.mp3', stream_url: '/bt/Blues.mp3', is_selected: true }] }),
    '/api/recordings/rename': body => {
        const req = JSON.parse(body);
        if (req.new_name === 'Used') return { success: false, error: 'already used' };
        latestFile = latestFile.replace(req.name, req.new_name);
        return { success: true };
    },
    '/api/song-name': body => { suggested = body.get('name') || 'Jam'; return { success: true, song_name: suggested }; },
    '/config/lock': () => ({ success: true }),
    '/ready': () => { state = { status: 'READY', session: { song_name: 'Blues' } }; return { success: true, song: 'Blues' }; },
    '/stop': () => { state = { status: 'STANDBY', session: null }; return { success: true }; },
    '/cancel': () => { state = { status: 'STANDBY', session: null }; return { success: true }; },
    '/api/takes-mode': () => ({ auto_takes: false, keep_full: false }),
    '/api/recordings': () => ({ success: true, recordings }),
    '/api/latest-recording': () => (latestFile ? { success: true, file_name: latestFile } : { success: false }),
    '/config/active': () => ({ active_profile: 'p' }),
    '/api/backing-sources': () => ({ sources: [] }),
    '/sources': () => ({ sources: [{ name: 'guitar', status: 'available' }] }),
};
function fetch(url, options) {
    const path = url.split('?')[0];
    const route = routes[path];
    if (options && options.method === 'POST') posts.push(path + '?' + options.body);
    const body = route ? route(options && options.body) : {};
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

// The progress line (progress.js): the row it is shown under.
let progressRow = null;
const playButton = (data, row) => ({ dataset: data, setAttribute() {}, closest: () => row });

const context = {
    document, fetch, console, AbortController, URLSearchParams, JSON, Promise, Object, Array, String, Math, isFinite,
    Date: { now: () => now, parse: Date.parse },
    setTimeout: (f, ms) => setTimer(f, ms, false), clearTimeout: clearTimer,
    setInterval: (f, ms) => setTimer(f, ms, true), clearInterval: clearTimer,
    localStorage: { getItem: () => null, setItem: () => {} },
    Audio: function () { return makeEl('probe', 'AUDIO'); },
    JCProgress: () => ({ show: row => { progressRow = row; } }),
};
context.window = context;

function fail(msg) { console.log(msg); process.exit(0); }

async function pressRec() {
    document.on_keydown({ key: ' ', code: 'Space', repeat: false, preventDefault() {} });
    await flush();
}

(async () => {
    if (scenario === 'song-suggestions') {
        recordings = ['Slow "A"_20261210_112200', 'Blues_20261209_101500', 'Blues_20261208_101500_take2', 'cours251_take2', 'cours251']
            .map(name => ({ name }));
    }
    if (scenario === 'rename-during-stop') latestFile = 'Old.flac';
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
    } else if (scenario === 'song-name-saved') {
        // Leaving the field saves the name; it stays after STOP.
        const song = document.getElementById('song');
        song.value = 'My Song ';
        song.dispatch('input');
        song.dispatch('change');
        await flush();
        if (!posts.includes('/api/song-name?name=My+Song')) fail('name not saved: ' + posts);
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'My Song_20261210_112200' } };
        await advance(600);
        await pressRec();
        await advance(1200);
        if (song.value !== 'My Song') fail('song is "' + song.value + '" after STOP, want My Song');
        // Emptied: back to the default.
        song.value = '';
        song.dispatch('input');
        song.dispatch('change');
        await advance(600);
        if (song.value !== 'Jam') fail('emptied song is "' + song.value + '", want Jam');
        // Invalid: not sent.
        const before = posts.length;
        song.value = 'a/b';
        song.dispatch('input');
        song.dispatch('change');
        await flush();
        if (posts.length !== before) fail('invalid name sent: ' + posts[posts.length - 1]);
    } else if (scenario === 'progress-line') {
        // A latest take and the backing track can have the same file name:
        // the line goes under the one that plays.
        const backing = playButton({ file: 'Blues.mp3', url: '/bt/Blues.mp3' }, 'backing row');
        const take = playButton({ file: 'Blues.mp3', url: '/api/recording/Blues.mp3' }, 'take row');
        document.querySelectorAll = sel => (sel === '[data-file]' ? [backing, take] : []);
        const press = btn => document.on_click({ target: { closest: sel => (sel === '[data-url]' ? btn : null) }, preventDefault() {} });
        press(take);
        ['play'].forEach(n => player.dispatch(n));
        if (progressRow !== 'take row') fail('line under ' + progressRow + ', want the take');
        if (take.textContent !== '❚❚' || backing.textContent !== '▶') fail('wrong button shows pause');
        press(backing);
        player.dispatch('play');
        if (progressRow !== 'backing row' || player.src !== '/bt/Blues.mp3') fail('line under ' + progressRow + ', playing ' + player.src);
    } else if (scenario === 'rename-latest') {
        // Click the name of a take: the field holds its song's name, Enter
        // renames the song, a refusal keeps the field open.
        latestFile = 'Old-take01.flac';
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Old' } };
        await advance(600);
        await pressRec();
        await flush();
        const html = () => document.getElementById('latest-list').innerHTML;
        if (!/<a [^>]*data-rename="Old-take01"[^>]*>Old-take01<\/a>/.test(html())) fail('name not clickable: ' + html());
        const el = { dataset: { rename: 'Old-take01' } };
        document.on_click({ target: { closest: sel => (sel === '[data-rename]' ? el : null) }, preventDefault() {} });
        if (!/id="rename-input"[^>]*value="Old"/.test(html())) fail('no field with the song name: ' + html());
        const input = document.getElementById('rename-input');
        const enter = async value => {
            input.value = value;
            document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
            await flush();
        };
        await enter('Used');
        if (!html().includes('rename-input') || input.value !== 'Used') fail('field closed after a refusal: ' + html());
        if (document.activeElement !== input) fail('field without focus after a refusal: Space would start a recording');
        if (!document.getElementById('detail').textContent.includes('already used')) fail('refusal not shown');
        enter('New');
        await enter('New'); // a second Enter before the answer
        if (posts.filter(p => p.includes('"new_name":"New"')).length !== 1) fail('renamed twice: ' + posts);
        if (document.getElementById('detail').textContent.includes('no recording')) fail('error shown after a rename that worked');
        if (!posts.includes('/api/recordings/rename?{"name":"Old","new_name":"New"}')) fail('posted ' + posts);
        if (html().includes('rename-input') || !html().includes('>New-take01<')) fail('list not refreshed: ' + html());
    } else if (scenario === 'rename-during-stop') {
        // The list is loaded again once the mix is written: a name being
        // typed then stays, with the focus, and Space does not press REC.
        holdStop = true;
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'New' } };
        await advance(600);
        const html = () => document.getElementById('latest-list').innerHTML;
        const el = { dataset: { rename: 'Old' } };
        const list = document.getElementById('latest-list');
        // As in a browser, drawing the list again removes the field.
        let drawn = list.innerHTML;
        Object.defineProperty(list, 'innerHTML', { get: () => drawn, set: v => {
            drawn = v;
            if (document.activeElement && document.activeElement.id === 'rename-input') document.activeElement = null;
        } });
        await pressRec(); // STOP, the mix is being written
        document.on_click({ target: { closest: sel => (sel === '[data-rename]' ? el : null) }, preventDefault() {} });
        const input = document.getElementById('rename-input');
        input.value = 'Blues';
        latestFile = 'New.flac';
        heldStop.forEach(f => f());
        await flush();
        await advance(1200);
        if (!html().includes('rename-input') || input.value !== 'Blues') fail('field closed by the refresh: ' + html());
        const readies = posts.filter(p => p.startsWith('/ready')).length;
        document.on_keydown({ key: ' ', code: 'Space', target: document.activeElement, preventDefault() {} });
        await flush();
        if (posts.filter(p => p.startsWith('/ready')).length !== readies) fail('Space started a recording');
        document.on_keydown({ key: 'Escape', target: input, preventDefault() {} });
        await flush();
        if (!html().includes('>New<')) fail('new take not listed after the rename: ' + html());
    } else if (scenario === 'song-suggestions') {
        const names = () => (document.getElementById('song-names').innerHTML.match(/value="[^"]*"/g) || []).join();
        // Each name once, without its date, the latest first.
        let want = 'value="Slow &quot;A&quot;",value="Blues",value="cours251"';
        if (names() !== want) fail('suggestions ' + names() + ', want ' + want);
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'New' } };
        await advance(600);
        recordings.unshift({ name: 'New_20261211_090000' });
        await pressRec(); // STOP
        await advance(600);
        want = 'value="New",' + want;
        if (names() !== want) fail('after STOP: ' + names() + ', want ' + want);
    } else if (scenario === 'rec-dates-the-name') {
        // The backing track names the take, with a date, and the musician's
        // own name is back after STOP.
        suggested = 'My Song';
        await advance(600);
        await pressRec();
        const ready = posts.find(p => p.startsWith('/ready')) || '';
        if (!ready.includes('song=Blues&') || !ready.includes('dated=true')) fail('REC posted ' + ready);
        state = { status: 'RECORDING', session: { song_name: 'Blues_20261210_112200' } };
        await advance(600);
        if (document.getElementById('song').value !== 'Blues') fail('song shows ' + document.getElementById('song').value);
        await pressRec();
        await advance(1200);
        if (document.getElementById('song').value !== 'My Song') fail('name after STOP: ' + document.getElementById('song').value);
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
