// Runs web/static/icons.js in node, for one scenario:
//   node icons_harness.js <icons.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;

function fail(msg) { console.log(msg); process.exit(0); }
const context = { encodeURIComponent };
context.window = context;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
const { actions, addedActions } = context.JCIcons;

const blues = { name: 'Blues', mixed: 'Blues.flac', mkv: 'Blues.mkv' };
const none = { backing: new Set() };
const want = (html, ...parts) => parts.forEach(p => { if (!html.includes(p)) fail(`want ${p} in ${html}`); });
const lack = (html, ...parts) => parts.forEach(p => { if (html.includes(p)) fail(`do not want ${p} in ${html}`); });

if (scenario === 'order') {
    const html = actions(blues, none);
    const at = ['/api/files/download/Blues.flac', 'data-remix="Blues.mkv"', 'data-backing-on="Blues.flac"', 'data-delete="Blues"']
        .map(p => html.indexOf(p));
    if (at.some((x, i) => x < 0 || (i && x < at[i - 1]))) fail('wrong order: ' + at + ' ' + html);
    for (const text of ['Download', 'Remix', 'Use as backing track', 'Delete']) {
        want(html, `title="${text}"`, `aria-label="${text}"`);
    }
} else if (scenario === 'on-off') {
    const on = actions(blues, { backing: new Set(['Blues.flac']) });
    want(on, 'data-backing-off="Blues.flac"', 'aria-pressed="true"', 'title="Remove from backing tracks"');
    lack(on, 'data-backing-on');
    const off = actions(blues, { backing: new Set(['Blues.wav']) }); // another file
    want(off, 'data-backing-on="Blues.flac"', 'aria-pressed="false"', 'title="Use as backing track"');
    lack(off, 'data-backing-off');
} else if (scenario === 'no-mkv') {
    const html = actions({ name: 'Old', mixed: 'Old.flac', mkv: '' }, none);
    lack(html, 'emix');
    want(html, 'data-backing-on="Old.flac"');
} else if (scenario === 'no-mix') {
    const html = actions({ name: 'Raw', mixed: '', mkv: 'Raw.mkv' }, none);
    want(html, 'data-backing-nomix="Raw"', 'aria-pressed="false"', '/api/files/download/Raw.mkv');
    lack(html, 'data-backing-on');
} else if (scenario === 'remix-link') {
    const html = actions({ name: 'My #1', mixed: 'My #1.flac', mkv: 'My #1.mkv' }, { backing: new Set(), remixLink: true });
    want(html, 'href="/recordings?remix=My%20%231.mkv"');
    lack(html, 'data-remix');
} else if (scenario === 'escaping') {
    const html = actions({ name: 'A "b" #1 100%', mixed: 'A "b" #1 100%.flac', mkv: '' }, none);
    want(html, 'data-backing-on="A &quot;b&quot; #1 100%.flac"', 'A%20%22b%22%20%231%20100%25.flac');
} else if (scenario === 'added') {
    const html = addedActions({ name: 'iReal #2.mp3' });
    want(html, 'data-trash-backing="iReal #2.mp3"', '/api/backingtracks/download/iReal%20%232.mp3',
        'data-backing-added="iReal #2.mp3"', 'title="Imported backing track: it can’t be switched off, only deleted."');
    lack(html, 'data-remix', 'data-delete', 'data-backing-off', 'aria-pressed', 'icon on');
} else {
    fail('unknown scenario ' + scenario);
}
console.log('ok');
