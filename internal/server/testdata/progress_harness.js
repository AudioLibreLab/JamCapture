// Runs web/static/progress.js in node with a fake page and player:
//   node progress_harness.js <progress.js>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');

function makeEl(tag) {
    const classes = new Set();
    const listeners = {};
    return {
        tag, children: [], attrs: {}, textContent: '', value: '', max: '', disabled: false, parent: null, next: null,
        classList: { add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c) },
        setAttribute(k, v) { this.attrs[k] = v; },
        append(...els) { this.children.push(...els); },
        after(el) { this.next = el; el.parent = this; },
        remove() { if (this.parent) { this.parent.next = null; this.parent = null; } },
        addEventListener: (n, f) => { (listeners[n] = listeners[n] || []).push(f); },
        fire: n => (listeners[n] || []).forEach(f => f()),
    };
}
const context = { document: { createElement: makeEl }, isFinite, Math, String };
context.window = context;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(process.argv[2]), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), context);

function fail(msg) { console.log(msg); process.exit(0); }

const player = makeEl('audio');
player.duration = NaN;
player.currentTime = 0;
const progress = context.JCProgress(player);
const a = makeEl('row'), b = makeEl('row');

progress.show(a);
const line = a.next;
if (!line) fail('no line under the playing row');
const [restart, elapsed, bar, total] = line.children;
if (!bar.disabled) fail('can seek before the duration is known');
player.duration = 144.4;
player.fire('loadedmetadata');
player.currentTime = 42.7;
player.fire('timeupdate');
if (elapsed.textContent !== '0:42' || total.textContent !== '2:24') fail(`shows ${elapsed.textContent} / ${total.textContent}`);
if (bar.disabled || Number(bar.max) !== 144.4 || Number(bar.value) !== 42.7) fail(`bar at ${bar.value} of ${bar.max}`);

bar.value = '100';
bar.fire('input');
if (player.currentTime !== 100) fail('moving the bar does not seek: ' + player.currentTime);
if (elapsed.textContent !== '1:40') fail('time not updated by a seek: ' + elapsed.textContent);

// From the start: plays again, also after the end of the song.
player.paused = true;
player.play = () => { player.paused = false; return Promise.resolve(); };
restart.fire('click');
if (player.currentTime !== 0 || player.paused) fail(`from the start: at ${player.currentTime}, paused ${player.paused}`);
if (elapsed.textContent !== '0:00') fail('time not updated from the start: ' + elapsed.textContent);

progress.show(b);
if (a.next || b.next !== line || a.classList.contains('playing') || !b.classList.contains('playing')) fail('line did not move to the new row');
progress.show(null);
if (b.next || b.classList.contains('playing')) fail('line still there with nothing playing');

player.duration = 3725;
player.currentTime = 3600;
progress.show(a);
if (elapsed.textContent !== '1:00:00' || total.textContent !== '1:02:05') fail('hours: ' + elapsed.textContent + ' / ' + total.textContent);

// A page may do more than move the player (Practice).
const did = [];
const other = context.JCProgress(player, { restart: () => did.push('restart'), seek: t => did.push(t) });
const c = makeEl('row');
other.show(c);
c.next.children[0].fire('click');
c.next.children[2].value = '7.5';
c.next.children[2].fire('input');
if (did.join() !== 'restart,7.5' || player.currentTime !== 3600) fail(`the page was not asked: ${did.join()}, at ${player.currentTime}`);
console.log('ok');
