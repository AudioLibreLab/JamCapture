// Runs web/static/nav.js in node with a fake page and server:
//   node nav_harness.js <nav.js>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
function fail(msg) { console.log(msg); process.exit(0); }
const flush = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };

const classes = new Set();
const link = { textContent: 'Record' }; // the word: the icon beside it stays
const entry = { title: '', querySelector: sel => (sel === 'span' ? link : null), set textContent(t) { fail('the icon is lost'); }, classList: { toggle: (c, v) => (v ? classes.add(c) : classes.delete(c)) } };
const document = { hidden: false, on: {}, querySelector: sel => (sel === '.menu a[href="/"]' ? entry : null),
    addEventListener: (n, f) => { document.on[n] = f; } };
let status = 'STANDBY';
let down = false;
let asked = 0;
let next = null;
const context = { document, setTimeout: f => { next = f; return 1; }, clearTimeout: () => { next = null; },
    fetch: async url => {
        if (url !== '/status') fail('asks ' + url);
        asked++;
        if (down) throw new Error('down');
        return { json: async () => ({ status }) };
    } };
context.window = context;
const later = async () => { const f = next; next = null; if (!f) fail('stopped asking'); f(); await flush(); };

(async () => {
    vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(process.argv[2]), 'i18n.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), context);
    await flush();
    if (link.textContent !== 'Record' || classes.size) fail('says it records at rest');
    status = 'RECORDING';
    await later();
    if (link.textContent !== 'Recording' || !classes.has('live')) fail('a recording is not shown: ' + link.textContent);
    down = true;
    await later();
    if (link.textContent !== 'Recording') fail('forgotten after one lost answer');
    down = false;
    status = 'READY'; // waits for an instrument: it will record
    await later();
    if (link.textContent !== 'Waiting' || !classes.has('live')) fail('waiting is not shown: ' + link.textContent);
    status = 'ERROR'; // it broke: not "Record" as if all was well
    await later();
    if (link.textContent !== 'Stopped' || !classes.has('live')) fail('a broken recording is not shown: ' + link.textContent);
    status = 'STANDBY';
    await later();
    if (link.textContent !== 'Record' || classes.size) fail('still shown after STOP');
    document.hidden = true;
    const before = asked;
    await later();
    if (asked !== before) fail('asks while nobody looks');
    document.hidden = false;
    status = 'RECORDING';
    document.on.visibilitychange();
    await flush();
    if (link.textContent !== 'Recording') fail('not up to date when the page is looked at again');
    console.log('ok');
})().catch(e => fail(e.stack));
