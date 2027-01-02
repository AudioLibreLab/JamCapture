// Runs web/static/record.js in node with a fake page, for one scenario:
//   node record_harness.js <record.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const path = require('path');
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
player.removeAttribute = k => { if (k === 'src') player.src = ''; };

// ----- fake server -----
let state = { status: 'STANDBY', session: null };
let statusCalls = 0;
let mixes = 0; // done since JamCapture started
let down = false; // JamCapture is no longer there
let holdStatus = false;
const held = [];
let holdStop = false;        // /stop answers once the mix is written
const heldStop = [];
let latestFile = '';
let recordings = [];
let recordingsRead = 0;
const plain = { loop: { enabled: false, start: 0, end: 0 }, speed: 100 };
const track = name => ({ name, stream_url: '/bt/' + name, is_selected: false, settings: plain });
let takesMode = { auto_takes: false, keep_full: false };
let backing = [track('Blues.mp3')];
// The server lists the current track first.
function select(name) {
    backing = backing.map(b => Object.assign({}, b, { is_selected: b.name === name }));
    backing.sort((a, b) => b.is_selected - a.is_selected);
}
select('Blues.mp3');
const stored = {};
let backingFails = false;
let settingsFail = false;
let link = { running: false, percent: 0, file: '', error: '', pages: true };
let linkRefused = '';
let fileRefused = '';
let suggested = 'Jam';
const posts = [];
const uploads = [];
const routes = {
    '/status': () => ({ status: state.status, session: state.session, message: state.message, suggested_song: suggested, mixes,
        resolved_config: { channels: [{ name: 'guitar', role: 'instrument' }, { name: 'backingtrack', role: 'backing' }] } }),
    '/api/backingtracks': () => (backingFails ? { success: false, error: 'disk' } : { backingtracks: backing }),
    '/api/backingtracks/select': body => { select(JSON.parse(body).name); return { success: true }; },
    '/api/backingtracks/convert': body => {
        const name = JSON.parse(body).recording_name;
        backing = [track(name)].concat(backing);
        select(name);
        return { success: true };
    },
    '/api/backingtracks/settings': body => {
        if (settingsFail) return { success: false, error: 'disk full' };
        const { name, ...settings } = JSON.parse(body);
        backing = backing.map(b => (b.name === name ? Object.assign({}, b, { settings }) : b));
        return { success: true };
    },
    '/api/backingtracks/trash': body => {
        const name = JSON.parse(body).name;
        const gone = backing.find(b => b.name === name);
        backing = backing.filter(b => b !== gone);
        if (gone.is_selected && backing.length) select(backing[0].name); // as the service
        return { success: true, files: ['/bt/.trash/' + name] };
    },
    '/api/backingtracks/link': (body, method) => {
        if (method === 'DELETE') {
            link = { running: false, percent: 0, file: '', error: '', pages: true };
            posts.push('cancel link');
        } else if (method === 'POST') {
            if (linkRefused) return { success: false, error: linkRefused };
            link = { running: true, percent: 0, file: '', error: '', pages: true };
        } else {
            return link;
        }
        return { success: true };
    },
    '/api/backingtracks/file': body => {
        if (fileRefused) return { success: false, error: fileRefused };
        backing = backing.concat(track(body.name));
        return { success: true, file: body.name };
    },
    '/api/recordings/delete': body => {
        const name = JSON.parse(body).name;
        recordings = recordings.filter(r => r.name !== name);
        latestFile = '';
        return { success: true, files: [] };
    },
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
    '/record-anyway': () => { state = { status: 'RECORDING', session: { song_name: 'Blues', not_connected: ['mic'] } }; return { success: true }; },
    '/cancel': () => { state = { status: 'STANDBY', session: null }; return { success: true }; },
    '/api/takes-mode': () => takesMode,
    '/api/recordings': () => { recordingsRead++; return { success: true, recordings }; },
    '/api/latest-recording': () => (latestFile ? { success: true, file_name: latestFile } : { success: false }),
    '/config/active': () => ({ active_profile: activeProfile }),
    '/config/profiles': () => ({ profiles }),
    '/api/backing-sources': () => ({ sources: apps }),
    '/api/backing-sources/toggle': body => { apps.find(a => a.id === body.get('id')).enabled = body.get('enabled') === 'true'; return { success: true }; },
    '/sources': () => ({ sources: [{ name: 'guitar', status: 'available' }] }),
};
function fetch(url, options) {
    if (down) return Promise.reject(new TypeError('Failed to fetch'));
    const path = url.split('?')[0];
    if (path === '/api/backingtracks/file') uploads.push(url);
    const route = routes[path];
    if (options && options.method === 'POST') posts.push(path + '?' + options.body);
    const body = route ? route(options && options.body, (options && options.method) || 'GET') : {};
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

let profiles = ['p'];
let activeProfile = 'p';
let apps = [];
// The progress line (progress.js): the row it is shown under.
let progressRow = null;
const playButton = (data, row) => ({ dataset: data, setAttribute() {}, closest: () => row });

const context = {
    document, fetch, console, AbortController, URLSearchParams, JSON, Promise, Object, Array, String, Math, isFinite,
    Date: { now: () => now, parse: Date.parse },
    setTimeout: (f, ms) => setTimer(f, ms, false), clearTimeout: clearTimer,
    setInterval: (f, ms) => setTimer(f, ms, true), clearInterval: clearTimer,
    localStorage: { getItem: k => (k in stored ? stored[k] : null), setItem: (k, v) => { stored[k] = v; }, removeItem: k => { delete stored[k]; } },
    encodeURIComponent, decodeURIComponent, matchMedia: () => ({ matches: true }),
    Audio: function () { return makeEl('probe', 'AUDIO'); },
    JCProgress: () => ({ show: row => { progressRow = row; } }),
};
context.window = context;
context.location = { hostname: 'localhost' };
context.navigator = { userAgent: 'Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0' };
const pageOn = {};
context.addEventListener = (n, f) => { pageOn[n] = f; };

function fail(msg) { console.log(msg); process.exit(0); }

const el = id => document.getElementById(id);
const latest = () => el('latest-list').innerHTML;
// A click on an element carrying data-<key>=<value>, or on #<id>.
function clickOn(key, value) {
    const btn = { dataset: { [key.replace(/-(\w)/g, (_, c) => c.toUpperCase())]: value }, closest: () => null };
    document.on_click({ target: { closest: sel => (sel === `[data-${key}]` ? btn : null) }, preventDefault() {} });
}
function clickId(id) {
    document.on_click({ target: { closest: sel => (sel === '#' + id ? el(id) : null) }, preventDefault() {} });
}
const sent = path => posts.filter(p => p.startsWith(path));

// What the list beside Loop shows.
const plays = () => {
    const m = [...el('backing-plays').innerHTML.matchAll(/<option value="([^"]*)">([^<]*)</g)].find(o => o[1] === el('backing-plays').value);
    return m ? m[2] : 'nothing';
};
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
    if (scenario === 'nothing-to-play' || scenario === 'file-first-track') backing = [];
    if (scenario.startsWith('browser-')) {
        apps = ['chrome', 'firefox', 'edge'].map(id => ({ id, name: id, playing: false, enabled: false }));
        const chrome = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36';
        const brands = (...list) => ({ userAgent: chrome, userAgentData: { brands: list.map(brand => ({ brand })) } });
        if (scenario === 'browser-chrome-not-ticked') context.navigator = brands('Not?A_Brand', 'Google Chrome', 'Chromium');
        if (scenario === 'browser-not-recognised') context.navigator = brands('Not?A_Brand', 'Vivaldi', 'Chromium');
        if (scenario === 'browser-of-a-phone') context.location = { hostname: '192.168.1.20' };
    }
    if (scenario === 'profile-card-from-two') profiles = ['p', 'q'];
    if (scenario === 'computer-only') { profiles = ['p', 'computer-only']; activeProfile = 'computer-only'; }
    if (scenario === 'plain-names') {
        latestFile = 'Jam_20261209_101500.flac';
        recordings = [{ name: 'Jam_20261209_101500', mixed: latestFile }];
        backing = [track('Jam_20261209_101500.flac'), track('Solo_20261208_101500.flac'), track('Solo_20261207_101500.flac')];
        select(latestFile);
    }
    if (scenario.startsWith('latest-')) {
        latestFile = 'Jam.flac';
        recordings = [{ name: 'Jam', mixed: 'Jam.flac', mkv: 'Jam.mkv' }];
        if (scenario === 'latest-backing-on') stored['jamcapture-backing-on'] = 'false';
        if (scenario.startsWith('latest-backing-off')) {
            backing.push(track('Jam.flac'));
            if (scenario === 'latest-backing-off-loops') {
                backing[backing.length - 1].settings = { loop: { enabled: false, start: 0, end: 0 }, speed: 100, transpose: 0, tune: 0,
                    loops: [{ name: 'a', start: 1, end: 2, speed: 100 }, { name: 'b', start: 1, end: 2, speed: 100 }] };
            }
            select('Jam.flac');
        }
    } else if (scenario.startsWith('backing-search')) {
        ['a.mp3', 'b.mp3', 'c.mp3', 'Slow BLUES 2.mp3'].forEach(n => backing.push(track(n)));
        if (scenario !== 'backing-search-hidden') backing.push(track('e.mp3'));
    }
    vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'icons.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'names.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'player.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'loops.js'), 'utf8'), context);
    if (scenario === 'link-resumed') {
        link = { running: true, percent: 55, file: '', error: '', pages: true };
    }
    if (scenario === 'takes-or-backing') {
        takesMode = { auto_takes: true, keep_full: true };
    }
    if (scenario === 'backing-passage') {
        takesMode = { auto_takes: true, keep_full: true };
        backing[0].settings = { loop: { enabled: true, start: 33.505, end: 77.039 }, speed: 70, transpose: 2, tune: 0 };
    }
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
    await flush();
    await advance(600);

    if (scenario === 'nothing-to-play') {
        // One sentence says what to do, not two that say what is missing.
        const text = () => el('backing-name').textContent + '|' + el('backing-now').textContent;
        if (text() !== 'Choose a track, or play music in another app|') fail(text());
        apps = [{ id: 'chrome', name: 'Chrome', playing: true, enabled: true }];
        await advance(6000);
        if (el('backing-now').textContent !== 'Backing: Chrome playing') fail('playing: ' + text());
        apps = [];
        await advance(6000);
        clickId('backing-switch');
        if (el('backing-now').textContent !== 'Play music in another app: it is recorded too') fail('switch off: ' + text());
    } else if (scenario === 'one-profile' || scenario === 'profile-card-from-two') {
        const hidden = () => el('profile-group').classList.contains('hidden');
        if (hidden() !== (scenario === 'one-profile')) fail('profile card hidden: ' + hidden());
        await pressRec();
        await advance(600);
        if (!hidden()) fail('profile card shown during a session');
    } else if (scenario === 'plain-names') {
        if (!latest().includes('>Jam<')) fail('latest: ' + latest());
        if (el('backing-name').textContent !== 'Jam') fail('current: ' + el('backing-name').textContent);
        clickId('backing-change');
        const names = [...el('backing-list').innerHTML.matchAll(/<a[^>]*>([^<]*)</g)].map(m => m[1]).join();
        if (names !== 'Jam,Solo_20261208_101500.flac,Solo_20261207_101500.flac') fail('two of the same name must differ: ' + names);
        clickOn('rename', 'Jam_20261209_101500');
        const input = el('rename-input');
        if (!latest().includes('value="Jam"')) fail('field: ' + latest());
        input.value = 'Slow';
        document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
        await flush();
        const post = sent('/api/recordings/rename').join();
        if (!post.includes('"name":"Jam_20261209_101500","new_name":"Slow_20261209_101500"')) fail('posted ' + post);
    } else if (scenario === 'backing-restarts') {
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
    } else if (scenario === 'backing-passage') {
        // What the Practice page set: shown, played by REC from A, not by takes.
        if (plays() !== 'A–B, not saved · 0:33 – 1:17' || el('backing-pitch').textContent !== 'original key here') fail(plays() + ' ' + el('backing-pitch').textContent);
        if (!el('takes-group').classList.contains('hidden')) fail('auto takes shown with a loop');
        await pressRec();
        const ready = new URLSearchParams(sent('/ready')[0].split('?')[1]);
        if (ready.get('single') !== 'true' || ready.get('auto_takes') !== 'true' || ready.get('keep_full') !== 'true') fail('asked for ' + ready);
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(600);
        player.currentTime = 50;
        await advance(2500);
        if (player.currentTime !== 33.505 || player.playbackRate !== 0.7) fail(`REC plays from ${player.currentTime} at ${player.playbackRate}`);
        if (player.defaultPlaybackRate !== 0.7 || player.preservesPitch !== true) fail('a new source would play at full speed, or in another key');
        player.currentTime = 77.05;
        await advance(20);
        if (player.currentTime !== 33.505) fail('does not repeat: ' + player.currentTime);
        await pressRec(); // STOP
        await advance(600);
        const press = url => document.on_click({ target: { closest: sel => (sel === '[data-url]' ? { dataset: { url } } : null) }, preventDefault() {} });
        press('/api/recording/Take.flac');
        if (player.loop || player.playbackRate !== 1) fail(`a take plays at ${player.playbackRate}, loop ${player.loop}`);
        player.currentTime = 80;
        await advance(20);
        if (player.currentTime !== 80) fail('a take jumps back');
        press('/bt/Blues.mp3');
        if (player.playbackRate !== 0.7 || player.currentTime !== 33.505) fail('loop or speed lost when back on the backing track');
        // Changed on the Practice page, then back here.
        backing = backing.map(b => Object.assign({}, b, { settings: { loop: { enabled: true, start: 0, end: 0 }, speed: 100 } }));
        pageOn.pageshow({ persisted: true });
        await flush();
        if (!player.loop || player.playbackRate !== 1) fail('change of settings not followed');
        if (plays() !== 'Whole song') fail(plays());
    } else if (scenario === 'backing-volume') {
        const slider = el('backing-volume');
        const move = v => { slider.value = v; slider.dispatch('input'); };
        const drop = async v => { move(v); slider.dispatch('change'); };
        const settled = async () => { for (let i = 0; i < 10; i++) await advance(20); };
        if (slider.value !== '100' || el('backing-volume-value').textContent !== '100 %') fail('never set: ' + slider.value);
        document.on_click({ target: { closest: sel => (sel === '[data-url]' ? { dataset: { url: '/bt/Blues.mp3' } } : null) }, preventDefault() {} });
        await flush();
        move('60');
        if (Math.abs(player.volume - 0.6) > 0.001) fail('not heard at once: ' + player.volume);
        if (sent('/api/backingtracks/settings').length) fail('saved before it is released');
        // The arrow keys: each step is a change, faster than the server.
        drop('55'); drop('50'); drop('45');
        await settled();
        if (backing[0].settings.volume !== 45 || slider.value !== '45') fail('last step lost: ' + JSON.stringify(backing[0].settings) + slider.value);
        if (backing[0].settings.speed !== 100) fail('the rest is lost');
        player.pause();
        // REC: muted first, then at the volume of the track, which is recorded.
        await pressRec();
        await advance(600);
        if (player.volume !== 0) fail('REC does not mute: ' + player.volume);
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(3100);
        if (Math.abs(player.volume - 0.45) > 0.001) fail('REC plays at ' + player.volume);
    } else if (scenario === 'save-speed') {
        const settle = async () => { for (let i = 0; i < 5; i++) await advance(20); };
        const pick = async (id, value) => { el(id).value = value; el(id).dispatch('change'); await settle(); };
        const offered = () => !el('backing-speed-save').classList.contains('hidden');
        const save = async () => { el('backing-speed-save').dispatch('click'); await settle(); };
        const loops = [{ name: 'Intro', start: 0, end: 12, speed: 100 }, { name: 'Solo', start: 58.6, end: 93, speed: 70 }];
        backing = [Object.assign({}, backing[0], { settings: { loop: { enabled: false, start: 0, end: 0 }, speed: 100, volume: 60, loops } })];
        document.on_visibilitychange();
        await advance(100);
        if (offered()) fail('offered with nothing to save');
        await pick('backing-speed', '85');
        if (!offered()) fail('not offered for the song');
        await save();
        if (offered() || backing[0].settings.song_speed !== 85) fail('song: ' + JSON.stringify(backing[0].settings));
        await pick('backing-plays', 'loop:Solo');
        if (offered() || el('backing-speed').value !== '70') fail('Solo at ' + el('backing-speed').value);
        await pick('backing-speed', '60');
        if (!offered()) fail('not offered for a loop');
        await save();
        const kept = backing[0].settings;
        if (offered() || JSON.stringify(kept.loops.map(l => l.speed)) !== '[100,60]') fail('loops: ' + JSON.stringify(kept.loops));
        if (kept.song_speed !== 85 || kept.volume !== 60) fail('the rest is lost: ' + JSON.stringify(kept));
        await pick('backing-plays', 'whole');
        if (el('backing-speed').value !== '85') fail('the song is back at ' + el('backing-speed').value);
    } else if (scenario === 'choose-loop') {
        const loops = [{ name: 'Intro', start: 0, end: 12, speed: 100 }, { name: 'Solo', start: 58.6, end: 93, speed: 70 }];
        const choose = async value => { el('backing-plays').value = value; el('backing-plays').dispatch('change'); for (let i = 0; i < 5; i++) await advance(20); };
        const now = () => JSON.stringify([backing[0].settings.loop, backing[0].settings.speed]);
        backing = [Object.assign({}, backing[0], { settings: { loop: { enabled: true, start: 5, end: 9 }, speed: 80, transpose: 2, tune: 0, loops } })];
        document.on_visibilitychange();
        await advance(100);
        if (plays() !== 'A–B, not saved · 0:05 – 0:09') fail('shown: ' + plays());
        await choose('loop:Solo');
        if (now() !== '[{"enabled":true,"start":58.6,"end":93},70]' || plays() !== 'Solo · 0:58 – 1:33') fail('Solo: ' + now() + plays());
        const listed = () => el('backing-plays').innerHTML.includes('A–B, not saved · 0:05 – 0:09');
        if (!listed()) fail('gone while Solo plays: ' + el('backing-plays').innerHTML);
        if (backing[0].settings.transpose !== 2 || backing[0].settings.loops.length !== 2) fail('the rest is lost: ' + JSON.stringify(backing[0].settings));
        // Slower for this take: the same loop, and its own speed is not touched.
        const slower = async v => { el('backing-speed').value = v; el('backing-speed').dispatch('change'); for (let i = 0; i < 5; i++) await advance(20); };
        const marked = () => (el('backing-speed').innerHTML.match(/>([^<]*saved)</) || ['', 'none'])[1];
        if (el('backing-speed').value !== '70' || marked() !== 'none') fail('speed of the loop: ' + el('backing-speed').value + marked());
        await slower('60');
        if (now() !== '[{"enabled":true,"start":58.6,"end":93},60]' || plays() !== 'Solo · 0:58 – 1:33' || marked() !== '70 % · saved') fail('slower: ' + now() + plays() + marked());
        if (backing[0].settings.loops[1].speed !== 70) fail('the saved loop is overwritten: ' + JSON.stringify(backing[0].settings.loops));
        await choose('loop:Intro');
        await choose('loop:Solo');
        if (now() !== '[{"enabled":true,"start":58.6,"end":93},70]') fail('chosen again, its speed is not back: ' + now());
        await choose('whole');
        if (now() !== '[{"enabled":true,"start":0,"end":0},100]') fail('whole song: ' + now());
        if (!listed()) fail('gone while the whole song plays: ' + el('backing-plays').innerHTML);
        await choose('passage');
        if (now() !== '[{"enabled":true,"start":5,"end":9},80]') fail('the passage is lost: ' + now());
        // Deleted meanwhile on another device: told, and the list follows.
        backing = [Object.assign({}, backing[0], { settings: Object.assign({}, backing[0].settings, { loops: [] }) })];
        await choose('loop:Solo');
        if (now() !== '[{"enabled":true,"start":5,"end":9},80]' || !el('detail').textContent.includes('no longer there')) fail('gone: ' + now() + el('detail').textContent);
        if (plays() !== 'A–B, not saved · 0:05 – 0:09') fail('the list lies: ' + plays());
    } else if (scenario === 'loop-switch') {
        const press = async () => { clickId('backing-loop'); for (let i = 0; i < 5; i++) await advance(20); };
        const on = () => el('backing-loop').classList.contains('on');
        const text = plays; // what REC plays
        const saved = () => JSON.stringify(backing[0].settings);
        const offered = () => !el('backing-plays').classList.contains('hidden');
        if (on() || text() !== 'Whole song' || el('backing-loop-row').classList.contains('hidden')) fail('at first: ' + text());
        if (offered() || el('backing-options').classList.contains('hidden')) fail('a list without Loop, or no speed');
        await press();
        if (!offered()) fail('no list with Loop');
        if (!on() || saved() !== '{"loop":{"enabled":true,"start":0,"end":0},"speed":100}') fail('whole track: ' + saved());
        // A passage set meanwhile on another device is not lost.
        const set = enabled => ({ loop: { enabled, start: 33.505, end: 77.039 }, speed: 70, transpose: 2, tune: -8 });
        backing = [Object.assign({}, backing[0], { settings: set(true) })];
        await press();
        const whole = JSON.stringify(Object.assign(set(false), { loop: { enabled: false, start: 0, end: 0 }, speed: 100 }));
        if (on() || saved() !== whole) fail('switched off: ' + saved());
        if (offered() || text() !== 'Whole song') fail('off, plays ' + text());
        document.on_click({ target: { closest: sel => (sel === '[data-url]' ? { dataset: { url: '/bt/Blues.mp3' } } : null) }, preventDefault() {} });
        player.currentTime = 80;
        await advance(20);
        if (player.currentTime !== 80) fail('repeats with the loop off');
        await press(); // heard at once
        await advance(20);
        if (player.currentTime !== 33.505 || player.playbackRate !== 0.7) fail('not looped live: ' + player.currentTime);
        if (text() !== 'A–B, not saved · 0:33 – 1:17') fail('passage lost: ' + text());
        settingsFail = true;
        await press();
        if (!on() || !/disk full/.test(el('detail').textContent)) fail('refused, but shown off, or not told: ' + el('detail').textContent);
        settingsFail = false;
        backing = [Object.assign({}, backing[0], { settings: { loop: { enabled: true, start: 5.1, end: 5.6 }, speed: 100 } })];
        pageOn.pageshow({ persisted: true }); await flush();
        if (text() !== 'A–B, not saved · 0:05.100 – 0:05.600') fail('short passage: ' + text());
        // Loop off on the Practice page: A and B stay there, this page plays the
        // whole song at its speed. The volume leaves them alone.
        backing = [Object.assign({}, backing[0], { settings: set(false) })];
        pageOn.pageshow({ persisted: true }); await flush();
        if (on() || offered() || el('backing-speed').value !== '100' || player.playbackRate !== 1) fail('whole song at ' + el('backing-speed').value);
        el('backing-volume').value = '60'; el('backing-volume').dispatch('input'); el('backing-volume').dispatch('change');
        for (let i = 0; i < 5; i++) await advance(20);
        if (backing[0].settings.loop.start !== 33.505 || backing[0].settings.speed !== 70) fail('A and B lost by the volume: ' + saved());
        el('backing-speed').value = '90'; el('backing-speed').dispatch('change');
        for (let i = 0; i < 5; i++) await advance(20);
        if (el('backing-speed').value !== '90' || backing[0].settings.loop.end !== 0) fail('speed of the whole song: ' + saved());
        await pressRec();
        if (player.currentTime !== 0) fail('REC starts at ' + player.currentTime);
        const before = posts.length;
        await press();
        if (posts.length !== before) fail('changed while recording');
    } else if (scenario === 'takes-or-backing') {
        // Auto takes is for the music of another app: not shown when REC
        // plays a backing track, even once. The saved setting stays.
        const hidden = () => el('takes-group').classList.contains('hidden');
        const asked = () => new URLSearchParams(sent('/ready').pop().split('?')[1]);
        if (!hidden()) fail('auto takes shown with a backing track');
        await pressRec();
        if (asked().get('single') !== 'true' || asked().get('auto_takes') !== 'true' || asked().get('keep_full') !== 'true') fail('asked for ' + asked());
        await pressRec(); // cancel
        await advance(600);
        clickId('backing-switch'); // off
        if (hidden() || el('auto-takes').disabled) fail('no auto takes without the backing track');
        await pressRec();
        if (asked().get('single') !== 'false' || asked().get('auto_takes') !== 'true') fail('switch off, asked for ' + asked());
        await pressRec();
        await advance(600);
        clickId('backing-switch'); // on, but nothing to play
        if (!hidden()) fail('auto takes shown again with a backing track');
        backing = backing.map(b => Object.assign({}, b, { is_selected: false }));
        pageOn.pageshow({ persisted: true });
        await flush();
        if (hidden()) fail('no auto takes, and no track selected either');
    } else if (scenario.startsWith('link-')) {
        const form = () => !el('backing-link').classList.contains('hidden');
        const running = () => !el('link-running').classList.contains('hidden');
        if (scenario === 'link-resumed') { // the page was loaded again during a download
            if (!running() || !el('link-text').textContent.includes('55 %')) fail('download not shown: ' + el('link-text').textContent);
            backing.push(track('New.flac'));
            link = Object.assign({}, link, { running: false, file: 'New.flac' });
            await advance(1100);
            if (running() || sent('/api/backingtracks/select').length) fail('not finished, or another page chose the track');
            if (!el('backing-list').innerHTML.includes('New.flac')) fail('not in the list');
            console.log('ok');
            process.exit(0);
        }
        if (form() || running()) fail('shown before the list is open');
        clickId('backing-change');
        if (!form()) fail('no field in the list');
        clickId('link-add');
        await flush();
        if (sent('/api/backingtracks/link').length) fail('empty link sent');
        const field = el('link-url');
        field.value = ' https://example.com/song ';
        if (scenario === 'link-refused') {
            linkRefused = 'not a link';
            clickId('link-add');
            await flush();
            if (running() || !form() || !field.value) fail('field lost after a refusal');
            if (!el('link-error').textContent.includes('not a link') || el('link-error').classList.contains('hidden')) fail('refusal not shown beside the link: ' + el('link-error').textContent);
            if (el('detail').textContent) fail('told in the recording card: ' + el('detail').textContent);
            clickId('backing-change');
            if (!el('link-error').classList.contains('hidden')) fail('still there once the list is closed');
            clickId('backing-change');
            clickId('link-add');
            await flush();
            field.dispatch('input');
            if (!el('link-error').classList.contains('hidden')) fail('still there while the link is corrected');
            console.log('ok');
            process.exit(0);
        }
        document.on_keydown({ key: 'Enter', target: Object.assign(field, { id: 'link-url' }), preventDefault() {} });
        clickId('link-add'); // twice
        await flush();
        const posted = sent('/api/backingtracks/link');
        if (posted.length !== 1 || !posted[0].includes('"url":"https://example.com/song"')) fail('posted ' + posted);
        if (!running() || form()) fail('nothing says it is downloading');
        link.percent = 42;
        await advance(1100);
        if (!el('link-text').textContent.includes('42 %')) fail('progress: ' + el('link-text').textContent);
        if (scenario === 'link-cancel') {
            clickId('link-cancel');
            await flush();
            await advance(1100);
            if (!posts.includes('cancel link') || running() || !form()) fail('not cancelled');
        } else if (scenario === 'link-error') {
            link = { running: false, percent: 0, file: '', error: 'this site is not supported', pages: true };
            await advance(1100);
            if (running() || !form() || !field.value) fail('cannot try again');
            if (!el('link-error').textContent.includes('not supported')) fail('error not shown: ' + el('link-error').textContent);
        } else if (scenario === 'link-added') {
            backing.push(track('New.flac'));
            link = { running: false, percent: 0, file: 'New.flac', error: '', pages: true };
            await advance(1100);
            if (el('backing-name').textContent !== 'New') fail('not the current track: ' + el('backing-name').textContent);
            if (field.value || form() || running()) fail('list still open, or link still there');
            if (!el('note').textContent.includes('REC will play New')) fail('note: ' + el('note').textContent);
        } else if (scenario === 'link-added-while-recording') {
            state = { status: 'RECORDING', session: { song_name: 'Blues' } };
            await advance(600);
            backing.push(track('New.flac'));
            link = { running: false, percent: 0, file: 'New.flac', error: '', pages: true };
            await advance(1100);
            if (sent('/api/backingtracks/select').length) fail('track changed during the recording');
        }
    } else if (scenario.startsWith('file-')) {
        const shown = () => !el('backing-file').classList.contains('hidden');
        const choose = async name => {
            el('file-input').files = [{ name }];
            el('file-input').value = name;
            el('file-input').dispatch('change');
            el('file-input').dispatch('change'); // twice
            await flush();
            await flush(); // sent, chosen, then the list read again
        };
        if (scenario === 'file-first-track') {
            if (!shown()) fail('no button while there is no track');
            clickId('backing-switch');
            if (shown()) fail('still there with the switch off');
            clickId('backing-switch');
        } else {
            if (shown()) fail('shown before the list is open');
            clickId('backing-change');
            if (!shown()) fail('no button in the list');
        }
        let opened = 0;
        el('file-input').click = () => { opened++; };
        clickId('file-choose');
        if (opened !== 1) fail('the files are not opened');
        if (scenario === 'file-refused') {
            fileRefused = 'not audio';
            await choose('Notes.mp3');
            if (!el('link-error').textContent.includes('not audio') || el('link-error').classList.contains('hidden')) fail('refusal not shown: ' + el('link-error').textContent);
            if (!shown() || el('file-choose').disabled) fail('cannot choose another one');
            if (sent('/api/backingtracks/select').length) fail('track changed');
            return console.log('ok');
        }
        await choose('L’été #1.mp3');
        if (uploads.join() !== '/api/backingtracks/file?name=' + encodeURIComponent('L’été #1.mp3')) fail('sent ' + uploads);
        if (el('backing-name').textContent !== 'L’été #1') fail('not the current track: ' + el('backing-name').textContent);
        if (shown() || el('file-input').value) fail('list still open, or file still there');
        if (!el('note').textContent.includes('REC will play L’été #1')) fail('note: ' + el('note').textContent);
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
        song.value = "L'été indien";
        song.dispatch('input');
        song.dispatch('change');
        await flush();
        if (!posts.includes("/api/song-name?name=L'été indien") && !posts.some(p => decodeURIComponent(p.replace(/\+/g, ' ')).endsWith("name=L'été indien"))) fail('accents refused: ' + $('detail').textContent);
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
    } else if (scenario === 'rec-track-with-accents') {
        backing = backing.map(t => (t.is_selected ? Object.assign({}, t, { name: "L'été (live).mp3" }) : t));
        document.on_visibilitychange && document.on_visibilitychange();
        await advance(1200);
        await pressRec();
        const ready = decodeURIComponent((posts.find(p => p.startsWith('/ready')) || '').replace(/\+/g, ' '));
        if (!ready.includes("song=L'été _live_&")) fail('REC posted ' + ready);
    } else if (scenario === 'asks-when-missing') {
        const asked = () => !el('ask').classList.contains('hidden');
        await pressRec();
        if (asked()) fail('asks before knowing');
        const missing = names => { state = { status: 'READY', session: { song_name: 'Blues', waiting_for: names } }; };
        missing(['guitar', 'mic']);
        await advance(600);
        if (!asked() || el('ask-text').textContent !== 'guitar, mic: not connected.') fail('not asked: ' + el('ask-text').textContent);
        if (el('ask-record').textContent !== 'Record without them') fail(el('ask-record').textContent);
        missing(['mic']);
        await advance(600);
        if (el('ask-record').textContent !== 'Record without it') fail('one: ' + el('ask-record').textContent);
        await advance(120000);
        if (!asked()) fail('the question goes away without an answer');
        clickId('ask-record');
        await flush();
        if (sent('/record-anyway').length !== 1) fail('not recorded: ' + posts);
        await advance(600);
        if (asked()) fail('still asks during the take');
        state = { status: 'STANDBY', session: null };
        await advance(600);
        await pressRec();
        missing(['mic']);
        await advance(600);
        clickId('ask-cancel');
        await flush();
        if (sent('/cancel').length !== 1 || asked()) fail('not cancelled');
    } else if (scenario === 'computer-only') {
        if (el('profile-name').textContent !== 'Computer sound only ›') fail(el('profile-name').textContent);
        el('profile-list').classList.add('hidden'); // as in the page
        clickId('profile-name');
        await flush();
        if (!el('profile-list').innerHTML.includes('data-profile="computer-only">Computer sound only<')) fail(el('profile-list').innerHTML);
    } else if (scenario === 'not-connected') {
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues', not_connected: ['guitar', 'keys'] } };
        await advance(600);
        if (el('detail').textContent !== 'guitar, keys: not connected, not recorded. Check the cable or the app.' || el('detail').classList.contains('hidden')) fail('not told: ' + el('detail').textContent);
        state = { status: 'RECORDING', session: { song_name: 'Blues', not_connected: null } };
        await advance(600);
        if (!el('detail').classList.contains('hidden')) fail('still told once back: ' + el('detail').textContent);
    } else if (scenario === 'no-sound-at-all') {
        const names = ['guitar:[card:capture_1]', 'mic:[card:capture_2]', 'backingtrack:[]'];
        const hear = signal => { state = { status: 'RECORDING', session: { song_name: 'Blues', channel_names: names, signal } }; };
        const text = 'No sound yet from your instruments: check the cable and the volume.';
        await pressRec();
        hear({ guitar: false, mic: false, backingtrack: true });
        await advance(10000);
        if (el('detail').textContent) fail('too soon: ' + el('detail').textContent);
        await advance(8000);
        if (el('detail').textContent !== text) fail('not told: ' + el('detail').textContent);
        hear({ guitar: false, mic: true, backingtrack: true }); // the guitar input may be unused
        await advance(1000);
        if (el('detail').textContent) fail('one of them is enough: ' + el('detail').textContent);
        hear({ guitar: false, mic: false, backingtrack: true });
        await advance(30000);
        if (el('detail').textContent) fail('a rest in the music is not a fault: ' + el('detail').textContent);
        // The next take starts afresh; without the lights, nothing is known.
        state = { status: 'STANDBY', session: null };
        await advance(1200);
        await pressRec();
        hear(undefined);
        await advance(20000);
        if (el('detail').textContent) fail('told without knowing: ' + el('detail').textContent);
        hear({ guitar: false, mic: false, backingtrack: false });
        await advance(1200);
        if (el('detail').textContent !== text) fail('the sound of the last take counts: ' + el('detail').textContent);
    } else if (scenario === 'latest-other-page-stops') {
        // STOP from another tab, or from the tray: the mix comes after STANDBY.
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(2000);
        state = { status: 'STANDBY', session: null };
        await advance(3000);
        latestFile = 'New.flac';
        mixes++;
        await advance(1000);
        if (!latest().includes('New')) fail('the new take is missing: ' + latest());
        const reads = () => recordingsRead;
        const before = reads();
        await advance(5000);
        if (reads() !== before) fail('the list is read again for nothing');
    } else if (scenario === 'recording-breaks') {
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(3000);
        const text = 'Recording failed: it stopped by itself after 0:03, the disk is full. What was recorded is kept.';
        state = { status: 'ERROR', session: null, message: text };
        await advance(600);
        if (el('detail').textContent !== text || el('detail').classList.contains('hidden')) fail('not told: ' + el('detail').textContent);
        if (el('state').textContent !== 'Not recording') fail('state: ' + el('state').textContent);
        if (el('rec')['attr_aria-label'] === 'Stop') fail('STOP still offered');
        // The mix of what was kept comes later.
        latestFile = 'Kept.flac';
        mixes++;
        await advance(1000);
        if (!latest().includes('Kept')) fail('what was kept is not listed: ' + latest());
        if (el('detail').textContent !== text) fail('the warning went away by itself');
        // REC again: the page asks for the status once more before the session is ready.
        routes['/ready'] = () => ({ success: true, song: 'Next' });
        await pressRec();
        await advance(600);
        state = { status: 'RECORDING', session: { song_name: 'Next' } };
        await advance(2000);
        await pressRec(); // STOP
        state = { status: 'STANDBY', session: null };
        await advance(1200);
        if (el('detail').textContent) fail('the old warning is back after a good take: ' + el('detail').textContent);
    } else if (scenario === 'latest-actions') {
        for (const want of ['/api/files/download/Jam.flac', 'href="/recordings?remix=Jam.mkv"', 'data-backing-on="Jam.flac"', 'data-delete="Jam"']) {
            if (!latest().includes(want)) fail('no ' + want + ' in ' + latest());
        }
    } else if (scenario === 'latest-backing-on' || scenario === 'latest-backing-twice') {
        clickOn('backing-on', 'Jam.flac');
        if (scenario === 'latest-backing-twice') clickOn('backing-on', 'Jam.flac'); // before the answer
        await flush();
        if (sent('/api/backingtracks/convert').length !== 1) fail('posted ' + posts);
        if (el('backing-name').textContent !== 'Jam') fail('current: ' + el('backing-name').textContent);
        if (!el('backing-switch').classList.contains('on') || (scenario === 'latest-backing-on' && stored['jamcapture-backing-on'] !== 'true')) fail('switch not on');
        if (el('note').textContent !== 'REC will play Jam') fail('note: ' + el('note').textContent);
        if (!latest().includes('data-backing-off="Jam.flac"')) fail('icon not on: ' + latest());
        await pressRec();
        if (player.src !== '/bt/Jam.flac' || player.paused) fail('REC plays ' + player.src);
    } else if (scenario === 'latest-backing-off') {
        clickOn('url', '/bt/Jam.flac');
        if (player.paused) fail('the track does not play');
        clickOn('backing-off', 'Jam.flac');
        await flush();
        if (sent('/api/backingtracks/trash').length !== 1) fail('posted ' + posts);
        if (!player.paused) fail('player still on the track turned off');
        if (el('backing-name').textContent !== 'Blues') fail('current: ' + el('backing-name').textContent);
        if (el('note').textContent !== 'REC will play Blues') fail('note: ' + el('note').textContent);
        if (!latest().includes('data-backing-on="Jam.flac"')) fail('icon not off: ' + latest());
    } else if (scenario === 'latest-backing-off-loops') {
        clickOn('backing-off', 'Jam.flac');
        await flush();
        if (el('note').textContent !== 'Jam removed from the backing tracks. Its 2 loops are kept: they come back if you switch it on again. REC will play Blues') fail('note: ' + el('note').textContent);
    } else if (scenario === 'latest-delete') {
        clickOn('url', '/api/recording/Jam.flac');
        clickOn('delete', 'Jam');
        await flush();
        if (sent('/api/recordings/delete').join() !== '/api/recordings/delete?{"name":"Jam"}') fail('posted ' + posts);
        if (!player.paused) fail('player still on a deleted take');
        if (latest().includes('Jam')) fail('take still listed: ' + latest());
        if (!el('note').textContent.includes('trash')) fail('note: ' + el('note').textContent);
    } else if (scenario === 'backing-search-hidden') {
        clickId('backing-change');
        if (!el('backing-search').classList.contains('hidden')) fail('search shown for 5 tracks');
    } else if (scenario === 'backing-search' || scenario === 'backing-search-keys') {
        const list = () => el('backing-list').innerHTML;
        const search = el('backing-search');
        const key = k => document.on_keydown({ key: k, code: k === ' ' ? 'Space' : k, target: search, preventDefault() {} });
        const type = text => { search.value = text; search.dispatch('input'); };
        if (!search.classList.contains('hidden')) fail('search shown before "change"');
        search.value = 'old';
        clickId('backing-change');
        if (search.classList.contains('hidden') || search.value !== '') fail('search hidden or not empty: ' + search.value);
        if (document.activeElement !== search) fail('search without focus');
        if (scenario === 'backing-search-keys') {
            search.tagName = 'INPUT';
            key(' ');
            await flush();
            if (sent('/ready').length) fail('Space started a recording');
            key('Escape');
            if (!el('backing-list').classList.contains('hidden') || !search.classList.contains('hidden')) fail('Escape did not close the list');
        } else {
            if (!/<div class="row sub" data-select=/.test(list())) fail('only the words can be clicked: ' + list());
            type('blu');
            if (!list().includes('Blues.mp3') || !list().includes('Slow BLUES 2.mp3') || list().includes('a.mp3')) fail('blu: ' + list());
            type('zzz');
            if (!list().includes('No match')) fail('zzz: ' + list());
            key('Enter');
            await flush();
            if (sent('/api/backingtracks/select').length) fail('Enter without match posted ' + posts);
            type('slow');
            key('Enter');
            await flush();
            if (el('backing-name').textContent !== 'Slow BLUES 2') fail('Enter chose ' + el('backing-name').textContent);
            if (!el('backing-list').classList.contains('hidden') || !search.classList.contains('hidden')) fail('list still open');
        }
    } else if (scenario === 'backing-refreshed-after-error') {
        // REC can be pressed after an error: it must play the current track.
        state = { status: 'ERROR', session: null };
        await advance(600);
        backing.push(track('Phone.flac'));
        select('Phone.flac');
        await advance(2500);
        await pressRec();
        if (player.src !== '/bt/Phone.flac') fail('REC plays ' + player.src);
    } else if (scenario === 'browser-not-recognised' || scenario === 'browser-of-a-phone') {
        await advance(3000);
        if (!el('browser-ask').classList.contains('hidden')) fail('asks: ' + el('browser-ask-text').textContent);
    } else if (scenario === 'browser-not-ticked' || scenario === 'browser-chrome-not-ticked') {
        const id = scenario === 'browser-not-ticked' ? 'firefox' : 'chrome';
        const asks = () => !el('browser-ask').classList.contains('hidden');
        await advance(3000);
        if (!asks() || !el('browser-ask-text').textContent.includes(id)) fail('not told: ' + el('browser-ask-text').textContent);
        clickId('backing-switch');
        if (asks()) fail('told without a backing track');
        clickId('backing-switch');
        if (!asks()) fail('told again with it');
        clickId('browser-ask-tick');
        await flush();
        if (asks() || !apps.find(a => a.id === id).enabled) fail('one click is enough');
        if (apps.filter(a => a.enabled).length !== 1) fail('the others are not ticked');
    } else if (scenario === 'leaving-during-a-take') {
        // The browser that leaves the page stops playing: it asks before.
        const asks = () => { let asked = false; if (pageOn.beforeunload) pageOn.beforeunload({ preventDefault: () => { asked = true; } }); return asked; };
        if (asks()) fail('asks at rest');
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(3000);
        if (!asks()) fail('leaves without asking');
        state = { status: 'STANDBY' };
        await advance(1000);
        if (asks()) fail('asks after STOP');
        clickId('backing-switch');
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(3000);
        if (asks()) fail('asks without a backing track');
    } else if (scenario === 'backing-cannot-play') {
        // A damaged file: said during the take, which goes on.
        const play = player.play;
        player.play = () => Promise.reject(new Error('no supported source'));
        await pressRec();
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(3000);
        const detail = () => (el('detail').classList.contains('hidden') ? '' : el('detail').textContent);
        if (!detail().includes('Could not play the backing track')) fail('during the take: ' + detail());
        if (!el('card').classList.contains('rec') || el('card').classList.contains('error')) fail('the take goes on');
        state.session.not_connected = ['guitar'];
        await advance(1000);
        if (!detail().includes('Could not play') || !detail().includes('guitar: not connected')) fail('both: ' + detail());
        // The next take, started from another page, has nothing to do with it.
        await pressRec();
        player.play = play;
        await advance(1000);
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(1000);
        if (detail()) fail('the next take: ' + detail());
    } else if (scenario === 'server-closed') {
        // JamCapture is closed, its page is still there: REC cannot work.
        await advance(1000);
        down = true;
        await pressRec();
        if (el('detail').textContent !== 'JamCapture does not answer') fail('REC says: ' + el('detail').textContent);
        await advance(3500);
        if (el('state').textContent !== 'JamCapture does not answer') fail('state: ' + el('state').textContent);
        if (el('detail').textContent !== 'Start it again, unless it comes back by itself.') fail('detail: ' + el('detail').textContent);
        down = false;
        await advance(1000);
        if (el('state').textContent !== 'Ready to record' || el('detail').textContent) fail('back: ' + el('state').textContent + ', ' + el('detail').textContent);
    } else if (scenario === 'server-gone') {
        // JamCapture dies during a take: the page must not go on saying that it records.
        state = { status: 'RECORDING', session: { song_name: 'Blues' } };
        await advance(5000);
        down = true;
        await advance(1000);
        if (el('state').textContent !== 'Recording') fail('a short silence is not worth a word: ' + el('state').textContent);
        await advance(3000);
        const at = el('timer').textContent;
        if (el('state').textContent !== 'JamCapture does not answer') fail('state: ' + el('state').textContent);
        if (!el('detail').textContent.includes('Start it again') || el('detail').classList.contains('hidden')) fail('detail: ' + el('detail').textContent);
        if (!el('card').classList.contains('error') || el('card').classList.contains('rec')) fail('still looks like a recording');
        await advance(5000);
        if (el('timer').textContent !== at) fail('the time goes on: ' + at + ' to ' + el('timer').textContent);
        // It was only frozen: the recording is still there.
        down = false;
        await advance(1000);
        if (el('state').textContent !== 'Recording' || el('detail').textContent) fail('back: ' + el('state').textContent + ', ' + el('detail').textContent);
        down = true;
        await advance(4000);
        down = false; // started again
        state = { status: 'STANDBY', session: null };
        await advance(1000);
        if (el('state').textContent !== 'Ready to record' || el('detail').textContent) fail('again: ' + el('state').textContent + ', ' + el('detail').textContent);
    } else if (scenario === 'backing-list-error') {
        // A list that cannot be read is not an empty one.
        backingFails = true;
        await advance(2500);
        if (el('backing-name').textContent !== 'Blues') fail('current lost: ' + el('backing-name').textContent);
        clickOn('select', 'Blues.mp3');
        await flush();
        if (el('backing-name').textContent !== 'Blues') fail('current lost after a choice: ' + el('backing-name').textContent);
    } else if (scenario === 'latest-rename-backing') {
        // The renamed copy has a new address at once, not at the next refresh.
        clickOn('backing-on', 'Jam.flac');
        await flush();
        clickOn('rename', 'Jam');
        const input = el('rename-input');
        input.value = 'Slow';
        backing = backing.map(b => (b.name === 'Jam.flac' ? Object.assign(track('Slow.flac'), { is_selected: true }) : b));
        document.on_keydown({ key: 'Enter', target: input, preventDefault() {} });
        await flush();
        if (el('backing-name').textContent !== 'Slow') fail('current: ' + el('backing-name').textContent);
    } else if (scenario === 'backing-refreshed-on-return') {
        // Changed from the phone: this page follows, at once when it comes
        // back, within a few seconds when it stayed in view.
        backing.push(track('Jam.flac'));
        select('Jam.flac');
        document.on_visibilitychange();
        await flush();
        if (el('backing-name').textContent !== 'Jam') fail('on return: ' + el('backing-name').textContent);
        // Downloaded from a link: its name opens the page.
        backing = backing.map(b => (b.name === 'Jam.flac' ? Object.assign({}, b, { settings: Object.assign({}, b.settings, { link: 'https://example.com/jam' }) }) : b));
        document.on_visibilitychange();
        await flush();
        if (!/<a href="https:\/\/example.com\/jam"[^>]*>Jam<\/a>/.test(el('backing-name').innerHTML)) fail('no link: ' + el('backing-name').innerHTML);
        select('Blues.mp3');
        await advance(2500);
        if (el('backing-name').textContent !== 'Blues') fail('in view: ' + el('backing-name').textContent);
        await pressRec();
        select('Jam.flac');
        document.on_visibilitychange();
        await advance(2500);
        if (el('backing-name').textContent !== 'Blues') fail('changed during a session');
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
