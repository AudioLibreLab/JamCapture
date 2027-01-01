// What the scenarios of the simulated musician share: a real Chrome driven with
// mouse and keyboard events, instruments that play, and the measure of what
// was recorded. Run by tests/musician.sh. Node 22+.
import { spawn, spawnSync } from 'node:child_process';
import { mkdtempSync, readdirSync, writeFileSync } from 'node:fs';
import { isDeepStrictEqual } from 'node:util';

export const WORK = process.env.WORK;
export const RECORDINGS = `${WORK}/recordings`;
export const BACKING = `${WORK}/backing`;
const base = `http://localhost:${process.env.PORT}`;

export const sleep = seconds => new Promise(r => setTimeout(r, seconds * 1000));

export async function until(what, seconds, check) {
  const end = Date.now() + seconds * 1000;
  for (;;) {
    const value = await check();
    if (value) return value;
    if (Date.now() > end) throw new Error(`waited ${seconds} s for: ${what}`);
    await sleep(0.1);
  }
}

// ===== checks =====

let failures = 0;
let shoot = async () => {};

export function check(good, name, seen) {
  if (!good) failures++;
  console.log(`${good ? '✅' : '❌'} ${name}${good || seen === undefined ? '' : `: ${JSON.stringify(seen)}`}`);
}

export const same = (seen, wanted, name) => check(isDeepStrictEqual(seen, wanted), name, { seen, wanted });

// One use of JamCapture. What stops it is a failure; the next one is played.
export async function use(name, play) {
  const before = failures;
  try {
    await play();
  } catch (e) {
    check(false, name, e.message);
  }
  if (failures > before) await shoot(name.replace(/\W+/g, '-')).catch(() => {});
}

// ===== sound =====

export function run(command, ...args) {
  const r = spawnSync(command, args, { encoding: 'utf8' });
  if (r.error) throw r.error;
  return r.stdout + r.stderr;
}

// sound: an expression of ffmpeg's aevalsrc.
export function makeSound(file, sound, seconds) {
  const out = run('ffmpeg', '-v', 'error', '-y', '-f', 'lavfi', '-i', `aevalsrc='${sound}':s=48000:d=${seconds}`, '-ac', '2', file);
  if (out) throw new Error(out);
}

export const tone = hertz => `0.4*sin(2*PI*${hertz}*t)`;

const players = [];
export function play(where, file) {
  const player = spawn('pw-play', ['--target', where, file], { stdio: 'ignore' });
  players.push(player);
  return player;
}

// The guitar plays 440 Hz and the mic 2500 Hz, until killed. By FFmpeg: a source
// added for pw-play, the music app of the scenarios, must not take them.
export const GUITAR = 440;
export const MIC = 2500;
export function pickUp(name) {
  const sound = `aevalsrc='${tone(name === 'guitar' ? GUITAR : MIC)}':s=48000`;
  const player = spawn('ffmpeg', ['-v', 'error', '-re', '-f', 'lavfi', '-i', sound, '-ac', '2', '-f', 'pulse', '-device', `jc_${name}`, name], { stdio: 'ignore' });
  players.push(player);
  return player;
}

export const unplug = name => run('bash', '-c',
  `pw-cli destroy "$(pw-cli ls Node | awk '/^\\tid/{id=$2} /node.name = "jc_${name}"/{print id}' | tr -d ,)"`);
export const plug = name => run('pw-cli', 'create-node', 'adapter',
  `{ factory.name=support.null-audio-sink node.name=jc_${name} node.description=jc_${name} media.class=Audio/Sink object.linger=true audio.position=[FL FR] }`);

// The level of one note in a track, in dB; from and seconds: a part of it.
export function level(file, track, hertz, from, seconds) {
  const part = from === undefined ? [] : ['-ss', String(from), '-t', String(seconds)];
  const narrow = `bandpass=f=${hertz}:width_type=h:w=20,`.repeat(2); // twice: the other notes stay out
  const out = run('ffmpeg', '-hide_banner', '-nostats', ...part, '-i', file, '-map', `0:a:${track}`, '-af', `${narrow}volumedetect`, '-f', 'null', '-');
  const m = /mean_volume: (\S+) dB/.exec(out);
  if (!m) throw new Error(`no level in ${file}: ${out.slice(-300)}`);
  return Number(m[1]);
}
export const LOUD = -30; // over it, the note is there
export const QUIET = -50; // under it, it is not

export function read(file) {
  const r = JSON.parse(run('ffprobe', '-v', 'error', '-show_entries', 'format=duration:stream_tags=title', '-of', 'json', file));
  return { seconds: Number(r.format.duration), tracks: r.streams.map(s => s.tags && (s.tags.title || s.tags.TITLE)) };
}

export const files = folder => readdirSync(folder).filter(f => !f.startsWith('.')).sort();

// The path of the only file of a song with this ending ("mkv", "flac").
export function fileOf(song, ending) {
  const found = files(RECORDINGS).filter(f => f.startsWith(song) && f.endsWith(ending));
  if (found.length !== 1) throw new Error(`files of ${song}.${ending}: ${found.join(', ') || 'none'}`);
  return `${RECORDINGS}/${found[0]}`;
}

// JamCapture dies at once, as in a crash; then it is started again.
let serverPid = Number(process.env.SERVER_PID);
export const killJamCapture = () => process.kill(serverPid, 'SIGKILL');
export async function startJamCapture() {
  const server = spawn(process.env.JAMCAPTURE, ['serve', '--no-tray', '--port', process.env.PORT, '--config', `${WORK}/config.yaml`], { stdio: 'ignore' });
  serverPid = server.pid;
  players.push(server); // closed at the end, with them
  await until('JamCapture to answer', 10, () => fetch(`${base}/status`).then(r => r.ok, () => false));
}

// ===== JamCapture without the page: to prepare or to check =====

export async function get(path) {
  return (await fetch(base + path)).json();
}

export async function post(path, body) {
  const response = await fetch(base + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const data = await response.json();
  if (!data.success) throw new Error(`${path}: ${JSON.stringify(data)}`);
  return data;
}

export const backingTracks = async () => (await get('/api/backingtracks')).backingtracks || [];
export const chooseBacking = name => post('/api/backingtracks/select', { name });

// ===== the browser =====

const chrome = spawn(process.env.CHROME || 'google-chrome', ['--headless=new', '--remote-debugging-port=0', '--no-first-run',
  '--no-sandbox', `--user-data-dir=${mkdtempSync(`${WORK}/chrome-`)}`, 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
const address = await new Promise((resolve, reject) => {
  let said = '';
  chrome.stderr.on('data', d => {
    said += d;
    const m = /DevTools listening on (ws:\S+)/.exec(said);
    if (m) resolve(m[1]);
  });
  chrome.on('error', reject);
  chrome.on('exit', code => reject(new Error(`Chrome exited (${code}): ${said}`)));
});
const ws = new WebSocket(address);
await new Promise(r => ws.addEventListener('open', r, { once: true }));
let lastId = 0;
const pending = new Map();
const listeners = [];
ws.addEventListener('message', e => {
  const msg = JSON.parse(e.data);
  if (pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  } else {
    listeners.forEach(l => l(msg));
  }
});
const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
  const id = ++lastId;
  pending.set(id, msg => (msg.error ? reject(new Error(`${method}: ${msg.error.message}`)) : resolve(msg.result)));
  ws.send(JSON.stringify({ id, method, params, sessionId }));
});

const pages = [];
const KEYS = { ' ': 32, Enter: 13, Escape: 27, Backspace: 8 };
const CTRL = 2;

// Opens a page as a tab; phone: at the size of one.
export async function open(path, { phone } = {}) {
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
  const tell = (method, params) => send(method, params, sessionId);
  const page = { path, broken: [], stays: false, asked: 0 }; // stays: the answer to "Leave this page?"
  listeners.push(msg => {
    if (msg.sessionId === sessionId && msg.method === 'Runtime.exceptionThrown') {
      const { exception, text } = msg.params.exceptionDetails;
      page.broken.push((exception && exception.description) || text);
    }
    if (msg.sessionId === sessionId && msg.method === 'Page.javascriptDialogOpening') {
      page.asked++;
      tell('Page.handleJavaScriptDialog', { accept: !page.stays });
    }
  });
  await tell('Page.enable');
  await tell('Runtime.enable');
  await tell('Emulation.setDeviceMetricsOverride', phone ? { width: 390, height: 800, deviceScaleFactor: 2, mobile: true }
    : { width: 1100, height: 900, deviceScaleFactor: 1, mobile: false });

  // Headless Chrome gives itself another name.
  const { userAgent } = await send('Browser.getVersion');
  const version = userAgent.match(/Chrome\/(\d+)/)[1];
  await tell('Emulation.setUserAgentOverride', { userAgent: userAgent.replace('HeadlessChrome', 'Chrome'), userAgentMetadata: {
    brands: ['Google Chrome', 'Chromium'].map(brand => ({ brand, version })), platform: 'Linux', platformVersion: '', architecture: 'x86', model: '', mobile: !!phone } });

  page.js = async (f, ...args) => {
    const expression = `(${f})(...${JSON.stringify(args)})`;
    const r = await tell('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (r.exceptionDetails) throw new Error((r.exceptionDetails.exception || {}).description || r.exceptionDetails.text);
    return r.result.value;
  };
  page.go = async to => {
    await tell('Page.navigate', { url: base + to });
    await until(`${to} to load`, 10, () => page.js(to => document.readyState === 'complete' && location.pathname + location.search === to, to));
    await sleep(1); // its lists are fetched after the load
  };
  page.tell = tell; // the browser itself, for the pictures of the guide
  page.front = () => tell('Page.bringToFront');
  page.pickFile = async (selector, file) => {
    const { root } = await tell('DOM.getDocument');
    const { nodeId } = await tell('DOM.querySelector', { nodeId: root.nodeId, selector });
    await tell('DOM.setFileInputFiles', { nodeId, files: [file] });
  };
  page.close = () => send('Target.closeTarget', { targetId });
  page.text = selector => page.js(s => { const e = document.querySelector(s); return e ? e.innerText.trim() : null; }, selector);
  page.value = selector => page.js(s => document.querySelector(s).value, selector);
  page.sees = selector => page.js(s => { const e = document.querySelector(s); return !!e && e.getClientRects().length > 0; }, selector);
  page.says = (selector, wanted, seconds = 5) => until(`"${wanted}" in ${selector}`, seconds, async () => (await page.text(selector) || '').includes(wanted))
    .catch(async e => { throw new Error(`${e.message}, it says "${await page.text(selector)}"`); });

  // Where a click lands: the middle of what is on the screen, in the row that
  // has this text if one is given. Refuses what is hidden or covered.
  const spot = (selector, row) => until(`${selector}${row ? ` of ${row}` : ''} to be clickable`, 5, () => page.js((selector, row) => {
    const e = [...document.querySelectorAll(selector)].find(e => !row || (e.closest('.row') || e).innerText.includes(row));
    if (!e || e.disabled) return null;
    e.scrollIntoView({ block: 'center' });
    const r = e.getBoundingClientRect();
    const x = r.x + r.width / 2, y = r.y + r.height / 2;
    const top = document.elementFromPoint(x, y);
    return r.width && top && (e.contains(top) || top.contains(e)) ? { x, y } : null;
  }, selector, row));
  page.click = async (selector, { row, times = 1 } = {}) => {
    const at = await spot(selector, row);
    for (let clickCount = 1; clickCount <= times; clickCount++) {
      for (const type of ['mousePressed', 'mouseReleased']) await tell('Input.dispatchMouseEvent', { type, ...at, button: 'left', clickCount });
    }
    await sleep(0.1);
  };
  page.key = async (key, modifiers = 0) => {
    const params = { key, code: key === ' ' ? 'Space' : key.length === 1 ? `Key${key.toUpperCase()}` : key, modifiers,
      windowsVirtualKeyCode: KEYS[key] || key.toUpperCase().charCodeAt(0) };
    const text = modifiers ? undefined : key === 'Enter' ? '\r' : key.length === 1 ? key : undefined;
    await tell('Input.dispatchKeyEvent', { type: text ? 'keyDown' : 'rawKeyDown', text, ...params });
    await tell('Input.dispatchKeyEvent', { type: 'keyUp', ...params });
    await sleep(0.1);
  };
  page.undo = () => page.key('z', CTRL);
  // Types over what a field holds, then Enter.
  page.type = async (selector, text) => {
    await page.click(selector);
    await page.key('a', CTRL);
    await page.key('Backspace');
    if (text) await tell('Input.insertText', { text });
    await page.key('Enter');
    await sleep(0.4); // saved
  };
  // Headless Chrome does not draw the list of a select: chosen from the page.
  page.choose = async (selector, value) => {
    await page.js((s, value) => {
      const e = document.querySelector(s);
      e.focus();
      e.value = value;
      ['input', 'change'].forEach(type => e.dispatchEvent(new Event(type, { bubbles: true })));
    }, selector, value);
    await sleep(0.6); // saved
  };

  // ----- the Record page -----
  page.rec = async () => {
    await page.click('#rec');
    await page.says('#state', 'Recording', 15);
  };
  page.stop = async () => {
    await page.click('#rec');
    await page.says('#state', 'Ready to record', 30);
    await until('the button to be free', 30, () => page.js(() => !document.getElementById('rec').disabled)); // mixed
    await sleep(0.5);
  };
  page.light = name => page.js(n => {
    const light = document.querySelector(`.light[data-name="${n}"]`).classList;
    return light.contains('on') ? 'green' : light.contains('found') ? 'blue' : 'grey';
  }, name);

  page.shot = async name => {
    const { data } = await tell('Page.captureScreenshot', { captureBeyondViewport: true });
    writeFileSync(`${WORK}/${name}.png`, Buffer.from(data, 'base64'));
  };
  pages.push(page);
  await page.go(path);
  return page;
}

shoot = name => Promise.all(pages.map((p, i) => p.shot(`${name}-${i + 1}`).catch(() => {}))); // a closed tab has no picture

// The end of a scenario.
export async function end() {
  pages.forEach(p => same(p.broken, [], `no error in the scripts of ${p.path}`));
  players.forEach(p => p.kill());
  const closed = new Promise(r => chrome.on('exit', r));
  ws.close();
  chrome.kill();
  await Promise.race([closed, sleep(5)]); // it writes in its folder until then
  process.exit(failures ? 1 : 0);
}
