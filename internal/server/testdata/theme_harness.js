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
        const own = {};
        return { textContent: '', innerHTML: '', title: '', attrs: own, setAttribute: (k, v) => { own[k] = v; },
            addEventListener: (n, f) => { listeners[n] = f; }, click: () => listeners.click() };
    },
    addEventListener() {},
};
const localStorage = { getItem: k => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = v; } };

function fail(msg) { console.log(msg); process.exit(0); }

if (scenario === 'style-saved') store['jamcapture-style'] = 'jazzy';
const page = { document, localStorage, console };
if (scenario === 'style-no-storage') {
    // Blocked site data: reading localStorage itself throws.
    Object.defineProperty(page, 'localStorage', { get() { throw new Error('SecurityError'); } });
}
try {
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), page);
} catch (e) {
    fail('theme.js threw: ' + e.message);
}

const styleButton = buttons.find(b => b.className === 'style-toggle');
if (!styleButton) fail('no style switch in the nav');
if (!buttons.find(b => b.className === 'theme-toggle')) fail('theme switch lost');

// The switch shows only an icon (the nav must fit a phone); the name is in the
// tooltip and the accessible label.
const icons = new Set();
function checkButton(name) {
    if (!/^<svg[\s\S]*<\/svg>$/.test(styleButton.innerHTML.trim())) fail(name + ': button is not an SVG icon: ' + styleButton.innerHTML);
    if (/<text/.test(styleButton.innerHTML) || styleButton.textContent) fail(name + ': button shows text');
    if (!styleButton.title.includes(name)) fail('tooltip does not say ' + name + ': ' + styleButton.title);
    if (!(styleButton.attrs['aria-label'] || '').includes(name)) fail('label does not say ' + name);
    icons.add(styleButton.innerHTML);
}

if (scenario === 'style-default') {
    if (attrs['data-style'] !== undefined) fail('classic should set no data-style, got ' + attrs['data-style']);
    checkButton('Classic');
} else if (scenario === 'style-cycles') {
    checkButton('Classic');
    styleButton.click();
    if (attrs['data-style'] !== 'jazzy' || store['jamcapture-style'] !== 'jazzy') fail('first click: ' + attrs['data-style']);
    checkButton('Jazzy');
    styleButton.click();
    if (attrs['data-style'] !== 'funky') fail('second click: ' + attrs['data-style']);
    checkButton('Funky');
    if (icons.size !== 3) fail('the three styles should have different icons');
    styleButton.click();
    if (attrs['data-style'] !== undefined || store['jamcapture-style'] !== 'classic') fail('third click should come back to classic');
} else if (scenario === 'style-saved') {
    if (attrs['data-style'] !== 'jazzy') fail('saved style not applied: ' + attrs['data-style']);
} else if (scenario === 'style-no-storage') {
    checkButton('Classic');
    try { styleButton.click(); } catch (e) { fail('click threw: ' + e.message); }
    if (attrs['data-style'] !== 'jazzy') fail('the switch should work without storage: ' + attrs['data-style']);
} else {
    fail('unknown scenario ' + scenario);
}
console.log('ok');
