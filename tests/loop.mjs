// Plays a test signal through web/static/player.js in headless Chrome and
// measures the loop: a click every pass, a steady tone of the right pitch. Node 22+.
// Usage: node loop.mjs <JamCapture address> <name of the test track>
import { spawn } from 'node:child_process';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [, , base, track] = process.argv;
const chrome = spawn(process.env.CHROME || 'google-chrome', ['--headless=new', '--remote-debugging-port=0', '--no-first-run',
  '--no-sandbox', '--mute-audio', `--user-data-dir=${mkdtempSync(join(tmpdir(), 'loop-'))}`, 'about:blank'],
{ stdio: ['ignore', 'ignore', 'pipe'] });
const wsUrl = await new Promise((resolve, reject) => {
  let err = '';
  chrome.stderr.on('data', d => {
    err += d;
    const m = err.match(/DevTools listening on (ws:\/\/\S+)/);
    if (m) resolve(m[1]);
  });
  chrome.on('exit', code => reject(new Error(`Chrome exited (${code}): ${err}`)));
});
const ws = new WebSocket(wsUrl);
await new Promise(r => ws.addEventListener('open', r, { once: true }));
let nextId = 0;
const pending = new Map();
ws.addEventListener('message', e => {
  const msg = JSON.parse(e.data);
  if (pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  }
});
const send = (method, params, sessionId) => new Promise((resolve, reject) => {
  const id = ++nextId;
  pending.set(id, msg => (msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result)));
  ws.send(JSON.stringify({ id, method, params, sessionId }));
});

// In the page: plays 1 s to 3 s in a loop at that speed, records the output
// and returns the time of each click, the silences and the tone.
async function measure(url, percent, transpose, tune) {
  const settings = p => ({ loop: { enabled: true, start: 1, end: 3 }, speed: p, transpose, tune });
  let out = null;
  const connect = AudioNode.prototype.connect; // listen where the sound goes out
  const RealContext = AudioContext;
  let ctx;
  window.AudioContext = class extends RealContext { constructor() { super(); ctx = this; } };
  AudioNode.prototype.connect = function (to, ...more) {
    if (to === ctx.destination) out = this;
    return connect.call(this, to, ...more);
  };
  const player = JCPlayer(new Audio());
  player.load(url, settings(100));
  await player.prepare(); // before any click, as the Practice page does
  const outline = player.outline.peaks.length;
  player.currentTime = player.startPoint();
  await player.play();
  player.setSettings(settings(percent)); // live
  const code = `registerProcessor('tap', class extends AudioWorkletProcessor {
    process(i) { if (i[0][0]) this.port.postMessage([currentFrame, i[0][0].slice()]); return true; } })`;
  await ctx.audioWorklet.addModule(URL.createObjectURL(new Blob([code], { type: 'text/javascript' })));
  const tap = new AudioWorkletNode(ctx, 'tap');
  const chunks = [];
  await new Promise(r => setTimeout(r, 500));
  tap.port.onmessage = e => chunks.push(e.data);
  connect.call(out, tap);
  await new Promise(r => setTimeout(r, 14000));
  player.pause();
  const sr = ctx.sampleRate;
  const first = chunks[0][0];
  const n = chunks[chunks.length - 1][0] + 128 - first;
  const x = new Float32Array(n);
  chunks.forEach(([f, d]) => x.set(d, f - first));
  const period = 2 / (percent / 100) * sr;
  const energy = new Float64Array(n + 1);
  for (let i = 0; i < n; i++) energy[i + 1] = energy[i] + x[i] * x[i];
  // The engine blurs the click: its place is the centre of its energy.
  const W = Math.round(0.06 * sr);
  const click = (from, to) => {
    let best = -1, at = 0;
    for (let i = Math.max(W, Math.round(from)); i < Math.min(n - W, to); i += 8) {
      const e = energy[i + 240 > n ? n : i + 240] - energy[i < 240 ? 0 : i - 240];
      if (e > best) { best = e; at = i; }
    }
    let s0 = 0, s1 = 0;
    for (let i = at - W; i < at + W; i++) {
      const v = Math.max(0, x[i] * x[i] - 0.02);
      s0 += v; s1 += v * i;
    }
    return s1 / s0;
  };
  const start = click(W, period);
  const clicks = [];
  for (let k = 0; start + k * period + 0.35 * sr < n; k++) {
    clicks.push(click(start + k * period - 0.3 * sr, start + k * period + 0.3 * sr) / sr * 1000);
  }
  let silence = 0, run = 0;
  for (const v of x) { run = Math.abs(v) < 0.002 ? run + 1 : 0; silence = Math.max(silence, run / sr * 1000); }
  const from = Math.round(start + 0.5 * sr);
  let tone = 500;
  for (const [reach, step] of [[200, 1], [1.5, 0.05]]) {
    const middle = tone;
    let top = 0;
    for (let f = middle - reach; f <= middle + reach; f += step) {
      let re = 0, im = 0;
      for (let i = 0; i < sr * 0.4; i++) { const w = 2 * Math.PI * f * i / sr; re += x[from + i] * Math.cos(w); im += x[from + i] * Math.sin(w); }
      if (re * re + im * im > top) { top = re * re + im * im; tone = f; }
    }
  }
  return { exact: player.exact, outline, clicks, silence, tone };
}

// In the page: hears the join of the passage 1.9 s to 9.2 s, half a second on
// each side, and returns the times between two clicks. The click at 9 s, then the one at
// 2 s through the join: 300 ms. Back to the click at 9 s: 700 ms, or a little more.
async function measureJoin(url) {
  let out = null;
  const connect = AudioNode.prototype.connect;
  const RealContext = AudioContext;
  let ctx;
  window.AudioContext = class extends RealContext { constructor() { super(); ctx = this; } };
  AudioNode.prototype.connect = function (to, ...more) {
    if (to === ctx.destination) out = this;
    return connect.call(this, to, ...more);
  };
  const player = JCPlayer(new Audio());
  player.load(url, { loop: { enabled: true, start: 1.9, end: 9.2 }, speed: 100, transpose: 0, tune: 0 });
  await player.prepare();
  player.hear({ start: 1.9, end: 9.2, from: 8.7, until: 2.4 });
  await player.play();
  const code = `registerProcessor('tap', class extends AudioWorkletProcessor {
    process(i) { if (i[0][0]) this.port.postMessage([currentFrame, i[0][0].slice()]); return true; } })`;
  await ctx.audioWorklet.addModule(URL.createObjectURL(new Blob([code], { type: 'text/javascript' })));
  const tap = new AudioWorkletNode(ctx, 'tap');
  const chunks = [];
  tap.port.onmessage = e => chunks.push(e.data);
  connect.call(out, tap);
  await new Promise(r => setTimeout(r, 9000));
  player.pause();
  const sr = ctx.sampleRate;
  const times = []; // the centre of the energy of each click, in ms
  let s0 = 0, s1 = 0, quiet = 0;
  for (const [frame, data] of chunks) {
    data.forEach((v, i) => {
      const e = Math.max(0, v * v - 0.02);
      if (e) { s0 += e; s1 += e * (frame + i); quiet = 0; } else if (++quiet === Math.round(0.08 * sr) && s0) {
        if (s0 > 1) times.push(s1 / s0 / sr * 1000);
        s0 = s1 = 0;
      }
    });
  }
  return times.slice(1).map((t, i) => t - times[i]);
}

let failed = 0;
async function checkJoin() {
  const gaps = await inPage(`(${measureJoin})('/api/backingtracks/stream/${encodeURIComponent(track)}')`);
  const joins = gaps.filter(g => g < 500);
  const worst = Math.max(...joins.map(g => Math.abs(g - 300)));
  const good = joins.length >= 5 && worst < 5 && gaps.every(g => g < 500 || (g > 690 && g < 800));
  if (!good) failed++;
  console.log(`${good ? 'ok  ' : 'FAIL'} hear the join: ${joins.length} joins, ${worst.toFixed(1)} ms off at most (all: ${gaps.map(g => g.toFixed(0)).join(' ')})`);
}

// Runs this in a new page that has the player.
async function inPage(expression) {
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
  await send('Page.enable', {}, sessionId);
  await send('Page.navigate', { url: base + '/static/loop-test' }, sessionId); // same origin, empty
  await new Promise(r => setTimeout(r, 500));
  const evaluate = async expression => {
    const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true }, sessionId);
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
    return r.result.value;
  };
  for (const script of ['stretch.js', 'player.js']) {
    await evaluate(`new Promise((ok, no) => { const s = document.createElement('script'); s.src = '/static/${script}'; s.onload = () => ok(); s.onerror = no; document.documentElement.append(s); })`);
  }
  return evaluate(expression);
}

async function check([percent, transpose, tune]) {
  const want = 440 * 2 ** ((transpose + tune / 100) / 12);
  const r = await inPage(`(${measure})('/api/backingtracks/stream/${encodeURIComponent(track)}', ${percent}, ${transpose}, ${tune})`);
  const period = 2000 / (percent / 100);
  const errors = r.clicks.slice(1).map((c, i) => c - r.clicks[i] - period);
  const worst = Math.max(...errors.map(Math.abs));
  const off = 1200 * Math.log2(r.tone / want); // cents
  const good = r.exact && r.outline > 0 && errors.length >= 3 && worst < 5 && r.silence < 2 && Math.abs(off) <= 3;
  if (!good) failed++;
  console.log(`${good ? 'ok  ' : 'FAIL'} ${percent} %, ${transpose} semitones, ${tune} cents: ${errors.length} repeats, ${worst.toFixed(1)} ms off at most, ` +
    `longest silence ${r.silence.toFixed(1)} ms, tone ${want.toFixed(1)} Hz, ${off.toFixed(1)} cents off${r.exact ? '' : ', not on the engine'}`);
}
try {
  await Promise.all([[100, 0, 0], [70, 0, 0], [100, 3, 50], [70, -5, 0]].map(check));
  await checkJoin(); // alone: a busy computer cuts the sound
} catch (e) {
  failed++;
  console.log('FAIL', e.stack);
} finally {
  ws.close();
  chrome.kill();
}
process.exit(failed ? 1 : 0);
