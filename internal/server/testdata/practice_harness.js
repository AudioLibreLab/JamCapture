// Runs web/static/practice.js in node with a fake page, player and server:
//   node practice_harness.js <practice.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;
function fail(msg) { console.log(msg); process.exit(0); }
const flush = async () => { for (let i = 0; i < 60; i++) await Promise.resolve(); };

const elements = {};
const document = { hidden: false, activeElement: null, on: {},
    getElementById: id => elements[id] || (elements[id] = makeEl(id)),
    addEventListener: (n, f) => { document.on[n] = f; } };
function makeEl(id) {
    const classes = new Set();
    const on = {};
    return { id, tagName: /-time$|^tune$|^volume$|^loop-name$|^track-search$/.test(id) ? 'INPUT' : /^speed$|^loop-choice$/.test(id) ? 'SELECT' : 'DIV', type: /^tune$|^volume$/.test(id) ? 'range' : 'text',
        value: '', textContent: '', disabled: false,
        classList: { add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c),
            toggle: (c, v) => (v ? classes.add(c) : classes.delete(c)) },
        textContent: '', innerHTML: '', dataset: {}, setAttribute() {}, after() {}, focus() { document.activeElement = this; }, select() {}, blur() { document.activeElement = null; },
        addEventListener: (n, f) => { on[n] = f; },
        fire(n, e) { on[n](Object.assign({ target: this }, e)); } };
}
const $ = document.getElementById;

const player = { paused: true, currentTime: 0, duration: 60, exact: true, outline: {}, url: null, set: null, seeks: [], on: {},
    load(url, set) { this.url = url; this.set = set; }, unload() { this.url = null; },
    setSettings(set) { this.set = set; }, prepare: () => Promise.resolve(),
    part: null, hears: 0, hear(part) { this.part = part; this.hears++; },
    startPoint() { return this.set.loop.start; },
    play() { this.paused = false; return Promise.resolve(); }, pause() { this.paused = true; },
    addEventListener() {} };
let hooks = null;
let line = null;          // the row with the line under it
let lineDoes = null;      // what its button and its bar do
const wave = { set() {}, zoom() {}, dragging: false, near: null, focus(t, s) { this.near = `${t} ${s}`; }, unfocus() { this.near = null; } };
const store = {};
let storeBroken = false;

let track = { name: 'Blues.mp3', stream_url: '/bt/Blues.mp3', is_selected: true,
    settings: { loop: { enabled: false, start: 0, end: 0 }, speed: 100 } };
let others = [];          // the tracks that are not selected
const selects = [];
let status = 'STANDBY';
let refuse = false;
let oldServer = false;    // does not know the saved loops
let hold = null;
const saved = [];
let poll = null;
const localStorage = {
    getItem: k => { if (storeBroken) throw new Error('blocked'); return k in store ? store[k] : null; },
    setItem: (k, v) => { if (storeBroken) throw new Error('blocked'); store[k] = v; }, removeItem: k => { delete store[k]; } };
const context = { document, localStorage, Math, Number, Object, String, JSON, Promise, Error, console,
    setTimeout: (f, ms) => { if (ms === 1000) poll = f; return 1; }, clearTimeout() {}, requestAnimationFrame() {},
    JCProgress: (p, does) => { lineDoes = does; return { show(row) { line = row; } }; },
    JCPlayer: () => player, JCWaveform: (c, h) => { hooks = h; return wave; },
    fetch: async (url, options) => {
        const answer = data => ({ json: () => Promise.resolve(data) });
        if (url === '/status') return answer({ status });
        if (url === '/api/backingtracks') return answer({ backingtracks: (track ? [track] : []).concat(others) });
        if (url === '/api/backingtracks/select') {
            if (refuse) return answer({ success: false, error: 'disk full' });
            const { name } = JSON.parse(options.body);
            selects.push(`${name} after ${saved.length}`);
            const chosen = others.find(t => t.name === name);
            others = others.filter(t => t !== chosen).concat(track ? [Object.assign({}, track, { is_selected: false })] : []);
            track = Object.assign({}, chosen, { is_selected: true });
            return answer({ success: true });
        }
        if (url === '/api/backingtracks/settings') {
            if (hold) await hold;
            if (refuse) return answer({ success: false, error: 'disk full' });
            saved.push(JSON.parse(options.body));
            return answer(oldServer ? { success: true } : { success: true, loops_kept: true });
        }
        fail('unexpected request ' + url);
    } };
context.window = context;
context.matchMedia = () => ({ matches: true });
const other = name => ({ name, stream_url: '/bt/' + name, is_selected: false, settings: { loop: { enabled: false, start: 0, end: 0 }, speed: 80 } });
if (/^choose-track|^no-track/.test(scenario)) others = [other('Slow <b>.flac'), other('Funk.mp3')];
if (scenario === 'choose-track-search') others = ['A', 'B', 'C', 'D', 'Slow'].map(n => other(n + '.mp3'));
if (scenario === 'saved-passage') track.settings = { loop: { enabled: true, start: 12.5, end: 20.25 }, speed: 70, transpose: -3, tune: 8 };
if (scenario === 'hear-while-loading') { track.settings.loop = { enabled: true, start: 10, end: 90 }; player.duration = NaN; }
if (scenario === 'pitch-not-here') { player.exact = false; track.settings.transpose = 2; }
if (scenario === 'no-track') track = null;
if (scenario === 'saved-loops-there') track.settings = { loop: { enabled: true, start: 5, end: 9 }, speed: 60,
    loops: [{ name: 'Intro', start: 0, end: 4, speed: 100 }, { name: '<Solo> "1"', start: 5, end: 9, speed: 60 }] };
if (scenario === 'saved-loops-full') track.settings.loops = Array.from({ length: 50 }, (_, i) => ({ name: 'L' + i, start: i, end: i + 1, speed: 100 }));
if (scenario === 'hear-seconds') store['jamcapture-hear-seconds'] = '5';
if (scenario === 'hear-edges') storeBroken = true;
const fakePlayer = context.JCPlayer;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'player.js'), 'utf8'), context); // JCFormatMs
context.JCPlayer = fakePlayer;
vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'names.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'loops.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);

const key = (k, target) => document.on.keydown({ key: k, target: target || $('body'), preventDefault() {} });
const type = (id, text) => { $(id).value = text; $(id).fire('change'); };
const loop = () => { const l = player.set.loop; return `${l.enabled ? 'on' : 'off'} ${l.start} ${l.end}`; };
const choices = () => [...$('loop-choice').innerHTML.matchAll(/<option value="([^"]*)">([^<]*)</g)].map(m => ({ value: m[1], label: m[2] }));
const unescape = t => t.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&amp;/g, '&');
// The saved loops of the list, the chosen one with a star.
const names = () => choices().filter(o => o.value.startsWith('loop:')).map(o => o.value.slice(5) + (unescape(o.value) === $('loop-choice').value ? '*' : '')).join();
const choose = value => { $('loop-choice').value = value; $('loop-choice').fire('change'); };
const press = (kind, value) => (kind === 'loop' ? choose('loop:' + value) : $('loop-' + kind).fire('click'));
const keep = name => { $('loop-save').fire('click'); if (name) $('loop-name').value = name; $('loop-name').fire('keydown', { key: 'Enter', preventDefault() {} }); };
const part = () => { const p = player.part; return p ? `${p.from}-${p.end} ${p.start}-${p.until}` : 'none'; };
const shown = id => !$(id).classList.contains('hidden');
const lit = id => $(id).classList.contains('on');
const rows = () => [...$('track-list').innerHTML.matchAll(/data-select="([^"]*)"/g)].map(m => unescape(m[1])).join();
const pick = name => $('track-list').fire('click', { target: { closest: () => ({ dataset: { select: name } }) } });
const expect = (what, got, want) => { if (got !== want) fail(`${what}: ${got}, want ${want}`); };

(async () => {
    await flush();
    if (scenario === 'by-ear') {
        key(' ');
        if (player.paused) fail('space does not play');
        player.currentTime = 10.1234;
        key('a');
        expect('A alone', loop(), 'off 0 0');
        expect('A shown', $('a-time').value, '0:10.123');
        player.currentTime = 14;
        $('b-here').fire('click');
        expect('A and B', loop(), 'on 10.123 14');
        await flush();
        const last = saved[saved.length - 1];
        expect('saved', JSON.stringify(last), '{"name":"Blues.mp3","loop":{"enabled":true,"start":10.123,"end":14},"speed":100,"transpose":0,"tune":0,"volume":100}');
    } else if (scenario === 'restart') {
        const restart = () => lineDoes.restart();
        expect('no line before it plays', line, null);
        $('play').fire('click');
        expect('the line under the play button', line && line.id, 'transport');
        $('play').fire('click');
        expect('still there on pause', line && line.id, 'transport');
        player.currentTime = 30;
        expect('a triangle, as on the other pages', $('play').textContent, '▶');
        restart();
        expect('the whole song', `${player.currentTime} ${player.paused}`, '0 false');
        type('a-time', '10'); type('b-time', '14');
        player.currentTime = 13;
        restart();
        expect('the loop, while playing', `${player.currentTime} ${player.paused}`, '10 false');
        key('l');
        player.pause();
        player.currentTime = 40;
        restart();
        expect('the passage, loop off, paused', `${player.currentTime} ${player.paused}`, '10 false');
        $('hear-join').fire('click');
        player.currentTime = 13;
        restart();
        expect('no longer the join', `${part()} ${player.currentTime}`, 'none 10');
        $('hear-join').fire('click');
        lineDoes.seek(20);
        expect('the bar', `${part()} ${player.currentTime}`, 'none 20');
        choose('whole');
        player.currentTime = 30;
        restart();
        expect('the whole song again', player.currentTime, 0);
        await poll();
        expect('two bars while it plays', `${$('play').textContent} ${$('play').title}`, '❚❚ Pause');
        status = 'RECORDING';
        await poll();
        expect('no line while recording', line, null);
    } else if (scenario === 'loop-off-past-b') {
        type('a-time', '10'); type('b-time', '14');
        key('l');
        expect('loop off', loop(), 'off 10 14');
        player.currentTime = 18;
        key('b');
        expect('B further', loop(), 'off 10 18');
        key('l');
        expect('loop on', loop(), 'on 10 18');
    } else if (scenario === 'typed-times') {
        type('a-time', '0:10,5'); type('b-time', '1:02.5');
        expect('after the end', loop(), 'on 10.5 60');
        type('b-time', '0:20.25');
        expect('typed', loop(), 'on 10.5 20.25');
        type('b-time', 'abc');
        expect('nonsense', loop(), 'on 10.5 20.25');
        expect('field back', $('b-time').value, '0:20.250');
        type('b-time', '5');
        expect('B before A', loop(), 'on 10.5 20.25');
        type('a-time', '30');
        expect('A after B', loop(), 'off 0 0');
        expect('B gone', $('b-time').value, '');
    } else if (scenario === 'steps') {
        type('a-time', '10'); type('b-time', '10.1');
        $('a-plus').fire('click', { shiftKey: false, altKey: false });
        $('a-plus').fire('click', { altKey: true });
        $('b-plus').fire('click', { shiftKey: true });
        $('b-minus').fire('click', {});
        expect('steps', loop(), 'on 10.011 10.19');
        for (let i = 0; i < 30; i++) $('b-minus').fire('click', {});
        if (player.set.loop.end - player.set.loop.start < 0.05 - 1e-9) fail('markers crossed: ' + loop());
    } else if (scenario === 'whole-track') {
        key('l');
        expect('whole track', loop(), 'on 0 0');
        $('a-here').fire('click');
        key('l');
        expect('A alone does not loop', loop(), 'off 0 0');
        $('clear').fire('click');
        expect('A cleared', $('a-time').value, '');
    } else if (scenario === 'drag') {
        type('a-time', '20'); type('b-time', '30');
        await flush();
        const before = saved.length;
        hooks.move('a', 22); hooks.move('a', 25);
        await flush();
        expect('requests while dragging', saved.length, before);
        hooks.done();
        await flush();
        expect('dragged', loop(), 'on 25 30');
        expect('requests', saved.length, before + 1);
        hooks.move('a', 40); hooks.done();
        expect('A stops before B', loop(), 'on 29.95 30');
    } else if (scenario === 'undo') {
        if (shown('undo')) fail('offered with nothing to undo');
        const z = target => document.on.keydown({ key: 'z', ctrlKey: true, target: target || $('body'), preventDefault() {} });
        type('a-time', '10'); type('b-time', '20');
        for (let i = 0; i < 5; i++) $('b-plus').fire('click', {});
        hooks.move('a', 11); hooks.move('a', 15); hooks.done();
        $('clear').fire('click');
        expect('cleared', loop(), 'off 0 0');
        if (!shown('undo') || shown('clear') || !shown('clear-row')) fail('no undo after clear');
        $('undo').fire('click');
        expect('clear undone', loop(), 'on 15 20.05');
        z();
        expect('drag undone in one go', loop(), 'on 10 20.05');
        z($('a-time'));
        expect('while typing, the field undoes itself', loop(), 'on 10 20.05');
        z();
        expect('the steps undone in one go', loop(), 'on 10 20');
        type('a-time', '30'); // B goes
        z();
        expect('B is back', loop(), 'on 10 20');
        await flush();
        expect('saved', JSON.stringify(saved[saved.length - 1].loop), '{"enabled":true,"start":10,"end":20}');
        type('b-time', '20'); // no change
        z();
        expect('a change of nothing is not undone', $('b-time').value, '');
        z(); z();
        expect('all undone', $('a-time').value, '');
        if (shown('undo') || shown('clear-row')) fail('still offered');
    } else if (scenario === 'speed') {
        const list = () => $('speed').value + ' ' + ($('speed').innerHTML.match(/>([^<]*saved)</) || ['', 'none'])[1];
        expect('at first', list(), '100 none');
        $('speed').value = '70'; $('speed').fire('change');
        await flush();
        expect('heard and saved', player.set.speed + ' ' + saved.map(s => s.speed).join(), '70 70');
        type('a-time', '20'); type('b-time', '30');
        keep('Solo');
        $('speed').value = '55'; $('speed').fire('change');
        expect('the speed of the loop is marked', list(), '55 70 % · saved');
        expect('still the same loop', names(), 'Solo*');
        if (!shown('loop-update')) fail('no way to give it this speed');
        $('loop-update').fire('click');
        expect('its new speed', list(), '55 none');
    } else if (scenario === 'song-speed') {
        const last = () => saved[saved.length - 1];
        if (shown('speed-save')) fail('offered with nothing to save');
        $('speed').value = '85'; $('speed').fire('change');
        if (!shown('speed-save')) fail('not offered');
        $('speed-save').fire('click');
        await flush();
        expect('saved', last().song_speed + ' ' + shown('speed-save'), '85 false');
        type('a-time', '20'); type('b-time', '30');
        $('speed').value = '60'; $('speed').fire('change');
        if (shown('speed-save')) fail('offered for a loop: it has Update');
        keep('Solo');
        choose('whole');
        await flush();
        expect('the song has its speed back', $('speed').value + ' ' + last().song_speed, '85 85');
        choose('loop:Solo');
        expect('and the loop its own', $('speed').value, '60');
    } else if (scenario === 'volume') {
        expect('never set', $('volume').value + ' ' + $('volume-value').textContent, '100 100 %');
        $('volume').value = '60'; $('volume').fire('input');
        expect('heard at once, not saved yet', player.set.volume + ' ' + $('volume-value').textContent + ' ' + saved.length, '60 60 % 0');
        $('volume').fire('change');
        await flush();
        expect('saved', saved.map(s => s.volume).join(), '60');
        type('a-time', '20'); type('b-time', '30');
        keep('Solo');
        choose('whole');
        choose('loop:Solo');
        await flush();
        expect('the same for the song and its loops', saved.map(s => s.volume).join().replace(/^(60,)*60$/, 'all 60'), 'all 60');
        if (saved.some(s => (s.loops || []).some(l => 'volume' in l))) fail('a loop has its own volume');
        track = Object.assign({}, track, { settings: { loop: { enabled: false, start: 0, end: 0 }, speed: 100, volume: 35, link: 'https://example.com/a' } });
        document.on.visibilitychange();
        await flush();
        expect('changed elsewhere', $('volume').value + ' ' + player.set.volume, '35 35');
        if (!/<a href="https:\/\/example.com\/a"/.test($('track-name').innerHTML)) fail('no link: ' + $('track-name').innerHTML);
    } else if (scenario === 'pitch') {
        for (let i = 0; i < 14; i++) $('transpose-plus').fire('click');
        expect('at most an octave', player.set.transpose, 12);
        $('transpose-value').fire('click');
        expect('original key', player.set.transpose, 0);
        $('transpose-minus').fire('click');
        await flush();
        expect('saved key', saved[saved.length - 1].transpose, -1);
        const before = saved.length;
        $('tune').value = '-20'; $('tune').fire('input');
        expect('live', player.set.tune, -20);
        await flush();
        expect('requests while sliding', saved.length, before);
        $('tune').fire('change');
        await flush();
        expect('saved tuning', saved[saved.length - 1].tune + ' ' + saved[saved.length - 1].transpose, '-20 -1');
        $('tune-value').fire('click');
        expect('tuning back', player.set.tune + ' ' + player.set.transpose, '0 -1');
    } else if (scenario === 'pitch-not-here') {
        if (!['transpose-minus', 'transpose-plus', 'transpose-value', 'tune', 'tune-value'].every(id => $(id).disabled)) fail('offered without effect');
        if ($('approx').classList.contains('hidden')) fail('not said');
        key('l');
        await flush();
        expect('kept for the computer', saved[0].transpose, 2);
    } else if (scenario === 'last-save-wins') {
        let release;
        hold = new Promise(r => { release = r; });
        for (const s of ['95', '90', '85']) { $('speed').value = s; $('speed').fire('change'); }
        await flush();
        hold = null; release();
        await flush();
        expect('last saved', saved[saved.length - 1].speed, 85);
        if (saved.length > 2) fail(saved.length + ' requests for 3 quick changes');
    } else if (scenario === 'save-error') {
        refuse = true;
        key('l');
        await flush();
        if ($('note').classList.contains('hidden') || !/disk full/.test($('note').textContent)) fail('error not shown');
    } else if (scenario === 'recording') {
        key(' ');
        status = 'READY';
        poll(); await flush();
        if (!player.paused) fail('plays into the recording');
        key(' ');
        if (!player.paused || !$('play').disabled) fail('can play while recording');
        if (shown('track-change')) fail('can change the track while recording');
        if ($('blocked').classList.contains('hidden')) fail('does not say why');
        status = 'STANDBY';
        poll(); await flush();
        key(' ');
        if (player.paused) fail('still blocked after the recording');
    } else if (scenario === 'typing') {
        key(' ', $('a-time')); key('a', $('a-time'));
        if (!player.paused || player.set.loop.enabled || $('a-time').value) fail('keys act while typing a time');
        key('l', $('speed'));
        expect('letters pick in an open list', loop(), 'off 0 0');
        key('l', $('tune'));
        expect('keys on the slider', loop(), 'on 0 0');
    } else if (scenario === 'saved-passage') {
        expect('loaded', loop() + ' ' + player.set.speed, 'on 12.5 20.25 70');
        expect('pitch', player.set.transpose + ' ' + player.set.tune, '-3 8');
        expect('pitch shown', $('transpose-value').textContent + ' ' + $('tune-value').textContent, '−3 +8');
        expect('starts at A', player.currentTime, 12.5);
        expect('requests', saved.length, 0);
    } else if (scenario === 'no-track') {
        expect('title', $('track-name').textContent, 'Choose a backing track');
        if (!shown('track-chooser')) fail('the list is not there');
        key(' '); key('a');
        if (!player.paused || saved.length) fail('acts without a track');
        $('track-search').fire('keydown', { key: 'Escape' });
        if (!shown('track-chooser')) fail('Escape leaves an empty page');
        pick('Funk.mp3'); await flush();
        expect('chosen', player.url, '/bt/Funk.mp3');
        if (!shown('practice') || shown('track-chooser')) fail('the track does not replace the list');
    } else if (scenario === 'choose-track') {
        if (shown('track-chooser')) fail('the list is open at once');
        $('track-change').fire('click');
        if (!shown('track-chooser') || shown('track-search')) fail('no list, or a search for three tracks');
        expect('list', rows(), 'Blues.mp3,Slow <b>.flac,Funk.mp3');
        key(' ');
        let release;
        hold = new Promise(r => { release = r; });
        player.currentTime = 10; key('a');
        player.currentTime = 14; key('b'); // still being saved, for Blues
        pick('Slow <b>.flac'); await flush();
        expect('waits for the save', selects.length, 0);
        release(); await flush();
        expect('chosen', selects.join(), 'Slow <b>.flac after 2');
        expect('saved for', saved.map(s => s.name).join(), 'Blues.mp3,Blues.mp3');
        expect('played', `${player.url} ${player.set.speed} ${player.paused}`, '/bt/Slow <b>.flac 80 true');
        if (shown('track-chooser')) fail('the list stays open');
        refuse = true;
        $('track-change').fire('click'); pick('Funk.mp3'); await flush();
        expect('refused', `${player.url} ${/disk full/.test($('note').textContent)}`, '/bt/Slow <b>.flac true');
    } else if (scenario === 'choose-track-search') {
        $('track-change').fire('click');
        if (!shown('track-search')) fail('no search for six tracks');
        $('track-search').value = 'sLo'; $('track-search').fire('input');
        expect('found', rows(), 'Slow.mp3');
        $('track-search').value = 'x'; $('track-search').fire('input');
        if (!/No match/.test($('track-list').innerHTML)) fail($('track-list').innerHTML);
        $('track-search').fire('keydown', { key: 'Escape' });
        if (shown('track-chooser')) fail('Escape does not close');
    } else if (scenario === 'other-device') {
        track = Object.assign({}, track, { settings: { loop: { enabled: true, start: 1, end: 2 }, speed: 80 } });
        player.paused = false;
        document.on.visibilitychange(); await flush();
        expect('while playing', loop(), 'off 0 0');
        player.paused = true;
        document.on.visibilitychange(); await flush();
        expect('at rest', loop(), 'on 1 2');
    } else if (scenario === 'saved-loops') {
        if (shown('loop-row') || shown('new-row')) fail('shown with nothing to save');
        type('a-time', '20'); type('b-time', '30');
        if (shown('loop-row') || !shown('new-row') || !shown('loop-save')) fail('no way to save');
        $('speed').value = '60'; $('speed').fire('change');
        $('loop-save').fire('click');
        if (shown('loop-save') || $('loop-save').textContent !== 'Save this loop') fail('while naming: ' + $('loop-save').textContent);
        if (!shown('loop-edit') || $('loop-name').value !== 'Loop 1') fail('proposed: ' + $('loop-name').value);
        $('loop-name').value = ' Solo ';
        $('loop-name').fire('keydown', { key: 'Enter', preventDefault() {} });
        if (shown('loop-edit') || names() !== 'Solo*') fail('saved: ' + names());
        await flush();
        expect('sent', JSON.stringify(saved[saved.length - 1].loops), '[{"name":"Solo","start":20,"end":30,"speed":60}]');
        type('a-time', '2'); type('b-time', '6');
        expect('what it does', $('loop-save').textContent, 'Save as new loop');
        $('speed').value = '100'; $('speed').fire('change');
        await flush();
        if ('loops' in saved[saved.length - 1]) fail('sent again though unchanged');
        if (!shown('loop-update') || false) fail('update not offered: ' + $('loop-update').textContent);
        keep('Intro');
        expect('in the order of the song', names(), 'Intro*,Solo');
        if (shown('loop-update')) fail('update offered for the loop just saved');
        player.paused = false;
        press('loop', 'Solo');
        expect('loaded', loop() + ' ' + player.set.speed, 'on 20 30 60');
        expect('lit', names(), 'Intro,Solo*');
        if (!shown('loop-row') || shown('loop-update') || shown('new-row')) fail('nothing changed: only rename and delete');
        expect('plays from A', player.currentTime, 20);
        $('undo').fire('click');
        expect('load undone', loop() + ' ' + player.set.speed + ' ' + names(), 'on 2 6 100 Intro*,Solo');
        // Refused: a name taken, an empty one.
        keep('Solo');
        if (!shown('loop-edit') || names() !== 'Intro*,Solo') fail('two of the same name');
        $('loop-name').value = '  ';
        $('loop-name').fire('keydown', { key: 'Enter', preventDefault() {} });
        if (!shown('loop-edit')) fail('saved without a name');
        $('loop-name').fire('keydown', { key: 'Escape', preventDefault() {} });
        if (shown('loop-edit') || names() !== 'Intro*,Solo') fail('not cancelled');
    } else if (scenario === 'saved-loops-there') {
        // Drawn again between the press and the release, a button loses its click.
        let drawn = 0;
        let html = $('loop-choice').innerHTML;
        Object.defineProperty($('loop-choice'), 'innerHTML', { get: () => html, set: v => { html = v; drawn++; } });
        poll(); await flush();
        expect('drawn again without a change', drawn, 0);
        expect('shown, the one on the screen lit', names(), 'Intro,&lt;Solo&gt; &quot;1&quot;*');
        $('b-plus').fire('click', { shiftKey: true });
        $('loop-update').fire('click');
        await flush();
        expect('updated', saved[saved.length - 1].loops[1].end, 9.1);
        if (shown('loop-update')) fail('still offered');
        press('rename');
        expect('name to change', $('loop-name').value, '<Solo> "1"');
        $('loop-name').value = 'Solo';
        $('loop-name').fire('keydown', { key: 'Enter', preventDefault() {} });
        expect('renamed', names(), 'Intro,Solo*');
        press('delete');
        await flush();
        expect('deleted', names() + ' ' + saved[saved.length - 1].loops.length, 'Intro 1');
        $('undo').fire('click');
        expect('delete undone', names(), 'Intro,Solo*');
        if (shown('note')) fail('still says: ' + $('note').textContent);
        $('undo').fire('click');
        $('undo').fire('click');
        expect('rename and update undone', names() + ' ' + loop(), 'Intro,&lt;Solo&gt; &quot;1&quot; on 5 9.1');
        expect('told in the list', choices().pop().label, '&lt;Solo&gt; &quot;1&quot;, changed · 0:05 – 0:09');
        await flush();
        expect('the undo is saved', saved[saved.length - 1].loops[1].end, 9);
        // Refused by the server: sent again with the next change.
        refuse = true;
        press('delete');
        await flush();
        refuse = false;
        key('l');
        await flush();
        expect('sent again', saved[saved.length - 1].loops.length, 1);
        press('loop', 'Intro');
        press('delete');
        await flush();
        expect('the last one', JSON.stringify(saved[saved.length - 1].loops), '[]');
    } else if (scenario === 'whole-song') {
        expect('at first', choices().map(o => o.label).join(), 'Whole song');
        if (shown('loop-row')) fail('the whole song can be renamed');
        type('a-time', '20'); type('b-time', '30');
        expect('the passage is in the list', $('loop-choice').value + ' ' + choices().map(o => o.label).join(), 'passage Whole song,A–B, not saved · 0:20 – 0:30');
        choose('whole');
        expect('whole song, repeated', loop(), 'on 0 0');
        expect('the passage stays in the list', choices().map(o => o.label).join(), 'Whole song,A–B, not saved · 0:20 – 0:30');
        choose('passage');
        expect('passage again', loop(), 'on 20 30');
        key('l');
        expect('Loop off keeps the choice', loop() + ' ' + $('loop-choice').value, 'off 20 30 passage');
        choose('whole');
        expect('Loop stays off', loop(), 'off 0 0');
        $('undo').fire('click');
        expect('undone', loop(), 'off 20 30');
        $('clear').fire('click');
        expect('cleared: gone from the list too', choices().length, 1);
        await flush();
        if (saved.some(b => 'loops' in b)) fail('the loops are sent though unchanged');
    } else if (scenario === 'help') {
        const pops = [$('help-picture'), $('help-loop')];
        pops.forEach(p => p.classList.add('hidden'));
        document.querySelectorAll = () => pops;
        const click = (sel, el) => document.on.click({ target: { closest: s => (s === sel ? el : null) } });
        const button = id => ({ dataset: { help: id }, blur() {} });
        const open = () => pops.filter(p => !p.classList.contains('hidden')).map(p => p.id).join();
        click('[data-help]', button('help-loop'));
        expect('opened', open(), 'help-loop');
        click('.popover', {});
        expect('a click in the text', open(), 'help-loop');
        click('[data-help]', button('help-picture'));
        expect('one at a time', open(), 'help-picture');
        click('[data-help]', button('help-picture'));
        expect('closed by its button', open(), '');
        click('[data-help]', button('help-loop'));
        click('none', null);
        expect('closed by a click elsewhere', open(), '');
    } else if (scenario === 'same-place') {
        // The buttons are always about the loop the list shows.
        type('a-time', '20'); type('b-time', '30');
        $('speed').value = '70'; $('speed').fire('change');
        keep('Solo');
        $('speed').value = '50'; $('speed').fire('change');
        keep('Solo slow');
        press('loop', 'Solo');
        $('speed').value = '50'; $('speed').fire('change');
        expect('slower, still Solo', names(), 'Solo*,Solo slow');
        press('delete');
        expect('it is the one deleted', names(), 'Solo slow*');
        $('undo').fire('click');
        type('b-time', '40');
        $('speed').value = '100'; $('speed').fire('change');
        keep('Long');
        press('loop', 'Solo');
        type('b-time', '40'); // now at the place of another loop
        expect('shown', names(), 'Solo,Solo slow,Long*');
        press('delete');
        expect('the one shown is deleted', names(), 'Solo,Solo slow');
    } else if (scenario === 'saved-loops-old-server') {
        oldServer = true;
        type('a-time', '20'); type('b-time', '30');
        await flush();
        if ($('note').textContent) fail('complains without a saved loop: ' + $('note').textContent);
        keep('Solo');
        await flush();
        if (!shown('note') || !/not kept/.test($('note').textContent)) fail('says nothing: ' + $('note').textContent);
        oldServer = false;
        key('l');
        await flush();
        expect('sent again', JSON.stringify(saved[saved.length - 1].loops.map(l => l.name)), '["Solo"]');
    } else if (scenario === 'saved-loops-full') {
        type('a-time', '20'); type('b-time', '30');
        if (shown('loop-save')) fail('a 51st loop is offered: every save would be refused');
        press('loop', 'L7');
        press('delete');
        type('b-time', '31');
        if (!shown('loop-save')) fail('no way to save after a delete');
    } else if (scenario === 'hear') {
        if (shown('hear-row')) fail('shown before A is set');
        type('a-time', '10');
        if (!shown('hear-row') || shown('hear-join')) fail('A alone: only Hear A');
        await flush();
        const before = saved.length;
        $('hear-a').fire('click');
        expect('at A', part(), '10-12 10-12');
        if (player.paused || !lit('hear-a')) fail('does not play, or not lit');
        expect('picture', wave.near, '10 2');
        await flush();
        expect('saved', saved.length, before);
        type('b-time', '30');
        expect('B set, A still heard', part(), '10-12 10-12');
        $('hear-join').fire('click');
        expect('join', part(), '28-30 10-12');
        expect('picture on B', wave.near, '30 2');
        if (lit('hear-a') || !lit('hear-join')) fail('the wrong button is lit');
        $('b-minus').fire('click', {});
        expect('B moved', part(), '27.99-29.99 10-12');
        const hears = player.hears;
        $('speed').value = '70'; $('speed').fire('change');
        expect('speed starts it again', player.hears, hears);
        $('hear-join').fire('click');
        if (part() !== 'none' || player.paused || lit('hear-join') || wave.near) fail('no way back to the loop');
        expect('the loop is as before', loop(), 'on 10 29.99');
    } else if (scenario === 'hear-edges') {
        type('a-time', '10'); type('b-time', '13');
        $('hear-join').fire('click');
        expect('short passage', part(), '11-13 10-12');
        type('b-time', '11');
        expect('shorter than 2 s', part(), '10-11 10-12');
        type('a-time', '40'); // B goes
        if (part() !== 'none' || shown('hear-join') || lit('hear-join')) fail('the join goes on without B');
        type('a-time', '60');
        $('hear-a').fire('click');
        expect('A at the very end', part(), '59.95-60 59.95-60');
        $('play').fire('click');
        if (!player.paused || part() !== 'none' || lit('hear-a')) fail('pause does not end it');
        type('a-time', '10'); type('b-time', '30');
        $('hear-join').fire('click');
        hooks.seek(50);
        if (part() !== 'none' || player.currentTime !== 50) fail('a click on the picture does not play from there');
        $('hear-a').fire('click');
        $('clear').fire('click');
        if (part() !== 'none' || shown('hear-row')) fail('goes on without A');
        type('a-time', '10');
        player.pause();
        player.play = () => Promise.reject(new Error('refused'));
        $('hear-a').fire('click');
        await flush();
        if (part() !== 'none' || lit('hear-a')) fail('lit without a sound');
        status = 'READY'; poll(); await flush();
        if (!$('hear-a').disabled) fail('offered during a recording');
    } else if (scenario === 'hear-while-loading') {
        $('hear-a').fire('click');
        expect('length unknown', part(), '10-12 10-12');
        player.duration = 60; // the file got shorter than B
        $('hear-join').fire('click');
        expect('B past the end', part(), '58-60 10-12');
    } else if (scenario === 'hear-seconds') {
        expect('remembered', $('hear-seconds').value, '5');
        type('a-time', '10'); type('b-time', '30');
        $('hear-join').fire('click');
        expect('5 s', part(), '25-30 10-15');
        type('hear-seconds', '1');
        expect('changed while it plays', part(), '29-30 10-11');
        expect('kept', store['jamcapture-hear-seconds'], '1');
        await flush();
        if (saved.some(s => JSON.stringify(s).includes('hear'))) fail('sent to the server');
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
    process.exit(0);
})().catch(e => fail(e.stack));
