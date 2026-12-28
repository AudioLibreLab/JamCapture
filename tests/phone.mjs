// Opens each page of the web UI in headless Chrome at a phone's size and
// fails when something is wider than the screen (the page scrolls sideways), or
// when an icon button is too small for a finger.
// Usage: node tests/phone.mjs http://localhost:8098   (Node 22+, Chrome)
import { spawn } from 'node:child_process';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const base = process.argv[2];
const pages = ['/', '/recordings', '/config', '/practice', '/about'];
const phone = { width: 412, height: 915, deviceScaleFactor: 2, mobile: true };
const chromeBin = process.env.CHROME || 'google-chrome';

const chrome = spawn(chromeBin, ['--headless=new', '--remote-debugging-port=0', '--no-first-run',
  '--no-sandbox', `--user-data-dir=${mkdtempSync(join(tmpdir(), 'phone-'))}`, 'about:blank'],
{ stdio: ['ignore', 'ignore', 'pipe'] });
const wsUrl = await new Promise((resolve, reject) => {
  let err = '';
  chrome.stderr.on('data', d => {
    err += d;
    const m = err.match(/DevTools listening on (ws:\/\/\S+)/);
    if (m) resolve(m[1]);
  });
  chrome.on('exit', code => reject(new Error(`${chromeBin} exited (${code}): ${err}`)));
});

// A minimal Chrome DevTools Protocol client.
const ws = new WebSocket(wsUrl);
await new Promise(r => ws.addEventListener('open', r, { once: true }));
let nextId = 0;
const pending = new Map();
const listeners = [];
ws.addEventListener('message', e => {
  const msg = JSON.parse(e.data);
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id);
    pending.delete(msg.id);
    msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result);
  } else {
    listeners.forEach(l => l(msg));
  }
});
const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
  const id = ++nextId;
  pending.set(id, { resolve, reject });
  ws.send(JSON.stringify({ id, method, params, sessionId }));
});
const once = (method, sessionId) => new Promise(resolve => {
  const l = msg => {
    if (msg.method === method && msg.sessionId === sessionId) {
      listeners.splice(listeners.indexOf(l), 1);
      resolve(msg);
    }
  };
  listeners.push(l);
});

// What is wider than the screen, as "tag.class: right edge".
const tooWide = `(() => {
  const w = document.documentElement.clientWidth;
  const wide = [...document.querySelectorAll('body *')]
    .filter(e => e.getBoundingClientRect().right > w + 1 && getComputedStyle(e).position !== 'fixed')
    .map(e => e.tagName.toLowerCase() + (e.className ? '.' + String(e.className).trim().split(/\\s+/).join('.') : '') +
      ' "' + (e.textContent || '').trim().slice(0, 40) + '": ' + Math.round(e.getBoundingClientRect().right) + 'px');
  const icons = [...document.querySelectorAll('.icon')].map(e => e.getBoundingClientRect()).filter(r => r.width);
  const small = icons.filter(r => r.width < 40 || r.height < 40).length;
  return { icons: icons.length, small, width: w, scroll: document.documentElement.scrollWidth, wide: wide.slice(0, 5) };
})()`;

let failed = 0;
try {
  for (const page of pages) {
    const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
    const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
    await send('Page.enable', {}, sessionId);
    await send('Emulation.setDeviceMetricsOverride', phone, sessionId);
    await send('Emulation.setTouchEmulationEnabled', { enabled: true }, sessionId);
    const loaded = once('Page.loadEventFired', sessionId);
    await send('Page.navigate', { url: base + page }, sessionId);
    await loaded;
    await new Promise(r => setTimeout(r, 1500)); // lists are fetched after the load
    if (page === '/') { // the question asked when instruments are missing
      await send('Runtime.evaluate', { expression: `document.getElementById('ask').classList.remove('hidden'); document.getElementById('ask-text').textContent = 'An_instrument_with_a_very_long_name_that_has_no_space_at_all, guitar, mic: not connected.'` }, sessionId);
    }
    if (page === '/practice') { // no track here: show its controls all the same
      await send('Runtime.evaluate', { expression: `['practice', 'hear-row', 'hear-join', 'loop-row', 'loop-update', 'new-row', 'loop-edit', 'clear-row', 'undo', 'help-picture', 'help-loop', 'help-sound'].forEach(id => document.getElementById(id).classList.remove('hidden'))` }, sessionId);
    }
    const { result } = await send('Runtime.evaluate', { expression: tooWide, returnByValue: true }, sessionId);
    const r = result.value;
    if (r.scroll > r.width) {
      failed++;
      console.log(`FAIL ${page}: ${r.scroll}px wide on a ${r.width}px screen\n  ${r.wide.join('\n  ')}`);
    } else if (['/', '/recordings'].includes(page) && (!r.icons || r.small)) {
      failed++;
      console.log(`FAIL ${page}: ${r.icons} icon buttons, ${r.small} under 40 x 40 px`);
    } else {
      console.log(`ok   ${page} fits a ${r.width}px phone screen`);
    }
    await send('Target.closeTarget', { targetId });
  }
} finally {
  ws.close();
  chrome.kill();
}
process.exit(failed ? 1 : 0);
