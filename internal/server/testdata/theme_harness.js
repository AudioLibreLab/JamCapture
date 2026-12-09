// Runs web/static/theme.js in node with a fake page:
//   node theme_harness.js <theme.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;

const attrs = {};
const store = {};
const buttons = [];
const header = {
    querySelector: sel => buttons.find(b => sel === '.' + b.className) || null,
    appendChild: b => buttons.push(b),
};
const document = {
    readyState: 'complete',
    documentElement: {
        setAttribute: (k, v) => { attrs[k] = v; },
        removeAttribute: k => { delete attrs[k]; },
    },
    querySelector: sel => (sel === '.nav-header' ? header : null),
    createElement: () => {
        const listeners = {};
        return { textContent: '', title: '', setAttribute() {},
            addEventListener: (n, f) => { listeners[n] = f; }, click: () => listeners.click() };
    },
    addEventListener() {},
};
const localStorage = { getItem: k => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = v; } };

function fail(msg) { console.log(msg); process.exit(0); }

if (scenario === 'style-saved') store['jamcapture-style'] = 'jazzy';
vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), { document, localStorage, console });

const styleButton = buttons.find(b => b.className === 'style-toggle');
if (!styleButton) fail('no style switch in the nav');
if (!buttons.find(b => b.className === 'theme-toggle')) fail('theme switch lost');

if (scenario === 'style-default') {
    if (attrs['data-style'] !== undefined) fail('classic should set no data-style, got ' + attrs['data-style']);
    if (!/classic/i.test(styleButton.textContent)) fail('button does not say Classic: ' + styleButton.textContent);
} else if (scenario === 'style-cycles') {
    styleButton.click();
    if (attrs['data-style'] !== 'jazzy' || store['jamcapture-style'] !== 'jazzy') fail('first click: ' + attrs['data-style']);
    if (!/jazzy/i.test(styleButton.textContent)) fail('button does not say Jazzy: ' + styleButton.textContent);
    styleButton.click();
    if (attrs['data-style'] !== 'funky') fail('second click: ' + attrs['data-style']);
    styleButton.click();
    if (attrs['data-style'] !== undefined || store['jamcapture-style'] !== 'classic') fail('third click should come back to classic');
} else if (scenario === 'style-saved') {
    if (attrs['data-style'] !== 'jazzy') fail('saved style not applied: ' + attrs['data-style']);
} else {
    fail('unknown scenario ' + scenario);
}
console.log('ok');
