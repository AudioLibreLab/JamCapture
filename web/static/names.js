// The names shown on the pages, for a musician: a song without the date and
// time of its file name, "Microphone" for the built-in one instead of the
// model of the sound card. Only for display: the files and the configuration
// keep their names.
window.JCNames = (function () {
    'use strict';

    const tr = window.JCText;

    const CARD = /audio controller|hd[- ]audio|smart sound|built-in audio/i;

    // "Blues_20261209_101500-take02" -> "Blues-take02"
    const song = name => (name || '').replace(/(.)_\d{8}_\d{6}(?=$|[-_]take\d+$)/, '$1');

    // The date at the end of a name, to put back when the song is renamed.
    const stamp = name => (/_\d{8}_\d{6}$/.exec(name || '') || [''])[0];

    function input(name) {
        if (name === 'backingtrack') {
            return tr('backing track');
        }
        if (CARD.test(name) && /\bmic(rophones?)?\b/i.test(name)) {
            return /head(set|phones?)/i.test(name) ? tr('Headset microphone') : tr('Microphone');
        }
        return name;
    }

    // The built-in profile without instruments, in words.
    const profile = name => (name === 'computer-only' ? tr('Computer sound only') : name);

    // The same names, short; two that would read the same keep their full name.
    function distinct(names, short) {
        const labels = names.map(short);
        return names.map((name, i) => (labels.filter(l => l === labels[i]).length > 1 ? name : labels[i]));
    }

    return { song, stamp, distinct, profile, inputs: names => distinct(names, input) };
})();
