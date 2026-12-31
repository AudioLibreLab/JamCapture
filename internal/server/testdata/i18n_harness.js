// Checks the texts of web/static in every language (node i18n_harness.js <web/static>):
// each one is translated, nothing is translated for nothing, and the {values} are kept.
// Prints "ok" or what is wrong.
'use strict';
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const dir = process.argv[2];
const read = f => fs.readFileSync(path.join(dir, f), 'utf8');
const files = fs.readdirSync(dir);
const problems = [];
const oneLine = s => s.trim().replace(/\s+/g, ' ');
const unescape = s => s.replace(/&amp;/g, '&').replace(/&lt;/g, '<').replace(/&gt;/g, '>');

// ----- what is shown -----
const used = new Set(['Recording', 'Waiting', 'Stopped', 'Record', 'Back to the recording, to stop it', 'The recording stopped: see why', // nav.js
    'Theme: auto', 'Theme: light', 'Theme: dark', // theme.js
    'backing', 'instrument', 'hardware', 'software']); // settings.js, the role of a channel
files.filter(f => f.endsWith('.js') && !f.startsWith('lang-') && f !== 'i18n.js').forEach(f => {
    for (const m of read(f).matchAll(/\btr\('((?:[^'\\]|\\.)*)'/g)) used.add(m[1].replace(/\\'/g, "'"));
});
{
    const player = read('player.js'); // tr(many or one)
    for (const m of player.matchAll(/'(\{n\} [a-z]+)'/g)) used.add(m[1]);
}
// The same in every language: names, units, signs.
const SAME = /^(JamCapture( \{\{version\}\})?|\{\{version\}\}|GitHub ›|GNU GPL v3 ›|A–B|A|B|Instrument|~\/\S+|\d+ s|REC \/ STOP|[^A-Za-z]*)$/;
files.filter(f => f.endsWith('.html')).forEach(f => {
    let page = read(f).replace(/<script[\s\S]*?<\/script>/g, '').replace(/<svg[\s\S]*?<\/svg>/g, '');
    const texts = [];
    page = page.replace(/<(\w+)([^>]*) data-t>([\s\S]*?)<\/\1>/g, (all, tag, attrs, inner) => { texts.push(inner); return ''; });
    for (const m of page.matchAll(/\s(?:title|aria-label|placeholder)="([^"]*)"/g)) texts.push(m[1]);
    for (const m of page.replace(/<!DOCTYPE[^>]*>/, '').matchAll(/>([^<]+)</g)) texts.push(unescape(m[1]));
    texts.map(oneLine).filter(t => t && !SAME.test(t)).forEach(t => used.add(t));
});

// ----- the languages -----
const context = {};
context.window = context;
const codes = files.map(f => (/^lang-(\w+)\.js$/.exec(f) || [])[1]).filter(Boolean);
codes.forEach(code => vm.runInNewContext(read(`lang-${code}.js`), context));
context.document = { documentElement: { lang: '' } };
vm.runInNewContext(read('i18n.js'), context);
const T = context.JCText;
const values = s => (s.match(/\{\w+\}/g) || []).sort().join();
const tags = s => (s.match(/<\/?\w+>/g) || []).sort().join();
codes.forEach(code => {
    const { texts, messages } = context.JCLang[code];
    used.forEach(t => { if (!(t in texts)) problems.push(`${code}: not translated: ${t}`); });
    Object.keys(texts).forEach(t => { if (!used.has(t)) problems.push(`${code}: no longer shown: ${t}`); });
    [texts, messages].forEach(all => Object.keys(all).forEach(t => {
        if (values(t) !== values(all[t]) || tags(t) !== tags(all[t])) problems.push(`${code}: other values or tags: ${t}`);
        if (/["<>]/.test(all[t].replace(/<\/?\w+>/g, ''))) problems.push(`${code}: would break an attribute: ${t}`);
    }));
});
files.filter(f => f.endsWith('.html')).forEach(f => codes.forEach(code => {
    if (!read(f).includes(`src="/static/lang-${code}.js"`)) problems.push(`${f} does not load lang-${code}.js`);
}));

// ----- the words of the page -----
const expect = (what, got, want) => { if (got !== want) problems.push(`${what}: ${got}, want ${want}`); };
expect('English', T('Moved {name} to the trash', { name: 'Blues' }), 'Moved Blues to the trash');
expect('English message', T.message('no recording named "x"'), 'no recording named "x"');
context.document.documentElement.lang = 'fr';
expect('French', T('Moved {name} to the trash', { name: 'Blues {n}' }), 'Blues {n} est à la corbeille');
expect('unknown text', T('Not there {n}', { n: 1 }), 'Not there 1');
expect('message', T.message('already recording'), 'un enregistrement est déjà en cours');
expect('message with a value', T.message('no recording named "Blues (1)"'), 'aucun enregistrement nommé « Blues (1) »'.replace('« ', '«\u00a0').replace(' »', '\u00a0»'));
expect('message in a message', T.message('Cannot save the song name: a song name cannot end like a take (-take01)'),
    'Impossible de garder le nom du morceau\u00a0: un nom de morceau ne peut pas finir comme une prise (-take01)');
expect('unknown message', T.message('strange failure'), 'strange failure');
expect('no message', T.message(undefined), undefined);
console.log(problems.length ? problems.join('\n') : 'ok');
