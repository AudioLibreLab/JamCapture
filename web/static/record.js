// JamCapture Record page: one screen for a jam. Polls /status, drives the
// REC button (STANDBY -> READY -> RECORDING -> STANDBY), shows one signal
// light per track and starts the selected backing track with REC.
(function () {
    'use strict';

    const tr = window.JCText;

    const BACKING_ON_KEY = 'jamcapture-backing-on';
    const STATUS_POLL_MS = 500;
    const BACKING_APPS_POLL_MS = 2000;
    const BACKING_COUNTDOWN_MS = 2000;
    const NOTE_MS = 6000;

    const $ = id => document.getElementById(id);
    const player = window.JCPlayer($('player'));
    const progress = window.JCProgress(player);

    let status = 'STANDBY';
    let mixes = null;           // made since JamCapture started: one more, a new take to list
    const NO_SOUND_MS = 15000; // time to pick up the guitar
    let heard = false;         // an instrument, since REC
    let session = null;
    let channelNames = [];
    let suggestedSong = '';
    let songEdited = false;     // the musician typed a name: keep it
    let profileCount = 0;       // one: nothing to choose, no card
    let busy = false;           // a REC/STOP request is in flight
    let recordingSince = null;  // when this page saw RECORDING start
    let sourceNames = {};       // backing app id -> display name
    let backingTracks = [];
    let selectedTrack = null;
    let volumeMoving = null;    // the volume being set, not saved yet: { name, volume }
    let volumeToSave = null;    // the same, once released
    let backingBusy = false;    // a change of the backing tracks is in flight
    let recordings = [];        // every song and take, for the icons of the latest ones
    let noteTimer = null;
    let lastError = '';
    let durationProbes = [];  // metadata loads of the latest takes
    let sourceStatus = {};      // channel -> available/unavailable (GET /sources)
    let backingPlaying = false; // an enabled backing app plays now
    let backingName = 'backingtrack';

    // ===== small helpers =====

    // Escapes text for HTML content and quoted attributes alike.
    function escapeHtml(text) {
        const map = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
        return (text == null ? '' : String(text)).replace(/[&<>"']/g, c => map[c]);
    }

    function loadFlag(key, fallback) {
        try {
            const value = localStorage.getItem(key);
            return value === null ? fallback : value === 'true';
        } catch (e) {
            return fallback;
        }
    }

    function saveFlag(key, value) {
        try {
            localStorage.setItem(key, value ? 'true' : 'false');
        } catch (e) {
            // Private browsing: the choice lasts for this page only.
        }
    }

    function setSwitch(el, on) {
        el.classList.toggle('on', on);
        el.setAttribute('aria-checked', on ? 'true' : 'false');
    }

    function isOn(el) {
        return el.classList.contains('on');
    }

    function formatTime(seconds) {
        seconds = Math.max(0, Math.floor(seconds));
        const h = Math.floor(seconds / 3600);
        const m = Math.floor((seconds % 3600) / 60);
        const s = String(seconds % 60).padStart(2, '0');
        return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
    }

    const GET_TIMEOUT_MS = 3000;

    // A request that never answers (laptop back from sleep, phone changing
    // Wi-Fi) is given up after 3 s, so polling goes on.
    async function getJSON(url) {
        const abort = new AbortController();
        const timer = setTimeout(() => abort.abort(), GET_TIMEOUT_MS);
        try {
            const response = await fetch(url, { cache: 'no-store', signal: abort.signal });
            return await response.json();
        } finally {
            clearTimeout(timer);
        }
    }

    // The browser's own words for "nobody answers" mean nothing to a musician.
    async function send(url, options) {
        try {
            return await fetch(url, options);
        } catch (e) {
            throw new Error(tr('JamCapture does not answer'));
        }
    }

    async function postForm(url, fields) {
        const response = await send(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: new URLSearchParams(fields || {}),
        });
        return response.json();
    }

    function showError(message) {
        lastError = message || '';
        render();
    }

    // Under the latest takes: what a click on an icon did.
    function showNote(text) {
        const note = $('note');
        note.textContent = text;
        note.classList.remove('hidden');
        clearTimeout(noteTimer);
        noteTimer = setTimeout(() => note.classList.add('hidden'), Math.max(NOTE_MS, text.length * 70)); // time to read a long one
    }

    async function postJSON(url, body) {
        const response = await send(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        const data = await response.json();
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Request failed'));
        }
        return data;
    }

    function withoutExt(file) {
        return file.replace(/\.[^.]+$/, '');
    }

    const names = window.JCNames;
    const loopList = window.JCLoops;

    // The server dates every take (Jam -> Jam_20261209_195837) to keep
    // files apart; the song field shows it without the date.
    function songLabel(name) {
        return (name || '').replace(/_\d{8}_\d{6}$/, '');
    }

    const NOT_IN_A_NAME = /[^\p{L}\p{M}\p{Nd} _'’-]/gu;

    // Same rule as the server: letters and digits of any language, space, - _ and ', 100 at most.
    function songNameError(name) {
        if (!name) {
            return tr('Enter a song name');
        }
        if (name.length > 100) {
            return tr('Song name must be 100 characters or less');
        }
        const bad = name.match(NOT_IN_A_NAME);
        return bad ? tr('Invalid character {c} in the song name', { c: `'${bad[0]}'` }) : null;
    }

    // ===== status =====

    // JamCapture no longer answers: since when (0: it answers).
    // A short silence is only a busy computer.
    const GONE_MS = 2000;
    let silentSince = 0;
    const gone = () => silentSince > 0 && Date.now() - silentSince >= GONE_MS;

    let statusInFlight = false; // a slow answer must not pile up requests
    let statusAgain = false;    // asked while in flight: poll again after it

    async function pollStatus() {
        if (statusInFlight) {
            statusAgain = true;
            return;
        }
        statusInFlight = true;
        try {
            const data = await getJSON('/status');
            silentSince = 0;
            if (lastError === tr('JamCapture does not answer')) {
                lastError = '';
            }
            const previous = status;
            status = data.status || 'STANDBY';
            session = data.session || null;
            suggestedSong = data.suggested_song || '';
            if (session && session.channel_names) {
                // "guitar:[jcui_guitar:monitor_FL]": the track name is before the sources
                channelNames = session.channel_names.map(n => n.replace(/:\[.*\]$/, ''));
            } else if (data.resolved_config && data.resolved_config.channels) {
                channelNames = data.resolved_config.channels.map(c => c.name);
            }
            const backing = data.resolved_config && (data.resolved_config.channels || []).find(c => c.role === 'backing');
            if (backing) {
                backingName = backing.name;
            }
            if (status === 'RECORDING' && previous !== 'RECORDING') {
                // start_time is when READY began; on a fresh page it is the best we have
                recordingSince = previous === 'READY' || !session ? Date.now() : Date.parse(session.start_time);
            }
            if (status !== 'RECORDING') {
                recordingSince = null;
                heard = false;
            } else if (instrumentSignals().some(Boolean)) {
                heard = true;
            }
            if (status === 'ERROR') {
                lastError = tr.message(data.message) || tr('Recording error');
            } else if (previous === 'ERROR') {
                lastError = ''; // a new session: that failure is over
            } else if (previous === 'STANDBY' && status !== 'STANDBY' && !busy && !backingRun) {
                lastError = ''; // started from another page
            }
            // The mix comes after the end of the take, which another page, the
            // tray or a failure may have ended.
            const mixed = mixes !== null && mixes !== data.mixes;
            mixes = data.mixes;
            if (mixed || (previous === 'RECORDING' && status !== 'RECORDING')) {
                loadLatest();
            }
            if (status === 'STANDBY' && previous !== 'STANDBY') {
                loadProfile();
            }
            armBackingRun(status);
            render();
        } catch (e) {
            // Server restarting: keep the last state, try again next tick.
            silentSince = silentSince || Date.now();
            render();
        } finally {
            statusInFlight = false;
        }
        if (statusAgain) {
            // The answer just applied may predate REC/STOP: ask once more.
            statusAgain = false;
            await pollStatus();
        }
    }

    // Of each instrument, whether sound comes in; empty when it is not known.
    function instrumentSignals() {
        const signal = (session && session.signal) || {};
        return Object.keys(signal).filter(name => name !== backingName).map(name => signal[name]);
    }

    // What is wrong with the sound of this take, or ''. One silent input is
    // normal, it may not be used; all of them since REC is not.
    function takeWarning() {
        if (status !== 'RECORDING' || !session) {
            return '';
        }
        const lost = session.not_connected || [];
        if (lost.length) {
            return tr('{names}: not connected, not recorded. Check the cable or the app.', { names: names.inputs(lost).join(', ') });
        }
        return !heard && instrumentSignals().length && Date.now() - recordingSince > NO_SOUND_MS
            ? tr('No sound yet from your instruments: check the cable and the volume.') : '';
    }

    function stateText() {
        if (gone()) {
            return tr('JamCapture does not answer');
        }
        switch (status) {
        case 'READY': {
            const waiting = session && session.waiting_for;
            return waiting && waiting.length ? tr('Not recording yet') : tr('Starting…');
        }
        case 'RECORDING':
            return tr('Recording');
        case 'ERROR':
            return tr('Not recording');
        default:
            return tr('Ready to record');
        }
    }

    function render() {
        const active = status === 'READY' || status === 'RECORDING';
        const card = $('card');
        const lost = gone();
        card.classList.toggle('ready', status === 'READY' && !lost);
        card.classList.toggle('rec', status === 'RECORDING' && !lost);
        card.classList.toggle('error', lost || status === 'ERROR' || (!active && !!lastError));
        $('state').textContent = stateText();
        $('rec').setAttribute('aria-label', active ? tr('Stop') : tr('Record'));
        $('rec').disabled = busy;

        if (!lost) { // else, the time of the last answer
            $('timer').textContent = formatTime(recordingSince ? (Date.now() - recordingSince) / 1000 : 0);
        }

        const detail = $('detail');
        detail.textContent = lost ? (active ? tr('Start it again, unless it comes back by itself. What was recorded is kept.')
                : tr('Start it again, unless it comes back by itself.'))
            : [lastError, takeWarning()].filter(Boolean).join(' · ');
        detail.classList.toggle('hidden', !detail.textContent);

        // Something is missing: the musician decides. Plugged in, it starts by itself.
        const missing = (status === 'READY' && session && session.waiting_for) || [];
        $('ask').classList.toggle('hidden', !missing.length);
        if (missing.length) {
            $('ask-text').textContent = tr('{names}: not connected.', { names: names.inputs(missing).join(', ') });
            $('ask-record').textContent = missing.length === 1 ? tr('Record without it') : tr('Record without them');
        }
        $('ask-record').disabled = $('ask-cancel').disabled = busy;

        renderLights();

        const song = $('song');
        song.disabled = active;
        if (active && session && session.song_name) {
            song.value = songLabel(session.song_name);
        } else if (!active && !songEdited && document.activeElement !== song && suggestedSong) {
            song.value = songLabel(suggestedSong);
        }

        // Nothing to change mid-take: profile, backing choice and latest takes go away,
        // the backing apps playing take their place.
        $('profile-group').classList.toggle('hidden', active || profileCount < 2);
        $('backing-group').classList.toggle('hidden', active);
        $('latest-group').classList.toggle('hidden', active);
        $('apps-group').classList.toggle('hidden', status !== 'RECORDING');
        $('backing-now').classList.toggle('hidden', status === 'RECORDING');
        if (status === 'RECORDING') {
            const apps = (session && session.backing_apps) || [];
            $('apps-playing').textContent = apps.length ? apps.map(id => sourceNames[id] || id).join(', ') : tr('none');
        }
        $('backing-switch').disabled = active;
        renderTakes();
    }

    // Light of each track: 'missing' (grey: input not found), 'found' (blue:
    // input there) or 'sound' (green: sound coming in). Sound is measured by
    // the recording, so green only shows while recording. The backing track
    // is found when a backing app plays (linked to the take while recording).
    function lightStates(ctx) {
        const out = {};
        const signal = (ctx.status === 'RECORDING' && ctx.signal) || {};
        const waiting = (ctx.status === 'READY' && ctx.waitingFor) || [];
        ctx.names.forEach(name => {
            let found;
            if (name === ctx.backingName) {
                found = ctx.status === 'RECORDING' ? (ctx.backingApps || []).length > 0 : !!ctx.backingPlaying;
            } else if (ctx.status === 'RECORDING') {
                found = !(ctx.notConnected || []).includes(name); // the sources are not looked for again
            } else {
                found = (ctx.sources || {})[name] === 'available' && !waiting.includes(name);
            }
            out[name] = signal[name] === true ? 'sound' : (found ? 'found' : 'missing');
        });
        return out;
    }

    function renderLights() {
        const states = lightStates({
            status, names: channelNames, backingName, sources: sourceStatus, backingPlaying,
            waitingFor: session && session.waiting_for, notConnected: session && session.not_connected, backingApps: session && session.backing_apps,
            signal: session && session.signal,
        });
        const lights = $('lights');
        const key = channelNames.join('\n');
        if (lights.dataset.key !== key) {
            lights.dataset.key = key;
            const labels = names.inputs(channelNames);
            lights.innerHTML = channelNames.map((name, i) =>
                `<span class="light" data-name="${escapeHtml(name)}" title="${escapeHtml(name)}">${escapeHtml(labels[i])}</span>`).join('') +
                (channelNames.length ? '<button type="button" class="help" data-help="help-lights" aria-label="' + tr('Help') + '">?</button>' : '');
        }
        lights.querySelectorAll('.light').forEach(el => {
            el.classList.toggle('on', states[el.dataset.name] === 'sound');
            el.classList.toggle('found', states[el.dataset.name] === 'found');
        });
    }

    function tickTimer() {
        if (recordingSince && !gone()) {
            $('timer').textContent = formatTime((Date.now() - recordingSince) / 1000);
        }
    }

    // ===== REC / STOP =====

    async function recOrStop() {
        if (busy) {
            return;
        }
        busy = true;
        render();
        try {
            if (status === 'RECORDING') {
                await stopRecording();
            } else if (status === 'READY') {
                const data = await postForm('/cancel');
                if (!data.success) {
                    throw new Error(tr.message(data.error) || tr('Could not cancel'));
                }
                endBackingRun();
            } else {
                await startReady();
            }
        } catch (e) {
            endBackingRun();
            showError(e.message);
        } finally {
            busy = false;
            await pollStatus();
        }
    }

    async function recordAnyway() {
        if (busy) {
            return;
        }
        busy = true;
        render();
        try {
            const data = await postForm('/record-anyway');
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Could not start'));
            }
        } catch (e) {
            showError(e.message);
        } finally {
            busy = false;
            await pollStatus();
        }
    }

    // Saves the typed name, suggested again after STOP and after a restart.
    // Emptied, the field goes back to the default name.
    async function saveSongName() {
        const name = $('song').value.trim();
        if (name && songNameError(name)) {
            return; // REC tells what is wrong
        }
        const data = await postForm('/api/song-name', { name });
        if (data.song_name) {
            suggestedSong = data.song_name;
        }
        if (!name && !$('song').value.trim()) {
            songEdited = false;
        }
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Could not save the song name'));
        }
    }

    async function startReady() {
        lastError = '';
        const song = $('song');
        // With a backing track run, a name the musician did not type is the track's.
        const run = beginBackingRun();
        if (run && !songEdited && run.songName) {
            song.value = run.songName;
        }
        const name = song.value.trim();
        const error = songNameError(name);
        if (error) {
            song.focus();
            throw new Error(error);
        }
        const lock = await postForm('/config/lock');
        if (!lock.success) {
            throw new Error(tr.message(lock.error) || tr('Could not lock the profile'));
        }
        const autoTakes = isOn($('auto-takes'));
        const data = await postForm('/ready', {
            song: name,
            dated: 'true',
            auto_takes: autoTakes ? 'true' : 'false',
            keep_full: autoTakes && isOn($('keep-full')) ? 'true' : 'false',
            // One recording; the auto takes setting stays as it is.
            single: playsBacking() ? 'true' : 'false',
        });
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Could not start'));
        }
        // The server renames the take when the name is already on disk.
        if (data.song) {
            song.value = songLabel(data.song);
        }
        songEdited = false;
    }

    async function stopRecording() {
        const data = await postForm('/stop');
        endBackingRun();
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Could not stop'));
        }
        // The status turns STANDBY before the mix is written; /stop answers
        // after it, so this is when the new takes can be listed.
        loadLatest();
        const problems = [data.takes_error, data.mix_error].filter(Boolean).map(tr.message);
        if (problems.length) {
            showError(problems.join(' · '));
        }
    }

    // ===== backing track run =====
    //
    // The browser's stream is only linked to the backing track while it
    // plays. So REC plays the track muted to bring the stream up, then, once
    // recording has started and the stream is linked, gives the musician 2
    // seconds and restarts the track, or its passage, from the top at full volume.
    let backingRun = null;

    // Starts a run when the switch is on and a track is selected; returns it.
    function beginBackingRun() {
        if (!playsBacking()) {
            return null;
        }
        const songName = selectedTrack.name
            .replace(/\.[^.]+$/, '')
            .replace(NOT_IN_A_NAME, '_')
            .slice(0, 100);
        loadTrack(selectedTrack.stream_url);
        backingRun = { volume: player.volume, timer: null, active: false, armed: false, songName };
        player.volume = 0;
        player.currentTime = player.startPoint();
        // Called from the click or key handler, so autoplay is allowed.
        player.play().catch(e => showError(tr('Could not start the backing track: {why}', { why: e.message })));
        return backingRun;
    }

    function armBackingRun(current) {
        if (!backingRun) {
            return;
        }
        if (current === 'READY' || current === 'RECORDING') {
            backingRun.active = true;
        }
        if (current === 'RECORDING' && !backingRun.armed) {
            backingRun.armed = true;
            backingRun.timer = setTimeout(() => {
                if (!backingRun) {
                    return;
                }
                player.currentTime = player.startPoint();
                player.volume = backingRun.volume;
                // The track may have ended or been paused while waiting in READY.
                player.play().catch(e => showError(tr('Could not play the backing track: {why}', { why: e.message })));
                renderPlayButtons();
            }, BACKING_COUNTDOWN_MS);
        } else if (backingRun.active && (current === 'STANDBY' || current === 'ERROR')) {
            // Stopped, cancelled or timed out. A poll landing between the
            // click and READY also reports STANDBY, hence the active guard.
            endBackingRun();
        }
    }

    function endBackingRun() {
        if (!backingRun) {
            return;
        }
        clearTimeout(backingRun.timer);
        player.pause();
        player.volume = backingRun.volume;
        backingRun = null;
        renderPlayButtons();
    }

    // ===== inline player =====

    // The current backing track plays with its loop and speed (Practice
    // page), from the start of its passage; a take plays as it was recorded.
    function loadTrack(url) {
        const settings = selectedTrack && url === selectedTrack.stream_url ? selectedTrack.settings : null;
        const other = player.url !== url;
        player.load(url, settings);
        if (other && settings) {
            player.currentTime = player.startPoint();
        }
    }

    // Does REC play a backing track? It is one recording then: auto takes is
    // for the music of another app.
    function playsBacking() {
        return isOn($('backing-switch')) && !!selectedTrack;
    }

    // The key REC plays in, when it is not the one of the file.
    function pitchText(settings) {
        const pitch = window.JCFormatPitch(settings);
        return !pitch ? '' : player.exact ? pitch : tr('original key here');
    }

    function togglePlay(url) {
        if (player.url === url && !player.paused) {
            player.pause();
        } else {
            loadTrack(url);
            player.play().catch(e => showError(tr('Could not play: {why}', { why: e.message })));
        }
    }

    // Stops the player if it plays one of these addresses.
    function stopIfPlaying(urls) {
        if (urls.includes(player.url)) {
            player.unload();
        }
    }

    function renderPlayButtons() {
        let row = null;
        document.querySelectorAll('[data-file]').forEach(btn => {
            const current = btn.dataset.url === player.url;
            if (current) {
                row = btn.closest('.row');
            }
            const playing = current && !player.paused;
            btn.textContent = playing ? '❚❚' : '▶';
            btn.setAttribute('aria-label', playing ? tr('Pause') : tr('Play'));
        });
        progress.show(row);
    }

    // ===== backing track section =====

    // The backing tracks, or an error: a list that cannot be read is not empty.
    async function fetchBackingTracks() {
        const data = await getJSON('/api/backingtracks');
        if (data.success === false) {
            throw new Error(tr.message(data.error) || tr('Could not list the backing tracks'));
        }
        return data.backingtracks || [];
    }

    async function loadBackingTracks() {
        applyBackingTracks(await fetchBackingTracks());
    }

    function applyBackingTracks(tracks) {
        backingTracks = tracks;
        const chosen = backingTracks.find(bt => bt.is_selected);
        selectedTrack = chosen ? Object.assign({}, chosen, { settings: loopList.played(chosen.settings) }) : null;
        renderBacking();
        if (!renaming) { // drawing the list again would close the field
            renderLatest();
        }
    }

    // Changed from another device or tab: this page follows, at rest only.
    async function refreshBackingTracks() {
        const atRest = () => status !== 'READY' && status !== 'RECORDING' && !busy && !backingBusy;
        if (!atRest()) {
            return;
        }
        try {
            const tracks = await fetchBackingTracks();
            if (atRest() && JSON.stringify(tracks) !== JSON.stringify(backingTracks)) {
                applyBackingTracks(tracks);
            }
        } catch (e) {
            // Keep the last known list.
        }
    }

    function renderBacking() {
        const on = isOn($('backing-switch'));
        $('backing-chooser').classList.toggle('hidden', !on);
        if (!on) {
            openBackingList(false);
        }
        const play = $('backing-play');
        names.showLinked($('backing-name'), selectedTrack ? names.song(withoutExt(selectedTrack.name)) : tr('Choose a track, or play music in another app'),
            selectedTrack && selectedTrack.settings.link);
        renderBackingNow();
        renderBrowser();
        play.classList.toggle('hidden', !selectedTrack);
        ['backing-loop-row', 'backing-options'].forEach(id => $(id).classList.toggle('hidden', !on || !selectedTrack));
        $('backing-plays').classList.toggle('hidden', !on || !selectedTrack || !selectedTrack.settings.loop.enabled);
        if (selectedTrack) {
            setSwitch($('backing-loop'), selectedTrack.settings.loop.enabled);
            loopList.fill($('backing-plays'), loopList.list(selectedTrack.name, selectedTrack.settings));
            loopList.fill($('backing-speed'), loopList.speeds(selectedTrack.settings));
            renderVolume();
            const kept = loopList.savedSpeed(selectedTrack.settings);
            $('backing-speed-save').classList.toggle('hidden', kept === null || kept === selectedTrack.settings.speed);
            $('backing-pitch').textContent = pitchText(selectedTrack.settings);
            if (player.url === selectedTrack.stream_url) {
                player.load(player.url, selectedTrack.settings); // changed on the Practice page
            }
            play.dataset.file = selectedTrack.name;
            play.dataset.url = selectedTrack.stream_url;
        }
        renderTakes();
        renderBackingList();
        renderPlayButtons();
    }

    // Changes the loop or the speed of the current track. Starts from what is
    // saved: it may have changed on another device.
    async function changePlayed(change, name = selectedTrack.name) {
        const track = (await fetchBackingTracks()).find(bt => bt.name === name);
        if (!track) {
            throw new Error(tr('{name} is no longer there', { name: withoutExt(name) }));
        }
        await postJSON('/api/backingtracks/settings', Object.assign({ name }, track.settings, change(track.settings)));
        await loadBackingTracks();
    }

    // ----- the volume of the track -----

    function renderVolume() {
        const mine = volumeMoving && volumeMoving.name === selectedTrack.name ? volumeMoving : null;
        if (mine) { // a refresh must not move it back under the hand
            selectedTrack.settings = Object.assign({}, selectedTrack.settings, { volume: mine.volume });
        }
        const volume = selectedTrack.settings.volume || 100;
        $('backing-volume').value = String(volume);
        $('backing-volume-value').textContent = `${volume} %`;
    }

    // Heard while it moves, saved once released.
    function moveVolume() {
        volumeMoving = { name: selectedTrack.name, volume: Number($('backing-volume').value) };
        renderVolume();
        if (player.url === selectedTrack.stream_url) {
            player.setSettings(selectedTrack.settings);
        }
    }

    // The last value counts: the arrow keys are faster than the server.
    function saveVolume() {
        if (backingBusy || !volumeToSave) {
            return; // change() comes back here
        }
        const { name, volume } = volumeToSave;
        volumeToSave = null;
        change(async () => {
            try {
                await changePlayed(() => ({ volume }), name);
            } finally {
                if (volumeMoving && volumeMoving.name === name && volumeMoving.volume === volume) {
                    volumeMoving = null;
                }
            }
        });
    }

    // Loop repeats a loop or the whole song; off, the whole song plays once.
    const toggleLoop = () => {
        const name = selectedTrack.name;
        const turn = isOn($('backing-loop')) ? loopList.off : loopList.on;
        return changePlayed(settings => turn(name, settings), name);
    };

    // Until it is saved.
    const changeSpeed = speed => changePlayed(settings => ({ loop: loopList.played(settings).loop, speed }));

    // Gives the speed of now to the loop that is played, or to the whole song.
    const saveSpeed = () => changePlayed(saved => {
        const settings = loopList.played(saved);
        const loop = loopList.playedLoop(settings);
        return loop ? { loops: settings.loops.map(l => (l.name === loop.name ? Object.assign({}, l, { speed: settings.speed }) : l)) }
            : { song_speed: settings.speed };
    });

    // The whole song, a saved loop, or the passage set on the Practice page.
    async function chooseLoop(value) {
        const name = selectedTrack.name;
        try {
            await changePlayed(settings => {
                loopList.keep(name, settings); // not lost by the choice
                const chosen = loopList.settingsOf(name, settings, value);
                if (!chosen) {
                    throw new Error(tr('This loop is no longer there'));
                }
                return chosen;
            });
            if (player.url === selectedTrack.stream_url && !player.paused) {
                player.currentTime = player.startPoint();
            }
        } catch (e) {
            await loadBackingTracks(); // the list shows what is really played
            throw e;
        }
    }

    // ----- the list opened by "change" -----

    let backingListOpen = false;

    function openBackingList(open) {
        if (open && !backingListOpen) {
            $('backing-search').value = '';
        }
        if (open !== backingListOpen) {
            showLinkError('');
        }
        backingListOpen = open;
        renderBackingList();
        // With a finger, the keyboard would hide the list.
        if (open && backingTracks.length >= names.TRACK_SEARCH_FROM && window.matchMedia('(pointer: fine)').matches) {
            $('backing-search').focus();
        }
    }

    // The tracks that match the search: the current one, then the most recent.
    const trackRows = () => names.trackRows(backingTracks, $('backing-search').value,
        tr('No backing track yet: press the record icon of a take, here or in Recordings, or add a file or a link'));

    function renderBackingList() {
        $('backing-list').classList.toggle('hidden', !backingListOpen);
        $('backing-search').classList.toggle('hidden', !backingListOpen || backingTracks.length < names.TRACK_SEARCH_FROM);
        renderFile();
        renderLink();
        $('backing-list').innerHTML = trackRows().html;
    }

    async function selectBackingTrack(name) {
        try {
            await postJSON('/api/backingtracks/select', { name });
            openBackingList(false);
            await loadBackingTracks();
        } catch (e) {
            showError(e.message);
        }
    }

    // ----- a track from a file of this device -----

    let fileBusy = false;

    // Also with the list closed when there is no track: the first thing to do.
    function renderFile() {
        $('backing-file').classList.toggle('hidden', !isOn($('backing-switch')) || (!backingListOpen && backingTracks.length > 0));
        $('file-choose').disabled = fileBusy;
        $('file-choose').textContent = fileBusy ? tr('Adding…') : tr('Choose a file');
    }

    async function addFile() {
        const input = $('file-input');
        const file = input.files[0];
        if (!file || fileBusy) {
            return;
        }
        fileBusy = true;
        showLinkError('');
        renderFile();
        try {
            const response = await send('/api/backingtracks/file?name=' + encodeURIComponent(file.name), { method: 'POST', body: file });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr('Could not add the track: {why}', { why: tr.message(data.error) || tr('Request failed') }));
            }
            await trackAdded(data.file, true);
        } catch (e) {
            showLinkError(e.message);
        } finally {
            input.value = ''; // the same file can be chosen again
            fileBusy = false;
            renderFile();
        }
    }

    // ----- a track from a link -----

    const LINK_POLL_MS = 1000;
    let linkRunning = false;
    let linkMine = false; // asked by this page: it takes the track once there

    function renderLink() {
        $('backing-link').classList.toggle('hidden', !backingListOpen || linkRunning);
        $('link-running').classList.toggle('hidden', !linkRunning || !isOn($('backing-switch')));
    }

    // Beside the link, not in the recording card: REC is fine.
    function showLinkError(message) {
        $('link-error').textContent = message;
        $('link-error').classList.toggle('hidden', !message);
    }

    async function addLink() {
        const url = $('link-url').value.trim();
        if (linkRunning) {
            return;
        }
        if (!url) {
            $('link-url').focus();
            return;
        }
        linkRunning = true;
        linkMine = true;
        showLinkError('');
        $('link-text').textContent = tr('Downloading…');
        renderLink();
        try {
            await postJSON('/api/backingtracks/link', { url });
            showError('');
            setTimeout(followLink, LINK_POLL_MS);
        } catch (e) {
            linkRunning = false;
            renderLink();
            showLinkError(e.message);
        }
    }

    // Follows the download until its end.
    async function followLink() {
        let link;
        try {
            link = await getJSON('/api/backingtracks/link');
        } catch (e) {
            setTimeout(followLink, LINK_POLL_MS); // the server will answer again
            return;
        }
        if (link.running) {
            $('link-text').textContent = link.percent >= 100 ? tr('Preparing the track…') : `${tr('Downloading…')} ${link.percent} %`;
            setTimeout(followLink, LINK_POLL_MS);
            return;
        }
        linkRunning = false;
        renderLink();
        try {
            if (link.error) {
                throw new Error(tr('Could not add the track: {why}', { why: tr.message(link.error) }));
            }
            if (link.file) {
                $('link-url').value = '';
                await trackAdded(link.file, linkMine);
            }
        } catch (e) {
            showLinkError(e.message);
        }
    }

    // mine: asked by this page, which then plays it.
    async function trackAdded(file, mine) {
        const atRest = status !== 'READY' && status !== 'RECORDING' && !busy;
        if (mine && atRest) {
            await postJSON('/api/backingtracks/select', { name: file });
            openBackingList(false);
        }
        await loadBackingTracks();
        showNote(mine && atRest ? currentText() : tr('{name} added to the backing tracks', { name: withoutExt(file) }));
    }

    async function cancelLink() {
        try {
            await fetch('/api/backingtracks/link', { method: 'DELETE' });
        } catch (e) {
            showError(e.message);
        }
    }

    // A download started before this page was loaded.
    async function resumeLink() {
        try {
            const link = await getJSON('/api/backingtracks/link');
            if (link.running && !linkRunning) {
                linkRunning = true;
                renderLink();
                followLink();
            }
        } catch (e) {
            // Nothing to follow.
        }
    }

    // ----- the icons of the latest takes -----

    // Runs one change at a time: a second click while the first one is on its
    // way does nothing.
    async function change(action) {
        if (backingBusy) {
            return;
        }
        backingBusy = true;
        try {
            await action();
            showError('');
        } catch (e) {
            showError(e.message);
        } finally {
            backingBusy = false;
            saveVolume(); // released meanwhile
        }
    }

    function currentText() {
        return selectedTrack ? tr('REC will play {name}', { name: names.song(withoutExt(selectedTrack.name)) }) : tr('No track selected');
    }

    // Copies the mix to the backing tracks; REC plays it from now on.
    async function backingOn(file) {
        await postJSON('/api/backingtracks/convert', { recording_name: file });
        setSwitch($('backing-switch'), true);
        saveFlag(BACKING_ON_KEY, true);
        await loadBackingTracks();
        showNote(currentText());
    }

    // Moves the copy to the trash; the take stays.
    async function backingOff(file) {
        const track = backingTracks.find(bt => bt.name === file);
        const wasCurrent = !!track && !!selectedTrack && track.name === selectedTrack.name;
        const loops = names.keptLoops(track, false);
        stopIfPlaying([track && track.stream_url]);
        await postJSON('/api/backingtracks/trash', { name: file });
        await loadBackingTracks();
        const removed = tr('{name} removed from the backing tracks', { name: names.song(withoutExt(file)) });
        showNote(loops ? removed + '. ' + loops + (wasCurrent ? ' ' + currentText() : '') : wasCurrent ? currentText() : removed);
    }

    async function deleteTake(name) {
        const gone = recordings.filter(r => r.name === name || songOf(r.name) === name);
        stopIfPlaying(gone.map(r => '/api/recording/' + encodeURIComponent(r.mixed || r.mkv)));
        await postJSON('/api/recordings/delete', { name });
        await loadLatest();
        showNote(tr('Moved {name} to the trash', { name: names.song(name) }));
    }

    // ===== this browser, which plays the backing track =====

    // Its id among the backing sources. Empty when it is not recognised, or on
    // another device, whose sound is not recorded anyway.
    function browserId() {
        if (!['localhost', '127.0.0.1', '[::1]'].includes(location.hostname)) {
            return '';
        }
        const agent = navigator.userAgent || '';
        const brands = ((navigator.userAgentData || {}).brands || []).map(b => b.brand);
        return /Firefox\//.test(agent) ? 'firefox' : /Edg\//.test(agent) ? 'edge' : /OPR\//.test(agent) ? 'opera'
            : navigator.brave ? 'brave' : brands.includes('Google Chrome') ? 'chrome' : '';
    }

    let browserOff = null; // the source of this browser when it is not ticked in Settings

    function renderBrowser() {
        $('browser-ask').classList.toggle('hidden', !browserOff || !playsBacking());
        if (browserOff) {
            $('browser-ask-text').textContent = tr('The sound of {name} is not recorded: the backing track would be missing.', { name: browserOff.name });
        }
    }

    async function tickBrowser() {
        const data = await postForm('/api/backing-sources/toggle', { id: browserOff.id, enabled: 'true' });
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Request failed'));
        }
        browserOff = null;
        renderBrowser();
    }

    // ===== backing apps playing (at rest and READY) =====

    let appsPlaying = null; // their names; null: not known

    // Nothing playing is only worth a line when the music must come from
    // another app: the backing track section says the rest.
    function renderBackingNow() {
        $('backing-now').textContent = !appsPlaying ? ''
            : appsPlaying.length ? tr('Backing: {names} playing', { names: appsPlaying.join(', ') })
                : isOn($('backing-switch')) ? '' : tr('Play music in another app: it is recorded too');
    }

    async function pollBackingApps() {
        if (document.hidden) {
            return;
        }
        refreshBackingTracks();
        try {
            const data = await getJSON('/api/backing-sources');
            const sources = data.sources || [];
            sources.forEach(s => { sourceNames[s.id] = s.name; });
            const playing = sources.filter(s => s.playing && s.enabled).map(s => s.name);
            backingPlaying = playing.length > 0;
            appsPlaying = playing;
            browserOff = sources.find(s => s.id === browserId() && !s.enabled) || null;
        } catch (e) {
            appsPlaying = null;
        }
        renderBackingNow();
        renderBrowser();
        try {
            const data = await getJSON('/sources');
            sourceStatus = {};
            (data.sources || []).forEach(s => { sourceStatus[s.name] = s.status; });
        } catch (e) {
            // Keep the last known state.
        }
        renderLights();
    }

    // ===== auto takes =====

    async function loadTakesMode() {
        try {
            const data = await getJSON('/api/takes-mode');
            setSwitch($('auto-takes'), !!data.auto_takes);
            setSwitch($('keep-full'), !!data.keep_full);
        } catch (e) {
            // Leave the switches off.
        }
        renderTakes();
    }

    function renderTakes() {
        const active = status === 'READY' || status === 'RECORDING';
        $('takes-group').classList.toggle('hidden', playsBacking());
        $('auto-takes').disabled = active;
        $('keep-full').disabled = active;
        $('keep-full-row').classList.toggle('hidden', !isOn($('auto-takes')));
        if (!isOn($('auto-takes'))) {
            $('help-keep').classList.add('hidden');
        }
    }

    async function saveTakesMode() {
        const autoTakes = isOn($('auto-takes'));
        try {
            const data = await postForm('/api/takes-mode', {
                auto_takes: autoTakes ? 'true' : 'false',
                keep_full: autoTakes && isOn($('keep-full')) ? 'true' : 'false',
            });
            if (data.success === false) {
                throw new Error(tr.message(data.error) || tr('Could not change auto takes'));
            }
        } catch (e) {
            showError(e.message);
            await loadTakesMode();
        }
    }

    // ===== latest takes =====

    let latestFiles = [];
    let renaming = null; // { name, song, value } while a latest take is being renamed

    // The song of a take: "Blues" for "Blues-take02".
    function songOf(name) {
        return name.replace(/-take\d{2}$/, '');
    }

    // Reads the recordings: their files for the icons, and their names, suggested
    // while typing one, the latest first.
    async function loadRecordings() {
        try {
            const data = await getJSON('/api/recordings');
            recordings = [];
            (data.recordings || []).forEach(r => recordings.push(r, ...(r.takes || [])));
            const songs = (data.recordings || []).map(r => songLabel(r.name.replace(/_take\d+$/, '')));
            $('song-names').innerHTML = Array.from(new Set(songs)).filter(Boolean)
                .map(name => `<option value="${escapeHtml(name)}"></option>`).join('');
        } catch (e) {
            // only a help for typing: keep the previous ones
        }
    }

    async function loadLatest() {
        const known = loadRecordings();
        try {
            const response = await fetch('/api/latest-recording', { cache: 'no-store' });
            const data = await response.json();
            latestFiles = !data.success ? []
                : (data.files && data.files.length ? data.files : [{ file_name: data.file_name }]).map(f => f.file_name);
        } catch (e) {
            latestFiles = [];
        }
        await known;
        // Drawn once the rename is over: the field would lose the focus, and
        // the next Space would start a recording.
        if (!renaming) {
            renderLatest();
        }
    }

    function renderLatest() {
        const list = $('latest-list');
        if (!latestFiles.length) {
            list.innerHTML = `<div class="row sub">${tr('No recording yet')}</div>`;
            return;
        }
        const backing = new Set(backingTracks.map(bt => bt.name));
        list.innerHTML = latestFiles.map(file => {
            const url = '/api/recording/' + encodeURIComponent(file);
            const name = file.replace(/\.[^.]+$/, '');
            if (renaming && renaming.name === name) {
                return '<div class="row sub"><input class="field rename" id="rename-input" maxlength="100" autocomplete="off" ' +
                    `spellcheck="false" aria-label="${tr('New song name')}" value="${escapeHtml(renaming.value)}">` +
                    `<span class="acts"><a data-rename-save="1">${tr('save')}</a><a data-rename-cancel="1">${tr('cancel')}</a></span></div>`;
            }
            const recording = recordings.find(r => r.name === name);
            const icons = recording
                ? `<span class="acts">${window.JCIcons.actions(recording, { backing, remixLink: true })}</span>` : '';
            return `<div class="row sub"><span><button type="button" class="play" data-file="${escapeHtml(file)}" ` +
                `data-url="${escapeHtml(url)}" aria-label="${tr('Play')}">▶</button> ` +
                `<a class="name" data-rename="${escapeHtml(name)}" title="${tr('Rename the song and its takes')}">${escapeHtml(names.song(name))}</a></span>` +
                `<span class="v" data-duration="${escapeHtml(url)}"></span>${icons}</div>`;
        }).join('');
        // Keep the probes referenced until they answer, or the browser may drop them.
        durationProbes = [];
        list.querySelectorAll('[data-duration]').forEach(el => {
            const probe = new Audio();
            durationProbes.push(probe);
            probe.preload = 'metadata';
            probe.addEventListener('loadedmetadata', () => {
                if (isFinite(probe.duration)) {
                    el.textContent = formatTime(probe.duration);
                }
            });
            probe.src = el.dataset.duration;
        });
        renderPlayButtons();
    }

    // The field holds the song's name: its takes are renamed with it.
    function openRename(name) {
        const song = songOf(name);
        const stamp = names.stamp(song); // not shown, kept
        renaming = { name, song, stamp, value: song.slice(0, song.length - stamp.length) };
        renderLatest();
        const input = $('rename-input');
        input.focus();
        input.select();
    }

    function closeRename() {
        renaming = null;
        renderLatest();
    }

    async function saveRename() {
        if (renaming.saving) {
            return; // Enter pressed twice
        }
        const { song, stamp } = renaming;
        const typed = $('rename-input').value.trim();
        const newName = typed && typed + stamp; // empty: the server says so
        if (newName === song) {
            closeRename();
            return;
        }
        renaming.saving = true;
        try {
            await postRename(song, newName);
        } catch (e) {
            if (renaming) { // not cancelled meanwhile
                renaming.saving = false;
                $('rename-input').focus(); // the field stays open
            }
            throw e;
        }
        showError('');
        // The player works on the old file name.
        if (player.url && player.url.startsWith('/api/recording/')) {
            const file = decodeURIComponent(player.url.slice('/api/recording/'.length));
            if (songOf(file.replace(/\.[^.]+$/, '')) === song) {
                player.unload();
            }
        }
        renaming = null;
        await Promise.all([loadLatest(), loadBackingTracks()]); // its copy is renamed too
    }

    async function postRename(song, newName) {
        const response = await fetch('/api/recordings/rename', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ name: song, new_name: newName }),
        });
        const data = await response.json();
        if (!data.success) {
            throw new Error(tr.message(data.error) || tr('Could not rename {name}', { name: song }));
        }
    }

    // ===== profile =====

    async function loadProfile() {
        try {
            const [data, all] = await Promise.all([getJSON('/config/active'), getJSON('/config/profiles')]);
            profileCount = (all.profiles || []).length;
            render();
            $('profile-name').textContent = names.profile(data.active_profile || 'default') + ' ›';
        } catch (e) {
            $('profile-name').textContent = '?';
        }
    }

    async function toggleProfileList() {
        const list = $('profile-list');
        if (!list.classList.contains('hidden')) {
            list.classList.add('hidden');
            return;
        }
        try {
            const [profiles, active] = await Promise.all([getJSON('/config/profiles'), getJSON('/config/active')]);
            list.innerHTML = (profiles.profiles || []).map(p =>
                `<div class="row sub"><a data-profile="${escapeHtml(p)}">${escapeHtml(names.profile(p))}</a>` +
                `<span class="v">${p === active.active_profile ? '✓' : ''}</span></div>`).join('');
            list.classList.remove('hidden');
        } catch (e) {
            showError(tr('Could not list the profiles'));
        }
    }

    async function selectProfile(name) {
        try {
            const data = await postForm('/config/select', { profile: name });
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Could not change the profile'));
            }
            $('profile-list').classList.add('hidden');
            lastError = '';
            await loadProfile();
            await pollStatus();
        } catch (e) {
            showError(e.message);
        }
    }

    // ===== inline help =====

    function closeHelp(except) {
        document.querySelectorAll('.popover').forEach(p => {
            if (p !== except) {
                p.classList.add('hidden');
            }
        });
    }

    // ===== events =====

    function onClick(event) {
        const help = event.target.closest('[data-help]');
        if (help) {
            const pop = $(help.dataset.help);
            closeHelp(pop);
            pop.classList.toggle('hidden');
            return;
        }
        if (!event.target.closest('.popover')) {
            closeHelp(null);
        }

        const target = event.target;
        if (target.closest('#rec')) {
            target.closest('#rec').blur();
            recOrStop();
        } else if (target.closest('#ask-record')) {
            recordAnyway();
        } else if (target.closest('#ask-cancel')) {
            if (status === 'READY') { // started meanwhile: Cancel must not stop the take
                recOrStop();
            }
        } else if (target.closest('#backing-switch')) {
            const sw = $('backing-switch');
            setSwitch(sw, !isOn(sw));
            saveFlag(BACKING_ON_KEY, isOn(sw));
            renderBacking();
        } else if (target.closest('#browser-ask-tick')) {
            change(tickBrowser);
        } else if (target.closest('#backing-loop')) {
            if (selectedTrack && !busy && status !== 'READY' && status !== 'RECORDING') {
                change(toggleLoop);
            }
        } else if (target.closest('#backing-change')) {
            openBackingList(!backingListOpen);
        } else if (target.closest('#file-choose')) {
            $('file-input').click();
        } else if (target.closest('#link-add')) {
            addLink();
        } else if (target.closest('#link-cancel')) {
            cancelLink();
        } else if (target.closest('[data-select]')) {
            selectBackingTrack(target.closest('[data-select]').dataset.select);
        } else if (target.closest('[data-backing-on]')) {
            const file = target.closest('[data-backing-on]').dataset.backingOn;
            change(() => backingOn(file));
        } else if (target.closest('[data-backing-off]')) {
            const file = target.closest('[data-backing-off]').dataset.backingOff;
            change(() => backingOff(file));
        } else if (target.closest('[data-backing-nomix]')) {
            showNote(tr('Mix this take first'));
        } else if (target.closest('[data-delete]')) {
            const name = target.closest('[data-delete]').dataset.delete;
            change(() => deleteTake(name));
        } else if (target.closest('#backing-play')) {
            if (selectedTrack) {
                togglePlay(selectedTrack.stream_url);
            }
        } else if (target.closest('[data-rename]')) {
            openRename(target.closest('[data-rename]').dataset.rename);
        } else if (target.closest('[data-rename-save]')) {
            saveRename().catch(e => showError(e.message));
        } else if (target.closest('[data-rename-cancel]')) {
            closeRename();
        } else if (target.closest('[data-url]')) {
            const btn = target.closest('[data-url]');
            togglePlay(btn.dataset.url);
        } else if (target.closest('#auto-takes') || target.closest('#keep-full')) {
            const sw = target.closest('.switch');
            setSwitch(sw, !isOn(sw));
            if (!isOn($('auto-takes'))) {
                setSwitch($('keep-full'), false);
            }
            renderTakes();
            saveTakesMode();
        } else if (target.closest('#profile-name')) {
            toggleProfileList();
        } else if (target.closest('[data-profile]')) {
            selectProfile(target.closest('[data-profile]').dataset.profile);
        }
    }

    function onKey(event) {
        if (renaming && event.target && event.target.id === 'rename-input') {
            if (event.key === 'Enter') {
                event.preventDefault();
                saveRename().catch(e => showError(e.message));
            } else if (event.key === 'Escape') {
                closeRename();
            }
            return; // typing: Space must not start a recording
        }
        if (event.target && event.target.id === 'backing-search' && event.key === 'Enter') {
            event.preventDefault();
            const first = trackRows().found[0];
            if (first) {
                selectBackingTrack(first.name);
            }
            return;
        }
        if (event.target && event.target.id === 'link-url' && event.key === 'Enter') {
            event.preventDefault();
            addLink();
            return;
        }
        if (event.key === 'Escape') {
            openBackingList(false);
            closeHelp(null);
            return;
        }
        if (event.code !== 'Space' || event.repeat || event.ctrlKey || event.metaKey || event.altKey) {
            return;
        }
        const el = document.activeElement;
        if (el && ((el.tagName === 'INPUT' && el.type !== 'range') || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable)) {
            return; // typing the song name
        }
        event.preventDefault();
        if (el && el.tagName === 'BUTTON') {
            el.blur(); // the key must not also press the focused button
        }
        recOrStop();
    }

    function init() {
        setSwitch($('backing-switch'), loadFlag(BACKING_ON_KEY, true));
        $('song').addEventListener('input', () => {
            songEdited = true;
            lastError = '';
        });
        $('song').addEventListener('change', () => {
            saveSongName().catch(e => showError(e.message));
        });
        $('song').addEventListener('keydown', e => {
            if (e.key === 'Enter') {
                e.preventDefault();
                $('song').blur();
            }
        });
        document.addEventListener('click', onClick);
        document.addEventListener('keydown', onKey);
        document.addEventListener('visibilitychange', () => {
            if (!document.hidden) {
                refreshBackingTracks();
            }
        });
        // Leaving the page would cut the backing track of the take: the browser asks.
        window.addEventListener('beforeunload', e => {
            if (backingRun) {
                e.preventDefault();
            }
        });
        // Back from the Practice page, this page may come as it was left.
        window.addEventListener('pageshow', e => {
            if (e.persisted) {
                refreshBackingTracks();
            }
        });
        $('backing-search').addEventListener('input', renderBackingList);
        $('file-input').addEventListener('change', addFile);
        $('link-url').addEventListener('input', () => showLinkError(''));
        $('backing-plays').addEventListener('change', () => {
            const value = $('backing-plays').value;
            $('backing-plays').blur(); // the keys act again
            change(() => chooseLoop(value));
        });
        $('backing-speed').addEventListener('change', () => {
            const speed = Number($('backing-speed').value);
            $('backing-speed').blur();
            change(() => changeSpeed(speed));
        });
        $('backing-speed-save').addEventListener('click', () => {
            $('backing-speed-save').blur();
            change(saveSpeed);
        });
        $('backing-volume').addEventListener('input', moveVolume);
        $('backing-volume').addEventListener('change', () => {
            moveVolume();
            volumeToSave = volumeMoving;
            saveVolume();
        });
        ['play', 'pause', 'ended'].forEach(name => player.addEventListener(name, renderPlayButtons));

        render();
        pollStatus();
        loadProfile();
        loadTakesMode();
        resumeLink();
        loadBackingTracks().catch(e => showError(e.message));
        loadLatest();
        pollBackingApps();
        setInterval(pollStatus, STATUS_POLL_MS);
        setInterval(pollBackingApps, BACKING_APPS_POLL_MS);
        setInterval(tickTimer, 250);
    }

    init();
})();
