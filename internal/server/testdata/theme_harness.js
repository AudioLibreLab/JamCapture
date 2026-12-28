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
    activeElement: null,
    createElement: () => {
        const listeners = {};
        const own = {};
        const el = { textContent: '', innerHTML: '', title: '', hidden: false, dataset: {}, children: [], attrs: own,
            setAttribute: (k, v) => { own[k] = v; },
            addEventListener: (n, f) => { listeners[n] = f; },
            appendChild: c => el.children.push(c),
            contains: c => c === el || el.children.some(x => x.contains(c)),
            focus: () => { document.activeElement = el; },
            click: () => listeners.click({ target: el }),
            key: (key, target) => {
                const e = { key, target: target || el, stopped: false, prevented: false,
                    stopPropagation() { e.stopped = true; }, preventDefault() { e.prevented = true; } };
                listeners.keydown(e);
                return e;
            } };
        return el;
    },
    on: {},
    addEventListener: (n, f) => { document.on[n] = f; },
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
    page.window = page;
    vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), page);
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), page);
} catch (e) {
    fail('theme.js threw: ' + e.message);
}

const styleButton = buttons.find(b => b.className === 'style-toggle');
if (!styleButton) fail('no style switch in the nav');
if (!buttons.find(b => b.className === 'theme-toggle')) fail('theme switch lost');

const menu = buttons.find(b => b.className === 'style-menu');
if (!menu) fail('no style menu in the nav');
const item = name => menu.children.find(c => c.dataset.style === name) || fail('no ' + name + ' in the menu');
const checked = () => menu.children.filter(c => c.attrs['aria-checked'] === 'true').map(c => c.dataset.style).join();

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
} else if (scenario === 'style-menu') {
    if (!menu.hidden || styleButton.attrs['aria-expanded'] !== 'false') fail('menu open at load');
    const names = { classic: 'Classic', jazzy: 'Jazzy', funky: 'Funky', bluesy: 'Bluesy', hiphop: 'Hip-hop', electro: 'Electro' };
    if (menu.children.map(c => c.dataset.style).join() !== Object.keys(names).join()) fail('menu: ' + menu.children.map(c => c.dataset.style));
    for (const [style, name] of Object.entries(names)) {
        styleButton.click();
        if (menu.hidden || styleButton.attrs['aria-expanded'] !== 'true') fail('menu not open');
        if (!item(style).innerHTML.includes(name) || !item(style).innerHTML.includes('<svg')) fail('entry without icon or name: ' + item(style).innerHTML);
        item(style).click();
        if (attrs['data-style'] !== (style === 'classic' ? undefined : style)) fail(style + ' gives ' + attrs['data-style']);
        if (store['jamcapture-style'] !== style) fail('saved ' + store['jamcapture-style']);
        if (checked() !== style) fail('ticked: ' + checked());
        if (!menu.hidden) fail('menu still open after a choice');
        checkButton(name);
    }
    if (icons.size !== 6) fail('the styles should have different icons: ' + icons.size);
} else if (scenario === 'style-menu-closes') {
    styleButton.click();
    document.on.click({ target: item('jazzy') });
    if (menu.hidden) fail('closed by a click inside');
    document.on.click({ target: {} });
    if (!menu.hidden) fail('a click elsewhere leaves it open');
    styleButton.click();
    styleButton.click();
    if (!menu.hidden) fail('the switch does not close it');
    if (attrs['data-style'] !== undefined) fail('style changed without a choice');
} else if (scenario === 'style-menu-keys') {
    styleButton.click();
    if (document.activeElement !== item('classic')) fail('the current style has no focus');
    menu.key('ArrowDown', item('classic'));
    if (document.activeElement !== item('jazzy')) fail('ArrowDown');
    menu.key('ArrowUp', item('classic'));
    if (document.activeElement !== item('electro')) fail('ArrowUp from the first entry');
    // On the Record page, Space starts a recording: not from the menu.
    if (!menu.key(' ', item('jazzy')).stopped) fail('Space reaches the page');
    menu.key('Escape', item('jazzy'));
    if (!menu.hidden || document.activeElement !== styleButton) fail('Escape');
    styleButton.click();
    const tab = menu.key('Tab', item('classic'));
    if (!menu.hidden || tab.prevented || document.activeElement !== styleButton) fail('Tab does not leave the menu');
} else if (scenario === 'style-saved') {
    if (attrs['data-style'] !== 'jazzy') fail('saved style not applied: ' + attrs['data-style']);
} else if (scenario === 'style-no-storage') {
    checkButton('Classic');
    try { styleButton.click(); item('jazzy').click(); } catch (e) { fail('click threw: ' + e.message); }
    if (attrs['data-style'] !== 'jazzy') fail('the switch should work without storage: ' + attrs['data-style']);
} else {
    fail('unknown scenario ' + scenario);
}
console.log('ok');
