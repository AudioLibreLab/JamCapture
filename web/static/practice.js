// JamCapture Practice page: the passage and the speed of the current backing
// track. What is set here is saved for the track, and REC plays the same.
(function () {
    'use strict';

    const tr = window.JCText;

    const STATUS_POLL_MS = 1000;
    const MAX_TRANSPOSE = 12; // semitones
    const MIN_LOOP = 0.05; // seconds, as the server
    const NOTE_MS = 6000;
    const MAX_LOOPS = 50; // saved for a song, as the server
    const HEAR_KEY = 'jamcapture-hear-seconds';

    const $ = id => document.getElementById(id);
    const player = window.JCPlayer($('player'));
    const wave = window.JCWaveform($('wave'), {
        move: (which, t) => {
            if (!dragged) {
                remember();
                dragged = true;
            }
            if (which === 'a') {
                setMarkers(b === null ? t : Math.min(t, b - MIN_LOOP), b);
            } else {
                setMarkers(a, a === null ? t : Math.max(t, a + MIN_LOOP));
            }
            render();
        },
        done: () => {
            dragged = false;
            apply();
        },
        seek,
    });
    const progress = window.JCProgress(player, { restart, seek });

    let track = null;
    let a = null;           // the markers, in seconds; one alone does not loop
    let b = null;
    let loop = false;
    let songSpeed = 0;      // percent, kept for the whole song; 0: never set
    let transpose = 0;      // semitones
    let loops = [];         // the saved ones, in the order of the song; never changed in place
    let current = null;     // the name of the one that was loaded or saved last
    let loopsChanged = false; // to send with the next save
    let naming = null;      // the name field is open: 'new' or 'rename'
    let past = [];          // A, B, the loop and the saved loops before each change, for undo
    let lastStep = null;    // the marker being moved step by step: undone in one go
    let dragged = false;
    let hearing = null;     // what repeats while a marker is set: 'a', 'join' or null
    let heard = '';         // the same with its times, as the player has it
    let blocked = false;    // a recording is under way
    let saving = null;      // the save under way
    let tracks = [];        // all the backing tracks
    let choosing = false;   // their list is open
    let unsaved = false;
    let noteTimer = null;

    // ===== small helpers =====

    const formatTime = window.JCFormatMs;
    const loopList = window.JCLoops;

    // "1:02.5", "62.5" or "62,5"; null if it is not a time.
    function parseTime(text) {
        const parts = text.trim().replace(',', '.').split(':');
        if (parts.length > 3 || !parts.every(p => /^\d+(\.\d*)?$/.test(p))) {
            return null;
        }
        return parts.reduce((total, p) => total * 60 + Number(p), 0);
    }

    function say(text) {
        $('note').textContent = text;
        $('note').classList.remove('hidden');
        clearTimeout(noteTimer);
        noteTimer = setTimeout(() => $('note').classList.add('hidden'), NOTE_MS);
    }

    async function ask(url, body) {
        const response = await fetch(url, body && {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        const data = await response.json();
        if (data.success === false) {
            throw new Error(tr.message(data.error) || tr('Request refused'));
        }
        return data;
    }

    // ===== the passage =====

    const toMs = t => (t === null ? null : Math.round(t * 1000) / 1000);
    const both = () => a !== null && b !== null;

    function setMarkers(newA, newB) {
        a = toMs(newA);
        b = toMs(newB);
    }

    const speed = () => Number($('speed').value) || 100;
    const now = () => ({ a, b, loop, loops, current, speed: speed() });
    // The speed counts only where it was changed with the rest, by a saved loop.
    const same = (x, y) => ['a', 'b', 'loop', 'loops', 'current'].every(k => x[k] === y[k]) && (!x.withSpeed || x.speed === y.speed);

    // Keeps A, B and the loop, before they change.
    function remember(step, withSpeed) {
        if (step && step === lastStep) {
            return;
        }
        lastStep = step || null;
        past.push(Object.assign(now(), { withSpeed }));
    }

    // What the last change did not change is not worth an undo.
    function trimPast() {
        while (past.length && same(past[past.length - 1], now())) {
            past.pop();
            lastStep = null;
        }
    }

    function undo() {
        if (past.length) {
            const was = past.pop();
            $('note').classList.add('hidden'); // what it said is undone
            lastStep = null;
            setMarkers(was.a, was.b);
            loop = was.loop;
            if (was.withSpeed) {
                $('speed').value = was.speed;
            }
            if (was.loops !== loops) {
                loops = was.loops;
                loopsChanged = true;
            }
            current = was.current;
            naming = null;
            apply();
        }
    }

    function settings() {
        return {
            // One marker alone is not a passage: nothing loops yet.
            loop: both() ? { enabled: loop, start: a, end: b }
                : { enabled: loop && a === null && b === null, start: 0, end: 0 },
            speed: Number($('speed').value) || 100,
            song_speed: songSpeed || undefined,
            transpose,
            tune: Number($('tune').value) || 0, // cents
            volume: Number($('volume').value) || 100, // percent, one for the song and its loops
        };
    }

    // ===== the saved loops =====

    const found = () => loops.find(l => l.name === current);

    function setLoops(changed) {
        loops = changed.sort((x, y) => x.start - y.start || x.end - y.end);
        loopsChanged = true;
    }

    function loadLoop(name) {
        const saved = loops.find(l => l.name === name);
        if (!saved) {
            return;
        }
        if (saved.end > player.duration + 0.05) {
            say(tr('{name} is past the end of the track', { name }));
            return;
        }
        remember(null, true);
        setMarkers(saved.start, saved.end);
        loop = true;
        $('speed').value = saved.speed;
        current = name;
        naming = null;
        apply();
        if (!hearing) {
            player.currentTime = a;
        }
    }

    // The whole song, a saved loop, or the passage that is not saved.
    function chooseLoop(value) {
        $('loop-choice').blur(); // the keys act again
        if (value.startsWith('loop:')) {
            loadLoop(value.slice(5));
        } else {
            const chosen = loopList.settingsOf(track.name, played(), value);
            if (chosen) {
                remember(null, true);
                const passage = chosen.loop.end > chosen.loop.start;
                setMarkers(passage ? chosen.loop.start : null, passage ? chosen.loop.end : null);
                loop = chosen.loop.enabled;
                $('speed').value = chosen.speed;
                current = null;
                naming = null;
                apply();
                if (passage && !hearing) {
                    player.currentTime = a;
                }
            }
        }
        render(); // also when nothing was chosen: the list shows what is played
    }

    function updateLoop() {
        if (found() && both()) {
            remember();
            setLoops(loops.map(l => (l.name === current ? { name: l.name, start: a, end: b, speed: speed() } : l)));
            apply();
        }
    }

    function deleteLoop() {
        remember();
        setLoops(loops.filter(l => l.name !== current));
        say(tr('{name} deleted; Undo brings it back', { name: current }));
        current = null;
        naming = null;
        apply();
    }

    function openNaming(what) {
        let n = 1;
        while (loops.some(l => l.name === tr('Loop {n}', { n }))) {
            n++;
        }
        naming = what;
        $('loop-name').value = what === 'rename' ? current : tr('Loop {n}', { n });
        // The name is asked where the button is.
        $(what === 'rename' ? 'loop-row' : 'new-row').after($('loop-edit'));
        render();
        $('loop-name').focus();
        $('loop-name').select();
    }

    function closeNaming() {
        naming = null;
        $('loop-name').blur();
        render();
    }

    function confirmName() {
        const name = $('loop-name').value.trim();
        const renamed = naming === 'rename';
        if (!name) {
            say(tr('Give the loop a name'));
            return;
        }
        if (loops.some(l => l.name === name && !(renamed && name === current))) {
            say(tr('There is already a loop named {name}', { name }));
            return;
        }
        if (!renamed && !both()) {
            closeNaming(); // cleared meanwhile
            return;
        }
        remember();
        setLoops(renamed ? loops.map(l => (l.name === current ? Object.assign({}, l, { name }) : l))
            : loops.concat({ name, start: a, end: b, speed: speed() }));
        current = name;
        closeNaming();
        apply();
    }

    function renderLoops() {
        const lit = found();
        if (track) {
            loopList.fill($('loop-choice'), loopList.list(track.name, played(), current));
            loopList.fill($('speed'), loopList.speeds(played(), current));
        }
        // A saved loop has its own button, Update.
        $('speed-save').classList.toggle('hidden', a !== null || b !== null || loopList.savedSpeed(played()) === speed());
        $('loop-row').classList.toggle('hidden', !lit || !both());
        const moved = lit && both() && (lit.start !== a || lit.end !== b || lit.speed !== speed());
        $('loop-update').classList.toggle('hidden', !moved);
        $('loop-save').textContent = loops.length ? tr('Save as new loop') : tr('Save this loop');
        $('loop-save').classList.toggle('hidden', !!naming || !both() || !!(lit && !moved) || loops.length >= MAX_LOOPS);
        $('new-row').classList.toggle('hidden', $('loop-save').classList.contains('hidden'));
        $('loop-edit').classList.toggle('hidden', !naming);
        $('loop-ok').textContent = naming === 'rename' ? tr('Rename') : tr('Save');
    }

    // The settings, with the saved loops.
    const played = () => Object.assign(settings(), { loops });

    // Sets A or B. The loop starts once both are there.
    function setMarker(which, t, step) {
        if (!(player.duration > 0)) {
            return;
        }
        remember(step);
        t = Math.max(0, Math.min(t, player.duration));
        const had = both();
        if (which === 'a') {
            // Past B: a new passage begins.
            setMarkers(t, b !== null && b - t < MIN_LOOP ? null : b);
        } else {
            const start = a === null ? 0 : a;
            if (t - start < MIN_LOOP) {
                past.pop();
                say(tr('B must come after A'));
                render();
                return;
            }
            setMarkers(start, t);
        }
        if (both() && !had) {
            loop = true;
        } else if (!both()) {
            loop = false;
        }
        apply();
    }

    function step(which, e) {
        const t = which === 'a' ? a : b;
        if (t === null) {
            return;
        }
        const size = e.shiftKey ? 0.1 : e.altKey ? 0.001 : 0.01;
        const next = toMs(t + (e.dir === '-' ? -size : size));
        const tooClose = both() && (which === 'a' ? b - next : next - a) < MIN_LOOP - 1e-9;
        if (!tooClose) {
            setMarker(which, next, which);
        }
    }

    function toggleLoop() {
        if ((a === null) !== (b === null)) {
            say(a === null ? tr('Set A first') : tr('Set B first'));
            return;
        }
        remember();
        loop = !loop;
        apply();
    }

    function clear() {
        remember();
        setMarkers(null, null);
        loop = false;
        current = null;
        loopList.forget(track.name);
        apply();
    }

    function setTranspose(semitones) {
        transpose = Math.max(-MAX_TRANSPOSE, Math.min(semitones, MAX_TRANSPOSE));
        apply();
    }

    // ===== hearing A, or the join from B to A =====

    // The part to repeat, or null. The one of the join is played as the loop
    // will: up to B, then from A.
    function hearPart() {
        const seconds = Number($('hear-seconds').value) || 2;
        const length = player.duration > 0 ? player.duration : Infinity; // still loading
        if (hearing === 'a' && a !== null) {
            const start = Math.max(0, Math.min(a, length - MIN_LOOP));
            const end = Math.min(start + seconds, length);
            return { start, end, from: start, until: end };
        }
        if (hearing === 'join' && both() && length - a >= MIN_LOOP) {
            const end = Math.min(b, length); // the file may be shorter than it was
            return { start: a, end, from: Math.max(a, toMs(end - seconds)), until: a + seconds };
        }
        return null;
    }

    // Tells the player, only when the part changes: it starts it again.
    function updateHearing() {
        const part = hearPart();
        const now = part ? JSON.stringify(part) : '';
        if (!part) {
            hearing = null;
            wave.unfocus();
        }
        if (now !== heard) {
            heard = now;
            player.hear(part);
        }
    }

    function focusHeard() {
        if (hearing) {
            wave.focus(hearing === 'a' ? a : b, Number($('hear-seconds').value) || 2);
        }
    }

    function stopHearing() {
        hearing = null;
        updateHearing();
        render();
    }

    function hear(which) {
        if (hearing === which) {
            stopHearing();
            return;
        }
        if (blocked) {
            return;
        }
        hearing = which;
        updateHearing();
        focusHeard();
        if (player.paused) {
            play();
        }
        render();
    }

    // The time to hear is a habit, not a setting of the track.
    function loadHearSeconds() {
        let saved = null;
        try {
            saved = localStorage.getItem(HEAR_KEY);
        } catch (e) {
            // Private window: the default.
        }
        $('hear-seconds').value = ['1', '2', '3', '5', '10'].includes(saved) ? saved : '2';
    }

    function setHearSeconds() {
        try {
            localStorage.setItem(HEAR_KEY, $('hear-seconds').value);
        } catch (e) {
            // Kept until the page is closed.
        }
        updateHearing();
        focusHeard();
        $('hear-seconds').blur(); // the keys act again
    }

    // Heard now, saved for the next time.
    function apply() {
        trimPast();
        loopList.keep(track.name, played(), current); // choosing something else will not lose it
        // The pencil, the bin and "update" are about the loop the list shows.
        const shown = loopList.playedLoop(played(), current);
        if (shown) {
            current = shown.name;
        }
        player.setSettings(settings());
        updateHearing();
        render();
        save();
    }

    // One request at a time; only the last state matters.
    function save() {
        unsaved = true;
        saving = saving || sendChanges();
    }

    async function sendChanges() {
        while (unsaved) {
            unsaved = false;
            // The saved loops only when they change: another device may have added one.
            const withLoops = loopsChanged;
            loopsChanged = false;
            try {
                const answer = await ask('/api/backingtracks/settings', Object.assign({ name: track.name }, settings(), withLoops ? { loops } : {}));
                if (withLoops && !answer.loops_kept) {
                    throw new Error(tr('the loops are not kept by this old version. Close JamCapture, start the new one, reload the page'));
                }
            } catch (e) {
                loopsChanged = loopsChanged || withLoops;
                say(tr('Not saved: {why}', { why: e.message }));
            }
        }
        saving = null;
    }

    // ===== the choice of the track =====

    function openChooser(open) {
        if (open && !choosing) {
            $('track-search').value = '';
        }
        choosing = open;
        renderChooser();
        // With a finger, the keyboard would hide the list.
        if (open && track && tracks.length >= window.JCNames.TRACK_SEARCH_FROM && window.matchMedia('(pointer: fine)').matches) {
            $('track-search').focus();
        }
    }

    function renderChooser() {
        $('track-chooser').classList.toggle('hidden', !choosing);
        $('track-change').setAttribute('aria-expanded', choosing ? 'true' : 'false');
        $('track-search').classList.toggle('hidden', tracks.length < window.JCNames.TRACK_SEARCH_FROM);
        $('track-list').innerHTML = window.JCNames.trackRows(tracks, $('track-search').value,
            tr('No backing track yet: add one on the Record page')).html;
    }

    async function chooseTrack(name) {
        player.pause();
        stopHearing();
        try {
            await saving; // the last changes are for the track being left
            await ask('/api/backingtracks/select', { name });
            openChooser(false);
            await loadTrack();
        } catch (e) {
            say(e.message);
        }
    }

    // ===== playing =====

    function togglePlay() {
        if (!player.paused) {
            player.pause();
            stopHearing();
        } else if (blocked) {
            say(tr('A recording is under way'));
        } else {
            const set = settings().loop;
            const t = player.currentTime;
            if (set.enabled && set.end > 0 && (t < set.start || t >= set.end)) {
                player.currentTime = set.start;
            }
            play();
        }
    }

    function seek(t) {
        stopHearing();
        player.currentTime = t;
        render();
    }

    // From the start of the passage, or of the song, as on the Record page.
    function restart() {
        seek(player.startPoint());
        if (player.paused) {
            play();
        }
    }

    function play() {
        progress.show($('transport'));
        player.play().catch(e => {
            stopHearing(); // no button lit without a sound
            say(tr('Could not play: {why}', { why: e.message }));
        });
    }

    async function pollStatus() {
        try {
            const data = await ask('/status');
            blocked = data.status === 'READY' || data.status === 'RECORDING';
        } catch (e) {
            // Keep the last known state.
        }
        if (blocked && !player.paused) {
            player.pause(); // it would be recorded
            stopHearing();
        }
        if (blocked) {
            progress.show(null);
        }
        render();
        setTimeout(pollStatus, STATUS_POLL_MS);
    }

    // ===== the page =====

    function setText(input, t) {
        if (document.activeElement !== input) {
            input.value = t === null ? '' : formatTime(t);
        }
    }

    function render() {
        const playing = !player.paused;
        $('play').textContent = playing ? '❚❚' : '▶';
        $('play').title = playing ? tr('Pause') : tr('Play');
        $('play').setAttribute('aria-label', $('play').title);
        $('play').disabled = blocked;
        $('track-change').classList.toggle('hidden', blocked || !track); // REC plays this one
        if (blocked && track && choosing) {
            openChooser(false);
        }
        $('blocked').classList.toggle('hidden', !blocked);
        $('approx').classList.toggle('hidden', player.exact);
        $('loop').classList.toggle('on', loop);
        $('loop').setAttribute('aria-checked', loop ? 'true' : 'false');
        setText($('a-time'), a);
        setText($('b-time'), b);
        $('transpose-value').textContent = window.JCFormatSigned(transpose);
        $('tune-value').textContent = window.JCFormatSigned(Number($('tune').value));
        $('volume-value').textContent = `${$('volume').value} %`;
        ['transpose-minus', 'transpose-value', 'transpose-plus', 'tune', 'tune-value'].forEach(id => { $(id).disabled = !player.exact; });
        $('hear-row').classList.toggle('hidden', a === null);
        $('hear-join').classList.toggle('hidden', !both());
        ['a', 'join'].forEach(which => {
            $('hear-' + which).classList.toggle('on', hearing === which);
            $('hear-' + which).setAttribute('aria-pressed', hearing === which ? 'true' : 'false');
            $('hear-' + which).disabled = blocked;
        });
        renderLoops();
        $('clear').classList.toggle('hidden', a === null && b === null);
        $('undo').classList.toggle('hidden', !past.length);
        $('clear-row').classList.toggle('hidden', a === null && b === null && !past.length);
        renderPosition();
    }

    function renderPosition() {
        const t = player.currentTime || 0;
        $('pos').textContent = formatTime(t);
        wave.set({ outline: player.outline, duration: player.duration || 0, a, b, loop, position: t });
    }

    function animate() {
        if (!player.paused) {
            renderPosition();
        }
        requestAnimationFrame(animate);
    }

    async function loadTrack() {
        tracks = (await ask('/api/backingtracks')).backingtracks || [];
        const chosen = tracks.find(t => t.is_selected);
        if (!chosen) {
            player.unload();
            progress.show(null);
            track = null;
            $('practice').classList.add('hidden');
            window.JCNames.showLinked($('track-name'), tr('Choose a backing track'));
            openChooser(true);
            render();
            return;
        }
        if (!track) {
            choosing = false; // chosen from another device
        }
        renderChooser();
        track = chosen;
        const set = chosen.settings;
        const passage = set.loop.end > set.loop.start;
        const shown = { a, b, loop };
        const kept = set.loops || [];
        const newLoops = JSON.stringify(kept) !== JSON.stringify(loops);
        setMarkers(passage ? set.loop.start : null, passage ? set.loop.end : null);
        loop = set.loop.enabled;
        if (player.url !== chosen.stream_url || newLoops || ['a', 'b', 'loop'].some(k => shown[k] !== { a, b, loop }[k])) {
            past = []; // another track, or changed from another device
            lastStep = null;
            naming = null;
            loops = kept;
            loopsChanged = false;
            const onScreen = loops.find(l => l.start === a && l.end === b && l.speed === set.speed) ||
                loops.find(l => l.start === a && l.end === b);
            current = onScreen ? onScreen.name : null;
        }
        $('speed').value = set.speed;
        songSpeed = set.song_speed || 0;
        transpose = set.transpose || 0;
        $('tune').value = set.tune || 0;
        $('volume').value = String(set.volume || 100);
        window.JCNames.showLinked($('track-name'), window.JCNames.song(chosen.name.replace(/\.[^.]+$/, '')), set.link);
        $('practice').classList.remove('hidden');
        const other = player.url !== chosen.stream_url;
        if (other) {
            stopHearing();
        }
        player.load(chosen.stream_url, settings());
        if (other) {
            player.currentTime = player.startPoint();
        }
        render();
        try {
            await player.prepare();
        } catch (e) {
            say(tr('No picture of this track: {why}', { why: e.message }));
        }
        render();
    }

    // Changed from another device: this page follows, at rest only.
    async function refresh() {
        if (document.hidden || !player.paused || saving || wave.dragging ||
            [$('track-search'), $('a-time'), $('b-time'), $('loop-name'), $('loop-choice'), $('speed')].includes(document.activeElement)) {
            return;
        }
        try {
            await loadTrack();
        } catch (e) {
            // Keep what is shown.
        }
    }

    function bind() {
        $('play').addEventListener('click', togglePlay);
        $('track-change').addEventListener('click', () => {
            $('track-change').blur(); // the keys act again
            openChooser(!choosing);
        });
        $('track-search').addEventListener('input', renderChooser);
        $('track-search').addEventListener('keydown', e => {
            if (e.key === 'Escape') {
                $('track-search').blur();
                openChooser(!track); // nothing else to show without a track
            }
        });
        $('track-list').addEventListener('click', e => {
            const row = e.target.closest('[data-select]');
            if (row) {
                chooseTrack(row.dataset.select);
            }
        });
        $('loop').addEventListener('click', toggleLoop);
        $('clear').addEventListener('click', clear);
        $('undo').addEventListener('click', undo);
        ['a', 'b'].forEach(which => {
            $(which + '-here').addEventListener('click', () => setMarker(which, player.currentTime));
            $(which + '-minus').addEventListener('click', e => step(which, { dir: '-', shiftKey: e.shiftKey, altKey: e.altKey }));
            $(which + '-plus').addEventListener('click', e => step(which, { dir: '+', shiftKey: e.shiftKey, altKey: e.altKey }));
            const field = $(which + '-time');
            field.addEventListener('change', () => {
                const t = parseTime(field.value);
                field.blur();
                if (t === null) {
                    say(tr('A time looks like 1:02.500'));
                    render();
                } else {
                    setMarker(which, t);
                }
            });
        });
        // One help text at a time; a click elsewhere closes it.
        document.addEventListener('click', e => {
            const help = e.target.closest('[data-help]');
            if (!help && e.target.closest('.popover')) {
                return;
            }
            const text = help && $(help.dataset.help);
            document.querySelectorAll('.popover').forEach(p => p.classList.toggle('hidden', p !== text || !p.classList.contains('hidden')));
            if (help) {
                help.blur(); // the keys act again
            }
        });
        $('hear-a').addEventListener('click', () => hear('a'));
        $('loop-choice').addEventListener('change', () => chooseLoop($('loop-choice').value));
        $('loop-rename').addEventListener('click', () => openNaming('rename'));
        $('loop-delete').addEventListener('click', deleteLoop);
        const links = { 'loop-save': () => openNaming('new'), 'loop-update': updateLoop, 'loop-cancel': closeNaming };
        Object.keys(links).forEach(id => $(id).addEventListener('click', links[id]));
        $('loop-ok').addEventListener('click', confirmName);
        $('loop-name').addEventListener('keydown', e => {
            if (e.key === 'Enter') {
                e.preventDefault();
                confirmName();
            } else if (e.key === 'Escape') {
                closeNaming();
            }
        });
        $('hear-join').addEventListener('click', () => hear('join'));
        $('hear-seconds').addEventListener('change', setHearSeconds);
        $('speed').addEventListener('change', () => {
            $('speed').blur(); // the keys act again
            apply();
        });
        $('speed-save').addEventListener('click', () => {
            $('speed-save').blur();
            songSpeed = speed();
            apply();
        });
        ['tune', 'volume'].forEach(id => {
            $(id).addEventListener('input', () => {
                player.setSettings(settings());
                render();
            });
            $(id).addEventListener('change', apply);
        });
        $('tune-value').addEventListener('click', () => {
            $('tune').value = 0;
            apply();
        });
        $('transpose-minus').addEventListener('click', () => setTranspose(transpose - 1));
        $('transpose-plus').addEventListener('click', () => setTranspose(transpose + 1));
        $('transpose-value').addEventListener('click', () => setTranspose(0));
        ['in', 'out', 'loop', 'all'].forEach(what => $('zoom-' + what).addEventListener('click', () => wave.zoom(what)));
        ['play', 'pause', 'ended', 'loadedmetadata', 'fallback', 'seeked'].forEach(name => player.addEventListener(name, render));

        const keys = {
            ' ': togglePlay,
            a: () => setMarker('a', player.currentTime),
            b: () => setMarker('b', player.currentTime),
            l: toggleLoop,
        };
        const typing = el => el && ((el.tagName === 'INPUT' && el.type !== 'range') || el.tagName === 'SELECT');
        document.addEventListener('keydown', e => {
            if (track && !typing(e.target) && (e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z') {
                e.preventDefault();
                undo();
                return;
            }
            if (!track || typing(e.target) || e.ctrlKey || e.metaKey || e.altKey) {
                return;
            }
            const act = keys[e.key.toLowerCase()];
            if (act) {
                e.preventDefault();
                if (!e.repeat) {
                    act();
                }
            }
        });
        // Space on a button that has the focus would press it as well.
        document.addEventListener('keyup', e => {
            if (e.key === ' ' && !typing(e.target)) {
                e.preventDefault();
            }
        });
        document.addEventListener('visibilitychange', refresh);
    }

    async function init() {
        loadHearSeconds();
        bind();
        pollStatus();
        requestAnimationFrame(animate);
        try {
            await loadTrack();
        } catch (e) {
            window.JCNames.showLinked($('track-name'), tr('Could not load the backing track: {why}', { why: e.message }));
        }
    }

    init();
})();
