// What a backing track plays: the whole song, a saved loop, or the passage from
// A to B that is not saved. One list, the same on the Record and Practice pages.
// The passage is remembered in this browser, so that choosing something else
// does not lose it.
window.JCLoops = (function () {
    'use strict';

    const tr = window.JCText;

    const KEY = 'jamcapture-passage:';
    const escapeHtml = text => text.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
    const isPassage = p => !!p && p.end > p.start;
    const samePlace = (x, y) => x.start === y.start && x.end === y.end;

    function clock(seconds) {
        const s = Math.floor(seconds);
        return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
    }

    // "0:58 – 1:33", to the millisecond when the two would read the same.
    function describe(p) {
        const format = clock(p.start) === clock(p.end) ? window.JCFormatMs : clock;
        return `${format(p.start)} – ${format(p.end)}`;
    }

    function recall(track) {
        try {
            const p = JSON.parse(localStorage.getItem(KEY + track));
            return isPassage(p) && p.speed >= 50 && p.speed <= 100 ? p : null;
        } catch (e) {
            return null; // private window, or nothing there
        }
    }

    function remember(track, p) {
        try {
            if (p) {
                localStorage.setItem(KEY + track, JSON.stringify({ start: p.start, end: p.end, speed: p.speed }));
            } else {
                localStorage.removeItem(KEY + track);
            }
        } catch (e) {
            // Private window: until something else is chosen.
        }
    }

    // The saved loop that is played, whatever the speed: a loop is a place in the
    // song. Of two at the same place, the one being changed, or of this speed.
    function playedLoop(settings, current) {
        const there = (settings.loops || []).filter(l => isPassage(l) && samePlace(l, settings.loop));
        return there.find(l => l.name === current) || there.find(l => l.speed === settings.speed) || there[0] || null;
    }

    // settings: of the track. current: the name of the loop being changed, if any.
    // The last passage that was not saved is always listed, whatever is played.
    // Returns { value, options: [{ value, label }] }; the values are "whole",
    // "loop:<name>", "changed" (a saved loop, moved) and "passage".
    function list(track, settings, current) {
        const saved = settings.loops || [];
        const loop = playedLoop(settings, current);
        const options = [{ value: 'whole', label: tr('Whole song') }]
            .concat(saved.map(l => ({ value: 'loop:' + l.name, label: `${l.name} · ${describe(l)}` })));
        const now = isPassage(settings.loop) ? settings.loop : null;
        const changed = now && !loop ? saved.find(l => l.name === current) : null;
        if (changed) {
            options.push({ value: 'changed', label: `${tr('{name}, changed', { name: changed.name })} · ${describe(now)}` });
        }
        const passage = now && !loop && !changed ? now : recall(track);
        if (passage && !saved.some(l => samePlace(l, passage))) {
            options.push({ value: 'passage', label: `${tr('A–B, not saved')} · ${describe(passage)}` });
        }
        return { value: !now ? 'whole' : loop ? 'loop:' + loop.name : changed ? 'changed' : 'passage', options };
    }

    // The speed kept for what is played: a saved loop or the whole song. null: a
    // passage that is not saved has none.
    function savedSpeed(settings, current) {
        const loop = playedLoop(settings, current);
        return loop ? loop.speed : isPassage(settings.loop) ? null : settings.song_speed || 100;
    }

    // The speeds, the one of now chosen. The saved one is marked once another one
    // is played: the way back.
    function speeds(settings, current) {
        const saved = savedSpeed(settings, current);
        const options = [];
        for (let p = 100; p >= 50; p -= 5) {
            options.push({ value: String(p), label: `${p} %${saved === p && p !== settings.speed ? ' · ' + tr('saved') : ''}` });
        }
        return { value: String(settings.speed), options };
    }

    // The loop and the speed of a choice, or null if it is no longer there. A
    // passage is chosen to be repeated; the whole song keeps Loop as it is.
    function settingsOf(track, settings, value) {
        if (value === 'whole') {
            return { loop: { enabled: settings.loop.enabled, start: 0, end: 0 }, speed: settings.song_speed || 100 };
        }
        const p = value === 'passage' ? recall(track) : (settings.loops || []).find(l => 'loop:' + l.name === value);
        return p ? { loop: { enabled: true, start: p.start, end: p.end }, speed: p.speed } : null;
    }

    // Keeps the passage on the screen, unless it is a saved loop, moved or not.
    function keep(track, settings, current) {
        const saved = settings.loops || [];
        const last = recall(track);
        if (last && saved.some(l => samePlace(l, last))) {
            remember(track, null); // saved since: it must not come back once that loop is moved
        }
        if (saved.some(l => l.name === current)) {
            return;
        }
        const { value } = list(track, settings);
        if (value === 'passage') {
            remember(track, { start: settings.loop.start, end: settings.loop.end, speed: settings.speed });
        }
    }

    // ----- the Loop switch of the Record page -----

    const LAST = 'jamcapture-last-loop:'; // the choice Loop comes back to

    // What that page plays: without Loop, the whole song. The Practice page keeps
    // its A and B when they do not repeat.
    function played(settings) {
        return settings.loop.enabled || !isPassage(settings.loop) ? settings
            : Object.assign({}, settings, settingsOf('', settings, 'whole'));
    }

    // Loop off: the whole song, once.
    function off(track, settings) {
        const passage = isPassage(settings.loop);
        try {
            if (passage) {
                keep(track, settings);
                localStorage.setItem(LAST + track, list(track, settings).value);
            } else {
                localStorage.removeItem(LAST + track);
            }
        } catch (e) {
            // Private window: Loop will repeat the whole song.
        }
        return { loop: { enabled: false, start: 0, end: 0 }, speed: passage ? settings.song_speed || 100 : settings.speed };
    }

    // Loop on: the last loop of this track, else the whole song.
    function on(track, settings) {
        let last = null;
        try {
            last = localStorage.getItem(LAST + track);
        } catch (e) {
            // Private window.
        }
        return (!isPassage(settings.loop) && last && settingsOf(track, settings, last)) ||
            { loop: Object.assign({}, settings.loop, { enabled: true }), speed: settings.speed };
    }

    // Fills a select. Only when it changes: it would close under the hand.
    function fill(select, choices) {
        const html = choices.options.map(o => `<option value="${escapeHtml(o.value)}">${escapeHtml(o.label)}</option>`).join('');
        if (select.dataset.options !== html) {
            select.dataset.options = html;
            select.innerHTML = html;
            select.value = choices.value;
        } else if (select.value !== choices.value) {
            select.value = choices.value;
        }
    }

    return { list, speeds, savedSpeed, playedLoop, settingsOf, played, off, on, keep, fill, forget: track => remember(track, null) };
})();
