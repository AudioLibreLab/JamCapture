// Runs web/static/loops.js in node: node loops_harness.js <loops.js>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
function fail(msg) { console.log(msg); process.exit(0); }
const store = {};
let broken = false;
const context = { JSON, Math, String, JCFormatMs: s => s.toFixed(3),
    localStorage: { getItem: k => { if (broken) throw new Error('blocked'); return k in store ? store[k] : null; },
        setItem: (k, v) => { if (broken) throw new Error('blocked'); store[k] = v; }, removeItem: k => { delete store[k]; } } };
context.window = context;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(process.argv[2]), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), context);
const L = context.JCLoops;
const set = (start, end, speed, loops, enabled) => ({ loop: { enabled: !!enabled, start, end }, speed, loops });
const solo = { name: 'Solo', start: 58.6, end: 93, speed: 70 };
const intro = { name: 'Intro', start: 0, end: 12, speed: 100 };
const show = (settings, current) => { const l = L.list('A', settings, current); return l.options.map(o => (o.value === l.value ? '>' : '') + o.label).join(' | '); };
const expect = (what, got, want) => { if (got !== want) fail(`${what}: ${got}, want ${want}`); };

expect('nothing set', show(set(0, 0, 100)), '>Whole song');
expect('loops', show(set(58.6, 93, 70, [intro, solo])), 'Whole song | Intro · 0:00 – 0:12 | >Solo · 0:58 – 1:33');
expect('not saved', show(set(5, 9, 80, [intro])), 'Whole song | Intro · 0:00 – 0:12 | >A–B, not saved · 0:05 – 0:09');
expect('another speed', show(set(58.6, 93, 60, [solo])), 'Whole song | >Solo · 0:58 – 1:33');
expect('moved', show(set(58.6, 94, 70, [solo]), 'Solo'), 'Whole song | Solo · 0:58 – 1:33 | >Solo, changed · 0:58 – 1:34');
expect('a short one', show(set(5.1, 5.4, 100)), 'Whole song | >A–B, not saved · 5.100 – 5.400');
// The speed of now, with the one of the loop marked once they differ.
const speeds = (settings, current) => { const l = L.speeds(settings, current); return l.value + ': ' + l.options.map(o => o.label).join(','); };
const all = '100 %,95 %,90 %,85 %,80 %,75 %,70 %,65 %,60 %,55 %,50 %';
expect('speeds', speeds(set(0, 0, 80, [solo])), '80: ' + all.replace('100 %', '100 % · saved'));
const own = (speed, song_speed, start, end) => Object.assign(set(start || 0, end || 0, speed, [solo]), { song_speed });
expect('the song, its own speed', speeds(own(80, 80)), '80: ' + all);
expect('the song, faster for now', speeds(own(90, 80)), '90: ' + all.replace('80 %', '80 % · saved'));
expect('a passage has no saved speed', speeds(own(90, 80, 5, 9)), '90: ' + all);
expect('back to the song', JSON.stringify(L.settingsOf('A', own(70, 85, 58.6, 93), 'whole')), '{"loop":{"enabled":false,"start":0,"end":0},"speed":85}');
expect('its own speed', speeds(set(58.6, 93, 70, [solo])), '70: ' + all);
expect('slower for now', speeds(set(58.6, 93, 60, [solo])), '60: ' + all.replace('70 %', '70 % · saved'));
const slow = { name: 'Solo, slow', start: 58.6, end: 93, speed: 50 };
expect('the same place twice', show(set(58.6, 93, 50, [solo, slow])), 'Whole song | Solo · 0:58 – 1:33 | >Solo, slow · 0:58 – 1:33');
expect('which one is being changed', show(set(58.6, 93, 60, [solo, slow]), 'Solo, slow'), 'Whole song | Solo · 0:58 – 1:33 | >Solo, slow · 0:58 – 1:33');
// Choosing the whole song does not lose the passage.
L.keep('A', set(5, 9, 80, [solo]));
expect('kept', show(set(0, 0, 80, [solo])), '>Whole song | Solo · 0:58 – 1:33 | A–B, not saved · 0:05 – 0:09');
expect('kept while a saved loop plays', show(set(58.6, 93, 70, [solo])), 'Whole song | >Solo · 0:58 – 1:33 | A–B, not saved · 0:05 – 0:09');
expect('kept while a saved loop is moved', show(set(58.6, 94, 70, [solo]), 'Solo'), 'Whole song | Solo · 0:58 – 1:33 | >Solo, changed · 0:58 – 1:34 | A–B, not saved · 0:05 – 0:09');
L.keep('A', set(58.6, 94, 70, [solo]), 'Solo'); // a saved loop, moved: Undo is for that
expect('still the one made from nothing', L.settingsOf('A', set(0, 0, 80), 'passage').loop.start, 5);
expect('of this track only', L.list('B', set(0, 0, 80)).options.length, 1);
expect('chosen again', JSON.stringify(L.settingsOf('A', set(0, 0, 80), 'passage')), '{"loop":{"enabled":true,"start":5,"end":9},"speed":80}');
expect('a loop', JSON.stringify(L.settingsOf('A', set(0, 0, 80, [solo]), 'loop:Solo')), '{"loop":{"enabled":true,"start":58.6,"end":93},"speed":70}');
expect('whole, repeated', JSON.stringify(L.settingsOf('A', set(5, 9, 80, [], true), 'whole')), '{"loop":{"enabled":true,"start":0,"end":0},"speed":100}');
expect('whole, once', L.settingsOf('A', set(5, 9, 80, [], false), 'whole').loop.enabled, false);
expect('a loop that is gone', L.settingsOf('A', set(0, 0, 80, []), 'loop:Solo'), null);
expect('saved since', show(set(0, 0, 80, [{ name: 'X', start: 5, end: 9, speed: 80 }])), '>Whole song | X · 0:05 – 0:09');
L.keep('A', set(58.6, 93, 70, [solo])); // a saved one needs no other copy
expect('still the first', L.settingsOf('A', set(0, 0, 80), 'passage').loop.start, 5);
// Saved under a name, then that loop is moved: the old place does not come back.
L.keep('A', set(5, 9, 80, [{ name: 'X', start: 5, end: 9, speed: 80 }]), 'X');
expect('saved, then moved', show(set(0, 0, 80, [{ name: 'X', start: 5, end: 10, speed: 80 }])), '>Whole song | X · 0:05 – 0:10');
L.keep('A', set(5, 9, 80));
L.forget('A');
expect('forgotten', L.list('A', set(0, 0, 80)).options.length, 1);
// The list is not touched while it is the same: it may be open.
let drawn = 0, html = '';
const select = { dataset: {}, value: '', get innerHTML() { return html; }, set innerHTML(v) { html = v; drawn++; } };
const choices = L.list('A', set(0, 0, 80, [{ name: '<b>"', start: 1, end: 2, speed: 100 }]));
L.fill(select, choices); L.fill(select, choices);
if (drawn !== 1 || select.value !== 'whole' || !html.includes('value="loop:&lt;b&gt;&quot;"')) fail(`drawn ${drawn} times, ${select.value}: ${html}`);
// The Loop switch of the Record page: off, the whole song; on, back to the last loop.
const Loop = JSON.stringify;
expect('off', Loop(L.off('C', own(60, 85, 5, 9))), '{"loop":{"enabled":false,"start":0,"end":0},"speed":85}');
expect('the passage is back', Loop(L.on('C', own(85, 85))), '{"loop":{"enabled":true,"start":5,"end":9},"speed":60}');
L.off('C', set(58.6, 93, 60, [solo], true));
expect('the saved loop is back, at its speed', Loop(L.on('C', set(0, 0, 100, [solo], false))), '{"loop":{"enabled":true,"start":58.6,"end":93},"speed":70}');
expect('it is gone: the whole song', Loop(L.on('C', set(0, 0, 90, [], false))), '{"loop":{"enabled":true,"start":0,"end":0},"speed":90}');
expect('the whole song keeps its speed for now', Loop(L.off('C', own(90, 85))), '{"loop":{"enabled":false,"start":0,"end":0},"speed":90}');
expect('and it is what repeats', L.on('C', set(0, 0, 100, [solo], false)).loop.end, 0);
expect('never looped', L.on('D', set(0, 0, 100, [solo], false)).loop.end, 0);
// Loop off on the Practice page keeps A and B: this page plays the whole song.
expect('A and B, not repeated', Loop(L.played(set(5, 9, 60, [], false))), Loop(Object.assign(set(0, 0, 100, [], false))));
expect('repeated', L.played(set(5, 9, 60, [], true)).loop.end, 9);
expect('A and B, repeated again', Loop(L.on('D', set(5, 9, 60, [], false))), '{"loop":{"enabled":true,"start":5,"end":9},"speed":60}');
broken = true;
L.off('C', set(5, 9, 80, [], true));
expect('private window: the whole song', L.on('C', set(0, 0, 80)).loop.end, 0);
L.keep('A', set(5, 9, 80));
expect('private window', L.list('A', set(0, 0, 80)).options.length, 1);
console.log('ok');
