// Runs web/static/player.js in node with a fake <audio>, Web Audio and engine:
//   node player_harness.js <player.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;
function fail(msg) { console.log(msg); process.exit(0); }

let timers = [];
let clock = 0;
let id = 0;
const flush = async () => { for (let i = 0; i < 60; i++) await Promise.resolve(); };
async function advance(ms) {
    await flush();
    const end = clock + ms;
    for (;;) {
        timers.sort((a, b) => a.at - b.at);
        const t = timers[0];
        if (!t || t.at > end) break;
        if (ctx && ctx.state === 'running') ctx.currentTime += (t.at - clock) / 1000;
        clock = t.at;
        if (t.every) t.at += t.every; else timers.shift();
        t.fn();
        await flush();
    }
    if (ctx && ctx.state === 'running') ctx.currentTime += (end - clock) / 1000;
    clock = end;
    await flush();
}

const audio = { src: '', paused: true, currentTime: 0, duration: 60, _volume: 1, on: {},
    get volume() { return this._volume; }, set volume(v) { if (!(v >= 0 && v <= 1)) throw new Error('IndexSizeError'); this._volume = v; },
    play() { this.paused = false; this.fire('play'); return Promise.resolve(); },
    pause() { if (!this.paused) { this.paused = true; this.fire('pause'); } },
    removeAttribute() { this.src = ''; },
    addEventListener(n, f) { (this.on[n] = this.on[n] || []).push(f); },
    fire(n) { (this.on[n] || []).forEach(f => f()); } };

let ctx = null;
let allowSound = true;
const calls = [];            // what the engine was told
const inEngine = [];         // the tracks it was given
const waiting = {};          // held answers, by address
const lengths = { '/a': 60, '/b': 30, '/short': 20 };
class FakeContext {
    constructor() { ctx = this; this.state = 'suspended'; this.currentTime = 0; this.destination = {}; }
    createGain() { const made = { gain: { value: 1 }, connect() {} }; this.gainNode = this.gainNode || made; return made; } // the first one is the volume
    createWaveShaper() { this.shaper = { curve: null, connect() {} }; return this.shaper; }
    resume() { if (!allowSound) return new Promise(() => {}); this.state = 'running'; return Promise.resolve(); }
    suspend() { this.state = 'suspended'; return Promise.resolve(); }
    decodeAudioData(data) {
        if (data.url === '/bad') return Promise.reject(new Error('cannot decode'));
        if (sounds[data.url]) {
            const s = sounds[data.url];
            return Promise.resolve({ duration: 5, sampleRate: 48000, numberOfChannels: 2, getChannelData: () => s });
        }
        const samples = Object.assign(new Float32Array(1024).fill(0.5), { url: data.url });
        return Promise.resolve({ duration: lengths[data.url], sampleRate: 48000, numberOfChannels: 2,
            getChannelData: () => ({ length: 1024, 0: 0.5, slice: () => ({ buffer: {}, url: data.url }) }) });
    }
}
const sounds = {};           // real samples, by address
let engines = 0;
let slowEngine = null;       // holds the creation of the engine
let slowDrop = null;         // holds the answer to dropBuffers
const makeNode = () => {
    const own = ++engines === 1 ? inEngine : [];
    return { connect() {}, configure: () => Promise.resolve(), schedule: o => { calls.push(Object.assign({ tracks: own.join() }, o)); return Promise.resolve(); },
        dropBuffers: () => { own.length = 0; return slowDrop || Promise.resolve(); },
        addBuffers: b => { own.push(b[0].url); return Promise.resolve(); } };
};
const context = { console: { warn() {} }, Promise, Math, Float32Array, Object, Error, isNaN, isFinite, NaN, Float64Array,
    setTimeout: (fn, ms) => { timers.push({ id: ++id, fn, at: clock + ms }); return id; },
    setInterval: (fn, ms) => { timers.push({ id: ++id, fn, at: clock + ms, every: ms }); return id; },
    clearInterval: x => { timers = timers.filter(t => t.id !== x); },
    fetch: url => new Promise(resolve => {
        const answer = () => resolve({ ok: true, arrayBuffer: () => Promise.resolve({ url }) });
        if (waiting[url] === true) waiting[url] = answer; else answer();
    }) };
context.window = context;
if (scenario !== 'no-worklet') {
    context.AudioWorkletNode = function () {};
}
context.AudioContext = FakeContext;
context.isSecureContext = scenario !== 'no-worklet';
let options = null;
context.SignalsmithStretch = async (c, o) => {
    if (scenario === 'engine-fails') throw new Error('no wasm');
    options = o;
    if (slowEngine) await slowEngine;
    return makeNode();
};
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);

const player = context.JCPlayer(audio);
const events = [];
['play', 'pause', 'ended', 'loadedmetadata', 'fallback'].forEach(n => player.addEventListener(n, () => events.push(n)));
const set = (enabled, start, end, speed) => ({ loop: { enabled, start, end }, speed: speed || 100 });
const last = () => calls[calls.length - 1];
const near = (a, b) => Math.abs(a - b) < 0.02;

(async () => {
    if (scenario === 'take') {
        player.load('/a', set(true, 10, 20, 70));
        player.load('/take', null);
        await player.play();
        if (audio.src !== '/take' || audio.playbackRate !== 1 || audio.loop) fail(`take: ${audio.src} at ${audio.playbackRate}, loop ${audio.loop}`);
        if (player.paused || player.startPoint() !== 0 || calls.length) fail('a take uses the engine');
        player.load('/a', set(false, 0, 0));
        if (!audio.paused || audio.src) fail('the take goes on under the backing track');
    } else if (scenario === 'loop') {
        player.load('/a', set(true, 10, 20, 50));
        if (player.startPoint() !== 10) fail('starts at ' + player.startPoint());
        player.currentTime = player.startPoint();
        await player.play();
        const c = last();
        if (!c.active || c.input !== 10 || c.rate !== 0.5 || c.loopStart !== 10 || c.loopEnd !== 20) fail(JSON.stringify(c));
        if (options.numberOfInputs !== 1) fail('the engine stays silent without an input');
        if (audio.src) fail('<audio> plays too');
        await advance(21000); // 10.5 s of the track
        if (!near(player.currentTime, 10.5)) fail('after a repeat: ' + player.currentTime);
        player.pause();
        await flush();
        if (last().active !== false || ctx.state !== 'suspended') fail('the context goes on after pause: ' + ctx.state);
        if (!player.paused || !near(player.currentTime, 10.5)) fail('position lost by pause: ' + player.currentTime);
        await player.play();
        if (!near(last().input, 10.5)) fail('resumes at ' + last().input);
        if (events.join() !== 'play,loadedmetadata,pause,play') fail('events: ' + events);
    } else if (scenario === 'whole-track-loop') {
        player.load('/b', set(true, 0, 0));
        await player.play();
        if (last().loopStart !== 0 || last().loopEnd !== 30) fail(JSON.stringify(last()));
        await advance(31000);
        if (player.paused || !near(player.currentTime, 1)) fail('at ' + player.currentTime);
    } else if (scenario === 'end') {
        player.load('/b', set(false, 5, 10));
        await player.play();
        if (last().loopEnd !== 0) fail('loops while the loop is off');
        await advance(31000);
        if (!player.paused || events.slice(-2).join() !== 'pause,ended') fail('no end: ' + events);
        await player.play();
        if (last().input !== 0) fail('plays again from ' + last().input);
    } else if (scenario === 'live') {
        player.load('/a', set(false, 0, 0));
        await player.play();
        await advance(15000);
        player.setSettings(set(false, 0, 0, 70));
        if (last().rate !== 0.7 || 'input' in last()) fail('speed: ' + JSON.stringify(last()));
        await advance(10000);
        if (!near(player.currentTime, 22)) fail('position after a change of speed: ' + player.currentTime);
        player.setSettings(set(true, 5, 12, 70)); // already past B
        if (last().input !== 5 || last().loopEnd !== 12) fail('past B: ' + JSON.stringify(last()));
        player.setSettings(set(false, 5, 12, 70));
        await advance(20000);
        if (!near(player.currentTime, 19)) fail('loop off, still repeats: ' + player.currentTime);
    } else if (scenario === 'pitch') {
        if (!player.exact) fail('said impossible before a track is loaded');
        const pitch = (transpose, tune) => Object.assign(set(true, 10, 20, 70), { transpose, tune });
        player.load('/a', pitch(-2, 50));
        await player.play();
        if (last().semitones !== -1.5 || last().rate !== 0.7) fail('start: ' + JSON.stringify(last()));
        await advance(1000);
        const at = player.currentTime;
        player.setSettings(pitch(3, -8));
        if (Math.abs(last().semitones - 2.92) > 1e-9 || 'input' in last() || !near(player.currentTime, at)) fail('live: ' + JSON.stringify(last()));
        player.setSettings(pitch(0, 0));
        if (last().semitones !== 0) fail('back: ' + JSON.stringify(last()));
        const texts = [[0, 0], [1, 0], [-2, 8], [0, -1]].map(([transpose, tune]) => context.JCFormatPitch({ transpose, tune })).join('|');
        if (texts !== '|+1 semitone|−2 semitones +8 cents|−1 cent') fail(texts);
    } else if (scenario === 'markers-past-the-end') {
        player.load('/short', set(true, 10, 40));
        await player.play();
        if (last().loopStart !== 0 || last().loopEnd !== 20) fail(JSON.stringify(last()));
        if (player.startPoint() !== 0) fail('starts at ' + player.startPoint());
        player.setSettings(set(false, 5, 9));
        if (player.startPoint() !== 5) fail('Loop off, the passage is still what is played: ' + player.startPoint());
        player.setSettings(set(true, 19.999, 20.049)); // nothing of it is left
        if (last().loopStart !== 0 || !(player.currentTime >= 0)) fail('empty passage: ' + JSON.stringify(last()));
    } else if (scenario === 'last-chosen-wins') {
        waiting['/a'] = true;
        player.load('/a', set(false, 0, 0));
        player.play();
        await flush();
        player.load('/b', set(false, 0, 0));
        player.play();
        await flush();
        waiting['/a']();
        await flush();
        if (inEngine.join() !== '/b' || player.duration !== 30) fail(`plays ${inEngine}, ${player.duration} s`);
        if (calls.filter(c => c.active).length !== 1) fail('started more than once');
        player.load('/a', set(false, 0, 0));
        await player.play();
        if (inEngine.join() !== '/a') fail('back to the first track: ' + inEngine);
    } else if (scenario === 'rec-before-loaded') {
        // REC: muted, then from the start at full volume, while it loads.
        waiting['/a'] = true;
        player.load('/a', set(true, 10, 20));
        player.volume = 0;
        player.currentTime = 10;
        player.play();
        await flush();
        if (!(ctx.gainNode.gain.value > 0 && ctx.gainNode.gain.value < 0.001)) fail('muted at ' + ctx.gainNode.gain.value);
        await advance(2000);
        player.currentTime = 10;
        player.volume = 1;
        await player.play();
        if (player.paused) fail('not asked to play');
        await advance(3000);
        waiting['/a']();
        await flush();
        const started = calls.filter(c => c.active);
        if (started.length !== 1 || started[0].input !== 10 || ctx.gainNode.gain.value !== 1) fail(JSON.stringify(calls));
    } else if (scenario === 'pause-while-loading') {
        waiting['/a'] = true;
        player.load('/a', set(false, 0, 0));
        player.play();
        await flush();
        player.pause();
        waiting['/a']();
        await flush();
        if (calls.some(c => c.active) || !player.paused) fail('plays after pause');
    } else if (scenario === 'impatient-start') {
        // Play, pause, play while the engine starts: one engine, with the track.
        let ready;
        slowEngine = new Promise(r => { ready = r; });
        player.load('/a', set(false, 0, 0));
        player.play();
        await flush();
        player.pause();
        player.play();
        await flush();
        ready();
        await flush();
        if (engines !== 1) fail(engines + ' engines');
        if (last().active !== true || last().tracks !== '/a') fail('plays without the track: ' + JSON.stringify(last()));
    } else if (scenario === 'change-while-filling') {
        let dropped;
        slowDrop = new Promise(r => { dropped = r; });
        player.load('/a', set(false, 0, 0));
        player.play();
        await flush();
        player.load('/b', set(false, 0, 0));
        player.play();
        await flush();
        dropped();
        await flush();
        if (last().tracks !== '/b') fail('the engine holds ' + last().tracks);
    } else if (scenario === 'outline-before-click') {
        allowSound = false;
        player.load('/a', set(false, 0, 0));
        await player.prepare();
        if (player.duration !== 60 || !player.outline || player.outline.peaks[0] !== 0.5) fail('no outline before a click');
        const refused = player.play().then(() => 'played', e => e.message);
        await advance(2100);
        if (!/did not allow/.test(await refused) || !player.paused) fail('refused sound not told');
    } else if (scenario === 'no-worklet' || scenario === 'engine-fails') {
        player.load('/a', set(true, 10, 20, 70));
        player.currentTime = 10;
        await player.play();
        if (player.exact || audio.src !== '/a' || audio.paused) fail(`exact ${player.exact}, <audio> ${audio.src}`);
        if (audio.playbackRate !== 0.7 || !audio.preservesPitch || audio.loop) fail('settings lost on <audio>');
        if (audio.currentTime !== 10) fail('starts at ' + audio.currentTime);
        audio.currentTime = 20.01;
        await advance(10);
        if (audio.currentTime !== 10) fail('no jump back: ' + audio.currentTime);
        player.setSettings(set(true, 0, 0, 70));
        if (!audio.loop) fail('the whole track does not loop');
    } else if (scenario === 'cannot-decode') {
        player.load('/bad', set(false, 0, 0));
        await player.play();
        if (audio.src !== '/bad' || audio.paused || !events.includes('fallback')) fail('no second chance on <audio>');
        player.load('/a', set(false, 0, 0));
        await player.play();
        if (!player.exact || audio.src || !last().active) fail('the engine is not used for the next track');
    } else if (scenario === 'hear-a') {
        // The loop is off, and only A is set: the 2 s after A repeat.
        player.load('/a', set(false, 0, 0, 50));
        player.hear({ start: 10, end: 12, from: 10, until: 12 });
        await player.play();
        if (last().input !== 10 || last().loopStart !== 10 || last().loopEnd !== 12) fail(JSON.stringify(last()));
        await advance(5000); // 2.5 s of the track
        if (!near(player.currentTime, 10.5)) fail('after a repeat: ' + player.currentTime);
        player.hear({ start: 11, end: 13, from: 11, until: 13 }); // A moved: at once
        if (last().input !== 11 || last().loopStart !== 11) fail('A moved: ' + JSON.stringify(last()));
        await advance(1000);
        player.hear(null);
        if (last().loopEnd !== 0 || 'input' in last() || player.paused) fail('back to the track: ' + JSON.stringify(last()));
        await advance(10000);
        if (!near(player.currentTime, 16.5)) fail('goes on: ' + player.currentTime);
    } else if (scenario === 'hear-join') {
        player.load('/a', set(true, 10, 20));
        player.hear({ start: 10, end: 20, from: 18, until: 12 });
        await player.play();
        if (last().input !== 18 || last().loopStart !== 10 || last().loopEnd !== 20) fail(JSON.stringify(last()));
        const started = calls.length;
        await advance(3000);
        if (!near(player.currentTime, 11) || calls.length !== started) fail('the join is not the jump of the engine: ' + player.currentTime);
        await advance(1500);
        if (!(player.currentTime > 18.4 && player.currentTime < 18.51) || last().input !== 18) fail('no second pass: ' + player.currentTime);
        const at = player.currentTime;
        player.setSettings(set(true, 10, 20, 70));
        if ('input' in last() || !near(player.currentTime, at)) fail('a change of speed starts again');
        player.hear(null);
        await advance(4000);
        if (!near(player.currentTime, at + 2.8 - 10) && !near(player.currentTime, at + 2.8)) fail('normal loop: ' + player.currentTime);
        player.hear({ start: 10, end: 13, from: 11, until: 12 }); // the parts overlap: all of it
        const whole = calls.length;
        await advance(20000);
        if (calls.length !== whole) fail('a short passage is cut');
        player.load('/b', set(false, 0, 0));
        await player.play();
        if (last().loopEnd !== 0) fail('goes on with another track');
    } else if (scenario === 'hear-on-audio') {
        context.isSecureContext = false;
        player.load('/a', set(true, 0, 0));
        player.hear({ start: 10, end: 20, from: 18, until: 12 });
        if (audio.loop) fail('the whole track loops');
        await player.play();
        if (audio.currentTime !== 18) fail('starts at ' + audio.currentTime);
        audio.currentTime = 20.01; await advance(10);
        if (audio.currentTime !== 10) fail('no join: ' + audio.currentTime);
        audio.currentTime = 12.01; await advance(10);
        if (audio.currentTime !== 18) fail('no second pass: ' + audio.currentTime);
        player.hear({ start: 59, end: 60, from: 59, until: 60 });
        audio.currentTime = 59.97; await advance(10); // before <audio> stops by itself
        if (audio.currentTime !== 59) fail('stops at the end of the track: ' + audio.currentTime);
        player.hear(null);
        if (!audio.loop || audio.paused) fail('no way back');
    } else if (scenario === 'volume') {
        // Of the track, under the one of the page: REC mutes, then gives it back.
        const quiet = volume => Object.assign(set(false, 0, 0), { volume });
        const heard = () => ctx.gainNode.gain.value;
        player.load('/a', quiet(40));
        await player.play();
        if (!near(heard(), 0.4)) fail('plays at ' + heard());
        player.setSettings(quiet(70));
        if (!near(heard(), 0.7) || player.paused) fail('not live: ' + heard());
        player.volume = 0;
        if (heard() > 0.001) fail('not muted: ' + heard());
        player.setSettings(quiet(50));
        if (heard() > 0.001) fail('moved while muted: ' + heard());
        player.volume = 1;
        if (!near(heard(), 0.5)) fail('after the mute: ' + heard());
        player.load('/b', set(false, 0, 0));
        if (heard() !== 1) fail('another track, never set: ' + heard());
        player.load('/a', quiet(40));
        player.load('/take', null);
        await player.play();
        if (audio.volume !== 1) fail('a take plays at ' + audio.volume);
    } else if (scenario === 'same-loudness') {
        // 1 kHz in stereo: its loudness is its level, in dB.
        const sine = (level, silence) => Float32Array.from({ length: 240000 }, (_, i) => (i < silence ? 0 : level * Math.sin(2 * Math.PI * 997 * i / 48000)));
        const loudness = channels => context.JCLoudness(channels, 48000);
        const about = (what, got, want, by = 0.1) => { if (!(Math.abs(got - want) < by)) fail(`${what}: ${got}, want ${want}`); };
        about('0 dB', loudness([sine(1), sine(1)]), 0);
        about('mono, from both speakers', loudness([sine(1)]), 0);
        if (loudness([sine(0.1, 120000), sine(0.1, 120000)]) < -20.4) fail('the silence counts'); // -23 with it
        if (loudness([new Float32Array(240000)]) !== -Infinity) fail('silence has a loudness');
        sounds['/loud'] = sine(0.9);
        sounds['/quiet'] = sine(0.05);
        sounds['/peak'] = sine(0.05);
        sounds['/peak'][1000] = -0.6;
        sounds['/silent'] = new Float32Array(240000);
        const heard = async (url, volume) => {
            player.load(url, Object.assign(set(false, 0, 0), { volume }));
            await player.play();
            return ctx.gainNode.gain.value;
        };
        about('loud', 0.9 * await heard('/loud'), 0.1, 0.002);
        about('quiet', 0.05 * await heard('/quiet'), 0.1, 0.002);
        if (Math.abs(0.9 * await heard('/loud') - 0.05 * await heard('/quiet')) > 0.002) fail('not equally loud');
        if (!near(await heard('/peak'), 1.5)) fail('a peak would distort');
        if (await heard('/silent') !== 1) fail('silence raised');
        if (!near(await heard('/quiet', 50), 1)) fail('the volume is not on top');
    } else if (scenario === 'louder') {
        player.load('/a', Object.assign(set(false, 0, 0), { volume: 200 }));
        await player.play();
        if (!near(ctx.gainNode.gain.value, 2)) fail('plays at ' + ctx.gainNode.gain.value);
        // What comes out for a sound of this height, 4 being the end of the curve.
        const out = x => { const c = ctx.shaper.curve; return c[Math.round((x / 4 + 1) / 2 * (c.length - 1))]; };
        [0, 0.5, -0.5, 0.875].forEach(x => { if (Math.abs(out(x) - x) > 0.001) fail(`${x} comes out as ${out(x)}`); });
        [1, 1.8, 4, -1.8].forEach(x => { if (Math.abs(out(x)) > 1 || Math.abs(out(x)) < 0.9) fail(`a peak of ${x} comes out as ${out(x)}`); });
    } else if (scenario === 'volume-on-audio') {
        const quiet = volume => Object.assign(set(false, 0, 0), { volume });
        player.load('/bad', quiet(40));
        await player.play();
        await flush();
        if (!near(audio.volume, 0.4)) fail('plays at ' + audio.volume);
        player.setSettings(quiet(70));
        if (!near(audio.volume, 0.7)) fail('not live: ' + audio.volume);
        player.volume = 0;
        if (audio.volume !== 0) fail('not muted: ' + audio.volume);
        player.volume = 1;
        player.setSettings(quiet(150)); // <audio> refuses more than 1
        if (audio.volume !== 1) fail('louder: ' + audio.volume);
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
    process.exit(0);
})().catch(e => fail(e.stack));
