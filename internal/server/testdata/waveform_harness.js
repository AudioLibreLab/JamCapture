// Runs web/static/waveform.js in node with a fake canvas, 600 pixels wide:
//   node waveform_harness.js <waveform.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;
function fail(msg) { console.log(msg); process.exit(0); }

const on = {};
const g = new Proxy({}, { get: (t, k) => (k in t ? t[k] : () => {}), set: (t, k, v) => { t[k] = v; return true; } });
const canvas = { clientWidth: 600, clientHeight: 170, style: {}, getContext: () => g, setPointerCapture() {},
    addEventListener: (n, f) => { on[n] = f; } };
const context = { Math, Infinity, addEventListener() {}, devicePixelRatio: 1, getComputedStyle: () => ({ getPropertyValue: () => '#000' }) };
context.window = context;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);

const told = [];
const round = t => Math.round(t * 100) / 100;
const wave = context.JCWaveform(canvas, {
    move: (which, t) => told.push(`${which} ${round(t)}`), done: () => told.push('done'), seek: t => told.push(`play ${round(t)}`) });
const outline = { peaks: new Float32Array(100), peakSeconds: 0.6 };
const state = (a, b) => wave.set({ outline, duration: 60, a, b, loop: true, position: 0 });
const pointer = (name, x, y, more) => on[name](Object.assign({ offsetX: x, offsetY: y, button: 0, pointerId: 1, pointerType: 'mouse' }, more));
function drag(x1, x2, y, more) {
    pointer('pointerdown', x1, y, more);
    for (let i = 1; i <= 4; i++) pointer('pointermove', x1 + (x2 - x1) * i / 4, y, more);
    pointer('pointerup', x2, y, more);
}
const said = () => told.splice(0).join(', ');
const expect = (what, got, want) => { if (got !== want) fail(`${what}: ${got}, want ${want}`); };
// What is shown, asked with two clicks at the edges.
const view = () => { drag(0, 0, 100); drag(600, 600, 100); return said().replace(/play /g, ''); };

state(20, 40); // 10 pixels per second: A at 200, B at 400
if (scenario === 'sweep-zooms') {
    drag(100, 300, 100); // across A
    expect('nothing moved', said(), '');
    expect('shown', view(), '10, 30');
    drag(600, 0, 100); // from right to left: the same part
    expect('backwards', view(), '10, 30');
    drag(0, 6, 100);
    expect('not under half a second', view(), '10, 10.5');
    wave.zoom('all');
    expect('all of it', view(), '0, 60');
} else if (scenario === 'line-is-not-a-handle') {
    drag(200, 300, 100); // on the line of A, under its label
    expect('A stays', said(), '');
    expect('zoomed', view(), '20, 30');
} else if (scenario === 'label-moves') {
    drag(210, 260, 10);
    expect('A follows the hand, without a jump', said(), 'a 21.25, a 22.5, a 23.75, a 25, done');
    drag(390, 380, 10);
    if (!/^b .*b 39, done$/.test(told.join(', '))) fail('B: ' + said());
    said();
    drag(230, 260, 10); // beside the label, for a mouse
    expect('mouse beside it', said(), '');
    wave.zoom('all');
    drag(230, 260, 10, { pointerType: 'touch' });
    if (!/^a /.test(said())) fail('a finger needs more room');
    state(20, 21); // the labels are one on the other
    drag(202, 150, 10);
    if (!/^a /.test(said())) fail('A cannot be taken');
    drag(209, 260, 10);
    if (!/^b /.test(said())) fail('B cannot be taken');
} else if (scenario === 'click-plays') {
    drag(100, 100, 100); drag(200, 202, 100); // a hand that shakes
    expect('plays from there', said(), 'play 10, play 20');
} else if (scenario === 'cancelled') {
    pointer('pointerdown', 100, 100);
    pointer('pointermove', 300, 100);
    on.pointercancel();
    expect('nothing zoomed', view(), '0, 60');
} else if (scenario === 'own-zoom-kept') {
    wave.focus(40, 2);
    wave.unfocus();
    expect('back', view(), '0, 60');
    wave.focus(40, 2); // shows 37.6 to 42.4
    drag(0, 300, 100);
    wave.unfocus();
    expect('the zoom chosen by hand stays', view(), '37.6, 40');
} else {
    fail('unknown scenario ' + scenario);
}
console.log('ok');
