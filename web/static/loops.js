// What a backing track plays: the whole song, a saved loop, or the passage from
// A to B that is not saved. One list, the same on the Record and Practice pages.
// The passage is remembered in this browser, so that choosing something else
// does not lose it.
window.JCLoops = (function () {
    'use strict';

    const KEY = 'jamcapture-passage:';
    const escapeHtml = text => text.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
    const isPassage = p => !!p && p.end > p.start;
    const samePlace = (x, y) => x.start === y.start && x.end === y.end;

    function clock(seconds) {
        const s = Math.floor(seconds);
        return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
    }

    // "0:58 – 1:33 · 70 %", to the millisecond when the two would read the same.
    function describe(p) {
        const format = clock(p.start) === clock(p.end) ? window.JCFormatMs : clock;
        return `${format(p.start)} – ${format(p.end)} · ${p.speed} %`;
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

    // settings: of the track. current: the name of the loop being changed, if any.
    // Returns { value, options: [{ value, label }] }; the values are "whole",
    // "loop:<name>" and "passage".
    function list(track, settings, current) {
        const saved = settings.loops || [];
        const now = { start: settings.loop.start, end: settings.loop.end, speed: settings.speed };
        const kept = l => saved.some(s => samePlace(s, l) && s.speed === l.speed);
        const options = [{ value: 'whole', label: isPassage(now) ? 'Whole song' : `Whole song · ${settings.speed} %` }]
            .concat(saved.map(l => ({ value: 'loop:' + l.name, label: `${l.name} · ${describe(l)}` })));
        const passage = isPassage(now) ? (kept(now) ? null : now) : recall(track);
        if (passage && !kept(passage)) {
            const changed = passage === now && (saved.find(l => l.name === current) || saved.find(l => samePlace(l, now)));
            options.push({ value: 'passage', label: `${changed ? changed.name + ', changed' : 'Not saved'} · ${describe(passage)}` });
        }
        let value = 'whole';
        if (isPassage(now)) {
            const exact = saved.filter(l => samePlace(l, now) && l.speed === now.speed);
            value = !exact.length ? 'passage' : 'loop:' + (exact.find(l => l.name === current) || exact[0]).name;
        }
        return { value, options };
    }

    // The loop and the speed of a choice, or null if it is no longer there. A
    // passage is chosen to be repeated; the whole song keeps Loop as it is.
    function settingsOf(track, settings, value) {
        if (value === 'whole') {
            return { loop: { enabled: settings.loop.enabled, start: 0, end: 0 }, speed: settings.speed };
        }
        const p = value === 'passage' ? recall(track) : (settings.loops || []).find(l => 'loop:' + l.name === value);
        return p ? { loop: { enabled: true, start: p.start, end: p.end }, speed: p.speed } : null;
    }

    // Keeps the passage on the screen, unless it is saved under a name.
    function keep(track, settings) {
        const { value } = list(track, settings);
        if (value === 'passage') {
            remember(track, { start: settings.loop.start, end: settings.loop.end, speed: settings.speed });
        }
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

    return { list, settingsOf, keep, fill, forget: track => remember(track, null) };
})();
