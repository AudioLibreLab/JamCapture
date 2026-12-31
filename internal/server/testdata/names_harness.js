// Runs web/static/names.js in node: node names_harness.js <names.js>
// Prints "ok" or the names that are wrong.
'use strict';
const fs = require('fs');
const vm = require('vm');
const context = {};
context.window = context;
vm.runInNewContext(fs.readFileSync(require('path').join(require('path').dirname(process.argv[2]), 'i18n.js'), 'utf8'), context);
vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), context);
const { song, stamp, inputs, linked, showLinked } = context.JCNames;

const wrong = [];
function same(got, want) {
    if (JSON.stringify(got) !== JSON.stringify(want)) wrong.push(JSON.stringify(got) + ', want ' + JSON.stringify(want));
}
same(song('Blues_20261209_101500'), 'Blues');
same(song('Blues_20261209_101500-take02'), 'Blues-take02');
same(song('My_song 12'), 'My_song 12'); // typed so: kept
same(song('_20261209_101500'), '_20261209_101500'); // nothing else to show
same([stamp('Blues_20261209_101500'), stamp('Blues')], ['_20261209_101500', '']);

const CARD = 'Meteor Lake-P HD Audio Controller ';
same(inputs(['guitar', 'backingtrack']), ['guitar', 'backing track']);
same(inputs([CARD + 'SoundWire microphones', CARD + 'Headset Microphone']), ['Microphone', 'Headset microphone']);
// Two that would read the same: their full names.
same(inputs([CARD + 'Digital Microphone', 'USB HD Audio Controller Microphone', 'voice']),
    [CARD + 'Digital Microphone', 'USB HD Audio Controller Microphone', 'voice']);
same(inputs(['Microphone', CARD + 'Digital Microphone']), ['Microphone', CARD + 'Digital Microphone']);
// Named by the user, or an audio interface: kept.
same(inputs(['Neumann mic', 'Scarlett 2i2 (input 1)']), ['Neumann mic', 'Scarlett 2i2 (input 1)']);
// The name of a downloaded track leads to its page; only a web link does.
const A = 'class="source" target="_blank" rel="noopener noreferrer" title="Open the page this track comes from"';
same(linked('R&B <1>', 'https://e.com/?a=1&b="'), `<a href="https://e.com/?a=1&amp;b=&quot;" ${A}>R&amp;B &lt;1&gt;</a>`);
same(linked('R&B', ''), '<span>R&amp;B</span>');
same(linked('R&B'), '<span>R&amp;B</span>');
same(linked('Blues', 'javascript:alert(1)'), '<span>Blues</span>');
// Drawn again only when it changes: a click may be under way.
let drawn = 0;
const el = { dataset: {}, set innerHTML(v) { drawn++; this.html = v; }, set textContent(v) { this.html = 'text:' + v; } };
showLinked(el, 'Blues', 'https://e.com/a');
showLinked(el, 'Blues', 'https://e.com/a');
same([drawn, el.html], [1, linked('Blues', 'https://e.com/a')]);
showLinked(el, 'Blues');
same(el.html, 'text:Blues');
showLinked(el, 'Blues', 'https://e.com/a');
same(drawn, 2);
console.log(wrong.length ? wrong.join('\n') : 'ok');
