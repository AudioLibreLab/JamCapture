// Runs web/static/settings.js in node with a fake page and server:
//   node settings_harness.js <settings.js> <scenario>
// Prints "ok" or the reason it failed.
'use strict';
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const [, , scriptPath, scenario] = process.argv;

async function flush() { for (let i = 0; i < 40; i++) await Promise.resolve(); }

// ----- fake DOM: elements by id; innerHTML is kept as a string -----
const elements = {};
function makeEl(id) {
    const classes = new Set();
    const listeners = {};
    return {
        id, dataset: {}, textContent: '', innerHTML: '', value: '', checked: false, disabled: false,
        classList: {
            add: c => classes.add(c), remove: c => classes.delete(c), contains: c => classes.has(c),
            toggle: (c, on) => { const v = on === undefined ? !classes.has(c) : !!on; v ? classes.add(c) : classes.delete(c); return v; },
        },
        setAttribute() {}, removeAttribute() {},
        addEventListener: (n, f) => { (listeners[n] = listeners[n] || []).push(f); },
        fire: n => (listeners[n] || []).forEach(f => f({ target: elements[id] })),
    };
}
const $ = id => elements[id] || (elements[id] = makeEl(id));
const document = {
    getElementById: $,
    addEventListener: (n, f) => { document['on_' + n] = f; },
};

// A click on an element carrying data-<key>=<value>, or on #<id>.
function clickData(key, value, extra) {
    const el = extra || {}; // the clicked element itself, so the page's changes stay visible
    el.dataset = { [key]: value };
    document.on_click({ target: { closest: sel => (sel === `[data-${key}]` ? el : null) }, preventDefault() {} });
}
function clickId(id) {
    document.on_click({ target: { closest: sel => (sel === '#' + id ? $(id) : null) }, preventDefault() {} });
}

// ----- fake server -----
const posts = [];
let language = '';
let reloads = 0;
let active = 'xr18';
let profiles = ['2i2', 'xr18'];
let selectAnswer = null; // set to refuse /config/select
const brokenProfiles = new Set();
let sources = [
    { id: 'chrome', name: 'Chrome', enabled: true, playing: true, verified: true },
    { id: 'firefox', name: 'Firefox', enabled: true, playing: false, verified: false },
    { id: 'carla2', name: 'MyApp', enabled: true, playing: false, custom: true },
];
let playing = [{ name: 'Carla', suggested_match: 'Carla', jack: true, running: true }];
const CARD = 'Meteor Lake-P HD Audio Controller ';
const MIC = CARD + 'SoundWire microphones';
function details(name) {
    if (scenario === 'plain-inputs') {
        const channel = n => ({ name: n, role: 'instrument', sources: ['alsa_input.pci-0:capture_FL', 'alsa_input.pci-0:capture_FR'], volume: 4 });
        return { config: { channels: [channel(MIC), channel(CARD + 'Headset Microphone'), { name: 'backingtrack', role: 'backing' }],
            output_dir: '/music', format: 'flac', sample_rate: 48000 } };
    }
    if (brokenProfiles.has(name)) return { success: false, error: 'bad yaml' };
    return { config: { channels: [{ name: 'guitar', role: 'instrument', type: 'hardware', sources: ['in_FL'], volume: 1, delay: 0 },
        { name: 'ch1', role: 'instrument', type: 'hardware', volume: 4, delay: 0,
          sources: ['alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:capture_AUX0'] },
        { name: 'mic', role: 'instrument', type: 'hardware', volume: 3, delay: 20,
          sources: ['alsa_input.usb-Focusrite_Scarlett_2i2_USB_Y814JK8264026F-00.Direct__Direct__source:capture_FR'] },
        { name: 'main', role: 'instrument', type: 'hardware', volume: 4, delay: 0,
          sources: ['alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:capture_AUX16',
                    'alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:capture_AUX17'] },
        { name: 'backingtrack', role: 'backing', type: 'software', volume: 0.8, delay: 0 }],
        output_dir: '/music', format: 'flac', sample_rate: 48000, auto_mix: true } };
}
function route(path, options) {
    const body = options && options.body ? String(options.body) : '';
    if (options && options.method === 'POST') posts.push(path + ' ' + body);
    const form = new URLSearchParams(body);
    switch (path) {
    case '/config/profiles': return { profiles };
    case '/config/active': return { active_profile: active };
    case '/config/select':
        if (selectAnswer) return selectAnswer;
        active = form.get('profile');
        return { success: true };
    case '/api/backing-sources':
        return scenario === 'sources-error' ? { success: false, error: 'cannot read the config' } : { sources };
    case '/api/backing-sources/toggle': {
        const s = sources.find(x => x.id === form.get('id'));
        s.enabled = form.get('enabled') === 'true';
        return { success: true };
    }
    case '/api/sources/playing': return { success: true, sources: playing };
    case '/api/sources/add':
        return scenario === 'add-source-refused' ? { success: false, error: 'channel "carla" already exists' } : { success: true };
    case '/api/language':
        if (options && options.method === 'POST') {
            if (scenario === 'language-refused') return { success: false, error: 'Cannot save the language: disk full' };
            language = form.get('language');
        }
        return { success: true, language, system: 'fr', languages: [{ code: 'en', name: 'English' }, { code: 'fr', name: 'Français' }] };
    case '/api/config/globals':
        return { success: true, audio_player: 'xdg-open', recordings_directory: '~/rec', backingtracks_directory: '~/bt' };
    }
    if (path.startsWith('/config/details/')) return details(decodeURIComponent(path.slice('/config/details/'.length)));
    return {};
}
function fetch(url, options) {
    const body = route(url.split('?')[0], options);
    return Promise.resolve({ ok: body.success !== false, json: () => Promise.resolve(body) });
}

const context = {
    document, fetch, console, JSON, Promise, Object, Array, String, Set, URLSearchParams,
    encodeURIComponent, decodeURIComponent,
    setTimeout: () => 0, clearTimeout: () => {},
};
context.window = context;
context.location = { reload() { reloads++; } };

function fail(msg) { console.log(msg); process.exit(0); }
const html = id => $(id).innerHTML;

(async () => {
    if (scenario === 'profile-error') brokenProfiles.add('2i2');
    if (scenario === 'escapes-names') profiles = ['a"<b', 'xr18'];
    if (scenario === 'add-source-none-playing') playing = [];

    vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(scriptPath), 'i18n.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(scriptPath), 'names.js'), 'utf8'), context);
    vm.runInNewContext(fs.readFileSync(scriptPath, 'utf8'), context);
    await flush();

    if (scenario === 'language' || scenario === 'language-refused') {
        const options = html('language');
        if (!options.includes('<option value="">As the computer (Français)</option>') || !options.includes('<option value="en">English</option>')) fail('choices: ' + options);
        if ($('language').value !== '') fail('chosen: ' + $('language').value);
        $('language').value = 'en';
        $('language').fire('change');
        await flush();
        if (!posts.includes('/api/language language=en')) fail('not saved: ' + posts);
        if (scenario === 'language' && reloads !== 1) fail('the page stays in the other language');
        if (scenario === 'language-refused' && (reloads || $('language').value !== '' || !$('note').textContent.includes('disk full'))) fail('refused, but shown or silent: ' + $('note').textContent);
    } else if (scenario === 'profiles-listed') {
        const h = html('profiles');
        if (h.indexOf('xr18') < 0 || h.indexOf('xr18') > h.indexOf('2i2')) fail('active profile not first: ' + h);
        if (!/xr18[^]*✓/.test(h.slice(0, h.indexOf('2i2')))) fail('active profile not marked ✓: ' + h);
        if (!h.includes('data-activate="2i2"') || h.includes('data-activate="xr18"')) fail('activate links wrong: ' + h);
        if (!h.includes('guitar')) fail('channels not shown: ' + h);
    } else if (scenario === 'activate-profile') {
        clickData('activate', '2i2');
        await flush();
        if (!posts.includes('/config/select profile=2i2')) fail('select not posted: ' + posts);
        const h = html('profiles');
        if (h.indexOf('2i2') > h.indexOf('xr18')) fail('2i2 not first after activation: ' + h);
    } else if (scenario === 'activate-refused') {
        selectAnswer = { success: false, error: 'a recording session is active: stop it first' };
        clickData('activate', '2i2');
        await flush();
        if (!$('note').textContent.includes('a recording session is active')) fail('error not shown: ' + $('note').textContent);
        const h = html('profiles');
        if (h.indexOf('xr18') > h.indexOf('2i2')) fail('active mark moved: ' + h);
    } else if (scenario === 'profile-error') {
        const h = html('profiles');
        if (!h.includes('bad yaml')) fail('profile error not shown: ' + h);
        if (!h.includes('guitar')) fail('other profile not rendered: ' + h);
    } else if (scenario === 'toggle-backing-source') {
        clickData('source', 'firefox', { checked: false });
        await flush();
        if (!posts.includes('/api/backing-sources/toggle id=firefox&enabled=false')) fail('toggle not posted: ' + posts);
        if (/data-source="firefox"[^>]*checked/.test(html('sources'))) fail('firefox still ticked: ' + html('sources'));
        if (!/Chrome[^]*playing/.test(html('sources'))) fail('playing mark missing: ' + html('sources'));
    } else if (scenario === 'folders-shown') {
        if (!html('folders').includes('~/rec') || !html('folders').includes('~/bt')) fail('folders not shown: ' + html('folders'));
    } else if (scenario === 'add-source') {
        if ($('source-name').value !== 'Carla') fail('name not prefilled: ' + $('source-name').value);
        if ($('source-role').value !== 'instrument') fail('JACK app not proposed as instrument: ' + $('source-role').value);
        $('source-to-profile').checked = true;
        const before = posts.length;
        clickId('add-source');
        await flush();
        if (!posts.includes('/api/sources/add name=Carla&role=instrument&match=Carla&add_to_profile=true')) fail('add not posted: ' + posts.slice(before));
    } else if (scenario === 'add-source-none-playing') {
        if (!html('source-pick').includes('No app playing')) fail('no hint: ' + html('source-pick'));
        if (!$('add-source').disabled) fail('Add enabled with nothing to add');
    } else if (scenario === 'details-toggle') {
        // The active profile opens unfolded; a click on a name folds or unfolds it.
        clickData('details', 'xr18');
        await flush();
        if (html('profiles').includes('guitar')) fail('active profile channels not folded: ' + html('profiles'));
        clickData('details', '2i2');
        await flush();
        if (!html('profiles').includes('guitar')) fail('2i2 channels not shown: ' + html('profiles'));
    } else if (scenario === 'sources-error') {
        if (!$('note').textContent.includes('cannot read the config')) fail('error not shown: ' + $('note').textContent);
        if (html('sources').includes('No backing source')) fail('a failed list looks empty: ' + html('sources'));
    } else if (scenario === 'toggle-sends-box-state') {
        // Untick then re-tick before the list reloads: the box says what to save.
        const box = { checked: true, disabled: false };
        clickData('source', 'firefox', box);
        if (!box.disabled) fail('box clickable while its change is saved');
        await flush();
        if (!posts.includes('/api/backing-sources/toggle id=firefox&enabled=true')) fail('saved the cached state, not the box: ' + posts);
    } else if (scenario === 'source-labels') {
        const h = html('sources');
        if (/unverified/.test(h)) fail('a word that worries for nothing: ' + h);
        if (!/MyApp[^]*custom/.test(h)) fail('custom label missing: ' + h);
        if (!html('source-pick').includes('● Carla')) fail('running mark missing: ' + html('source-pick'));
    } else if (scenario === 'add-source-refused') {
        // The note is at the top of the page: the answer must show next to Add too.
        clickId('add-source');
        await flush();
        if (!$('source-hint').textContent.includes('already exists')) fail('refusal not shown next to Add: ' + $('source-hint').textContent);
        if (!$('source-hint').classList.contains('err')) fail('refusal not marked as an error');
    } else if (scenario === 'channels-compact') {
        // One folded line per channel (name + short input); unfolded: the details.
        const h = html('profiles');
        const items = h.split('<details').slice(1);
        if (items.length !== 5) fail('want 5 folding channels, got ' + items.length + ': ' + h);
        const summary = it => (it.match(/<summary[^>]*>([^]*?)<\/summary>/) || [])[1] || '';
        const ch1 = items.find(it => summary(it).includes('ch1'));
        if (!ch1 || !summary(ch1).includes('BEHRINGER XR18 · AUX0')) fail('ch1 line lacks its short input: ' + (ch1 && summary(ch1)));
        if (summary(ch1).includes('alsa_input') || summary(ch1).includes('volume')) fail('details in the folded line: ' + summary(ch1));
        const body = ch1.slice(ch1.indexOf('</summary>'));
        for (const want of ['alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:capture_AUX0', 'Volume', '4', 'Delay', 'Role', 'instrument']) {
            if (!body.includes(want)) fail('ch1 details lack ' + want + ': ' + body);
        }
        const main = items.find(it => summary(it).includes('main'));
        if (!summary(main).includes('BEHRINGER XR18 · AUX16 + AUX17')) fail('device repeated for each port: ' + summary(main));
        const mic = items.find(it => summary(it).includes('mic'));
        if (!mic.includes('20 ms')) fail('mic delay missing: ' + mic);
    } else if (scenario === 'plain-inputs') {
        const h = html('profiles');
        for (const want of ['>Microphone<', '>Headset microphone<', '>backing track<', `title="${MIC}"`]) {
            if (!h.includes(want)) fail('no ' + want + ': ' + h);
        }
        if (h.includes('FL + FR</span></summary>')) fail('port names in the folded line: ' + h);
        if (!h.includes('capture_FL')) fail('the ports are no longer in the details: ' + h);
        if (h.includes('48000')) fail('format not under Advanced: ' + h);
        if (!$('format').textContent.includes('flac · 48000 Hz')) fail('format: ' + $('format').textContent);
    } else if (scenario === 'escapes-names') {
        const h = html('profiles');
        if (h.includes('a"<b')) fail('raw name in HTML: ' + h);
        clickData('activate', 'a"<b');
        await flush();
        if (!posts.includes('/config/select ' + new URLSearchParams({ profile: 'a"<b' }))) fail('wrong profile posted: ' + posts);
    } else {
        fail('unknown scenario ' + scenario);
    }
    console.log('ok');
})().catch(e => fail('harness error: ' + (e && e.stack || e)));
