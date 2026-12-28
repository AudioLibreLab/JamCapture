// JamCapture Recordings page: every song, newest first, with the takes
// split from it, and the files put by hand in the backing tracks folder. Play,
// rename, and the icon buttons (icons.js): download, remix, backing track
// on/off, delete (to the trash folder, no undo). "select" ticks several of
// them, to delete or download together.
(function () {
    'use strict';

    const tr = window.JCText;

    const SEARCH_FROM = 11; // search and sort only past 10 songs
    const NOTE_MS = 6000;
    const BACKING_ON_KEY = 'jamcapture-backing-on'; // the switch of the Record page

    const $ = id => document.getElementById(id);
    const player = $('player');
    const progress = window.JCProgress(player);

    let recordings = [];
    let backingTracks = [];
    let backingBusy = false; // a change of the backing tracks is in flight
    let remix = null; // { file, label, tracks, volumes, global, saving } while the mixer is open
    let remixAsked = null; // the file whose tracks are being read
    const TRACK_VOLUME = 1.0;   // default per track, as the old Mix page
    const GLOBAL_VOLUME = 1.5;
    let playing = null; // file played by the page player
    let renaming = null; // { name, value } while a song is being renamed
    let noteTimer = null;
    let selection = null; // { keys, asking, busy } while selecting: 'r:<recording>', 'b:<backing track file>'

    function escapeHtml(text) {
        const map = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
        return (text == null ? '' : String(text)).replace(/[&<>"']/g, c => map[c]);
    }

    function formatDate(iso) {
        const d = new Date(iso);
        if (isNaN(d)) {
            return '';
        }
        const pad = n => String(n).padStart(2, '0');
        return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
    }

    function showNote(text) {
        const note = $('note');
        note.textContent = text;
        note.classList.remove('hidden');
        clearTimeout(noteTimer);
        noteTimer = setTimeout(() => note.classList.add('hidden'), Math.max(NOTE_MS, text.length * 70)); // time to read a long one
    }

    // ===== list =====

    // Reads the recordings and the backing tracks, then draws them together.
    // False when a list could not be read: the note says why.
    async function load() {
        const read = await Promise.all([loadRecordings(), loadBacking()]);
        render();
        return read.every(Boolean);
    }

    async function loadRecordings() {
        try {
            const response = await fetch('/api/recordings', { cache: 'no-store' });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Cannot list the recordings'));
            }
            recordings = data.recordings || [];
            return true;
        } catch (e) {
            recordings = [];
            showNote(e.message);
            return false;
        }
    }

    async function loadBacking() {
        try {
            const response = await fetch('/api/backingtracks', { cache: 'no-store' });
            const data = await response.json();
            if (data.success === false) {
                throw new Error(tr.message(data.error) || tr('Cannot list the backing tracks'));
            }
            backingTracks = data.backingtracks || [];
            return true;
        } catch (e) {
            showNote(e.message); // keep the last known list: it is not empty
            return false;
        }
    }

    function withoutExt(file) {
        return file.replace(/\.[^.]+$/, '');
    }

    const songAndTakes = r => [r].concat(r.takes || []);

    // The songs, and the backing tracks that are not the copy of a recording,
    // newest first.
    function entries() {
        const mixes = new Set();
        recordings.forEach(r => songAndTakes(r).forEach(x => mixes.add(x.mixed)));
        const added = backingTracks.filter(bt => !mixes.has(bt.name))
            .map(bt => ({ name: withoutExt(bt.name), mod_time: bt.mod_time, added: bt }));
        return recordings.concat(added).sort((a, b) => new Date(b.mod_time) - new Date(a.mod_time));
    }

    function isBacking(r) {
        return !!r.added || songAndTakes(r).some(x => backingTracks.some(bt => bt.name === x.mixed));
    }

    // The backing track REC plays.
    function currentBacking() {
        return backingTracks.find(bt => bt.is_selected) || null;
    }

    function sorted(all) {
        const query = ($('search').value || '').trim().toLowerCase();
        const list = all.filter(r => !query || r.name.toLowerCase().includes(query) ||
            (r.takes || []).some(t => t.name.toLowerCase().includes(query)));
        switch ($('sort').value) {
        case 'old':
            return list.slice().reverse();
        case 'name':
            return list.slice().sort((a, b) => a.name.localeCompare(b.name));
        case 'backing':
            return list.filter(isBacking).concat(list.filter(r => !isBacking(r)));
        default:
            return list;
        }
    }

    // The take's label: "take 2" for "<song>-take02".
    function takeLabel(name) {
        const m = name.match(/-take(\d+)$/);
        return m ? tr('take {n}', { n: Number(m[1]) }) : name;
    }

    const CURRENT = ` <span class="current">${tr('current')}</span>`;

    // The checkbox of a row, while selecting.
    function tickHtml(key, name) {
        return `<input type="checkbox" class="tick" data-tick="${escapeHtml(key)}"${selection.keys.has(key) ? ' checked' : ''}` +
            `${selection.busy ? ' disabled' : ''} aria-label="${escapeHtml(tr('Select {name}', { name }))}"> `;
    }

    const songName = name => window.JCNames.song(name);

    // One row: play what can be played (the mix, else the MKV), then the icons.
    function rowHtml(r, label, sub) {
        const file = r.mixed || r.mkv;
        const play = file
            ? `<button type="button" class="play" data-play="${escapeHtml(file)}" aria-label="${tr('Play')}">▶</button> `
            : '';
        if (!sub && renaming && renaming.name === r.name) {
            return '<div class="row"><input class="field rename" id="rename-input" maxlength="100" autocomplete="off" ' +
                `spellcheck="false" aria-label="${tr('New name')}" value="${escapeHtml(renaming.value)}">` +
                `<span class="acts"><a data-rename-save="1">${tr('save')}</a><a data-rename-cancel="1">${tr('cancel')}</a></span></div>`;
        }
        // A take keeps its number and follows its song.
        const name = sub ? `<span>${escapeHtml(label)}</span>`
            : `<a class="name" data-rename="${escapeHtml(r.name)}" title="${tr('Rename the song and its takes')}">${escapeHtml(label)}</a>`;
        if (selection) {
            return `<div class="row${sub ? ' sub' : ''}"><label class="pick">${tickHtml('r:' + r.name, r.name)}<span>${escapeHtml(label)}` +
                (sub ? '' : ` <span class="date">${escapeHtml(formatDate(r.mod_time))}</span>`) + `</span></label>${play}</div>`;
        }
        const selected = currentBacking();
        const current = selected && selected.name === r.mixed ? CURRENT : '';
        const mixing = !!remix && !!r.mkv && remix.file === r.mkv;
        return `<div class="row${sub ? ' sub' : ''}${mixing ? ' mixing' : ''}"><span>${play}${name}${current}` +
            (sub ? '' : ` <span class="date">${escapeHtml(formatDate(r.mod_time))}</span>`) + '</span>' +
            `<span class="acts">${window.JCIcons.actions(r, { backing: new Set(backingTracks.map(bt => bt.name)), mixing })}</span></div>` +
            (mixing ? remixHtml() : '');
    }

    // The row of a file put by hand in the backing tracks folder.
    function addedRowHtml(r) {
        const bt = r.added;
        if (selection) {
            return `<div class="row"><label class="pick">${tickHtml('b:' + bt.name, r.name)}<span>${escapeHtml(songName(r.name))} ` +
                `<span class="date">${escapeHtml(formatDate(r.mod_time))}</span></span></label>` +
                `<button type="button" class="play" data-play="bt:${escapeHtml(bt.name)}" data-url="${escapeHtml(bt.stream_url)}" aria-label="${tr('Play')}">▶</button></div>`;
        }
        return `<div class="row"><span><button type="button" class="play" data-play="bt:${escapeHtml(bt.name)}" ` +
            `data-url="${escapeHtml(bt.stream_url)}" aria-label="${tr('Play')}">▶</button> <span>${escapeHtml(songName(r.name))}</span>` +
            `${bt.is_selected ? CURRENT : ''} <span class="date">${escapeHtml(formatDate(r.mod_time))}</span></span>` +
            `<span class="acts">${window.JCIcons.addedActions(bt)}</span></div>`;
    }

    function render() {
        const all = entries();
        $('search-row').classList.toggle('hidden', all.length < SEARCH_FROM);
        $('select').classList.toggle('hidden', !all.length || !!selection);
        const field = document.activeElement && document.activeElement.id === 'rename-input'
            ? document.activeElement : null;
        const slider = remix && document.activeElement && document.activeElement.dataset
            ? Object.assign({}, document.activeElement.dataset) : {};
        const box = selection && document.activeElement && document.activeElement.dataset
            ? document.activeElement.dataset.tick : undefined;
        const list = sorted(all);
        $('list').innerHTML = list.length
            ? list.map(r => '<div class="group">' + (r.added ? addedRowHtml(r) : rowHtml(r, songName(r.name), false)) +
                (r.takes || []).map(t => rowHtml(t, takeLabel(t.name), true)).join('') + '</div>').join('')
            : `<div class="group"><div class="row sub">${tr('No recording yet')}</div></div>`;
        renderSelection();
        if (box !== undefined) { // ticked with the keyboard: go on from there
            const same = [...document.querySelectorAll('[data-tick]')].find(el => el.dataset.tick === box);
            if (same) {
                same.focus();
            }
        }
        const input = field && renaming && $('rename-input');
        if (input) { // typing a name: go on where it was
            input.focus();
            input.setSelectionRange(field.selectionStart, field.selectionEnd);
        }
        if (slider.vol !== undefined || slider.global !== undefined) { // moved with the arrow keys: same
            const same = [...document.querySelectorAll('#remix input')]
                .find(el => el.dataset.vol === slider.vol && el.dataset.global === slider.global);
            if (same) {
                same.focus();
            }
        }
        renderPlayButtons();
    }

    // The file that plays. A new mix plays from its own address, it is still
    // its song's file.
    function playingFile() {
        return playing && playing.replace(/^mix:/, '');
    }

    function renderPlayButtons() {
        const file = playingFile();
        let row = playing && playing.startsWith('local:') ? $('local-file').closest('.row') : null;
        document.querySelectorAll('[data-play]').forEach(btn => {
            const current = btn.dataset.play === file;
            if (current) {
                row = btn.closest('.row');
            }
            const on = current && !player.paused;
            btn.textContent = on ? '❚❚' : '▶';
            btn.setAttribute('aria-label', on ? tr('Pause') : tr('Play'));
        });
        progress.show(row);
    }

    // ===== actions =====

    // Plays a recording (by file name) or, with url, any other source.
    function togglePlay(file, url) {
        if (playing === 'mix:' + file) {
            file = playing; // the song's row drives its new mix
        }
        if (playing === file && !player.paused) {
            player.pause();
        } else {
            if (playing !== file) {
                player.src = url || '/api/recording/' + encodeURIComponent(file);
                playing = file;
            }
            player.play().catch(e => showNote(tr('Could not play: {why}', { why: e.message })));
        }
        renderPlayButtons();
    }

    function stopPlayer() {
        player.pause();
        player.removeAttribute('src');
        player.load();
        playing = null;
    }

    // Files of a song (with its takes) or of a take, to stop the player on them.
    function filesOf(name) {
        const out = [];
        recordings.forEach(r => {
            [r].concat(r.takes || []).forEach(x => {
                if (x.name === name || r.name === name) {
                    out.push(x.mixed, x.mkv);
                }
            });
        });
        return out.filter(Boolean);
    }

    async function remove(name) {
        const files = filesOf(name);
        try {
            if (files.includes(playingFile())) {
                stopPlayer();
            }
            const response = await fetch('/api/recordings/delete', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ name }),
            });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Could not delete {name}', { name }));
            }
            if (remix && files.includes(remix.file)) {
                remix = null;
            }
            const first = (data.files || [])[0] || '';
            const folder = first.slice(0, first.lastIndexOf('/'));
            showNote(tr('Moved {name} to the trash', { name: songName(name) }) + (folder ? ' (' + folder + ')' : ''));
            await load();
        } catch (e) {
            showNote(e.message);
        }
    }

    function openRename(name) {
        const stamp = window.JCNames.stamp(name); // not shown, kept
        renaming = { name, stamp, value: name.slice(0, name.length - stamp.length) };
        render();
        const input = $('rename-input');
        input.focus();
        input.select();
    }

    function closeRename() {
        renaming = null;
        render();
    }

    async function saveRename() {
        if (renaming.saving) {
            return; // Enter pressed twice
        }
        const { name, stamp } = renaming;
        const typed = $('rename-input').value.trim();
        const newName = typed && typed + stamp; // empty: the server says so
        renaming.value = typed;
        if (newName === name) {
            closeRename();
            return;
        }
        const files = filesOf(name);
        renaming.saving = true;
        const data = await postJSON('/api/recordings/rename', { name, new_name: newName });
        if (!data) {
            if (renaming) { // not cancelled meanwhile; the note says why
                renaming.saving = false;
                $('rename-input').focus();
            }
            return;
        }
        // The player and the mixer work on the old file names.
        if (files.includes(playingFile())) {
            stopPlayer();
        }
        if (remix && files.includes(remix.file)) {
            remix = null;
        }
        renaming = null;
        await load();
    }

    function onKey(event) {
        if (selection && !selection.busy && event.key === 'Escape') {
            closeSelection();
            return;
        }
        if (!renaming || !event.target || event.target.id !== 'rename-input') {
            return;
        }
        if (event.key === 'Enter') {
            event.preventDefault();
            saveRename();
        } else if (event.key === 'Escape') {
            event.preventDefault();
            closeRename();
        }
    }

    // ===== several at once =====

    // The keys of an entry of the list: a song and its takes, or an added file.
    const keysOf = r => (r.added ? ['b:' + r.added.name] : songAndTakes(r).map(x => 'r:' + x.name));
    const shownKeys = () => sorted(entries()).flatMap(keysOf);

    function openSelection() {
        selection = { keys: new Set(), asking: false, busy: false };
        renaming = null; // the icons and the mixer make room for the checkboxes
        remix = null;
        remixAsked = null;
        render();
    }

    function closeSelection() {
        selection = null;
        render();
    }

    // A song goes with its takes, so a take left out leaves its song out too.
    function tick(key, on) {
        const song = recordings.find(r => keysOf(r).includes(key));
        const keys = song && key === 'r:' + song.name ? keysOf(song) : [key];
        keys.forEach(k => (on ? selection.keys.add(k) : selection.keys.delete(k)));
        if (!on && song) {
            selection.keys.delete('r:' + song.name);
        }
        selection.asking = false;
        render();
    }

    function tickAll() {
        const shown = shownKeys();
        const all = shown.every(k => selection.keys.has(k));
        shown.forEach(k => (all ? selection.keys.delete(k) : selection.keys.add(k)));
        selection.asking = false;
        render();
    }

    const tickedRecordings = () => recordings.flatMap(songAndTakes).filter(x => selection.keys.has('r:' + x.name));

    // One archive, with the file that the download icon of each one gives.
    function downloadUrl() {
        const query = new URLSearchParams();
        tickedRecordings().filter(x => x.mixed || x.mkv)
            .forEach(x => query.append('file', x.mixed || x.mkv));
        backingTracks.filter(bt => selection.keys.has('b:' + bt.name)).forEach(bt => query.append('backing', bt.name));
        return '/api/recordings/download?' + query;
    }

    function renderSelection() {
        const bar = $('select-bar');
        bar.classList.toggle('hidden', !selection);
        if (!selection) {
            bar.innerHTML = '';
            return;
        }
        const n = selection.keys.size;
        const shown = shownKeys();
        if (selection.busy) {
            bar.innerHTML = `<span>${tr('Moving to the trash…')}</span>`;
        } else if (selection.asking) {
            const hidden = [...selection.keys].filter(k => !shown.includes(k)).length;
            bar.innerHTML = `<span>${tr('Move {n} to the trash?', { n })}` +
                (hidden ? ' ' + (hidden > 1 ? tr('{n} are hidden by the search', { n: hidden }) : tr('{n} is hidden by the search', { n: hidden })) : '') + '</span>' +
                `<span class="acts"><button type="button" class="danger" data-select-confirm="1">${tr('Move to trash')}</button>` +
                `<button type="button" data-select-keep="1">${tr('Keep')}</button></span>`;
        } else {
            const all = shown.length > 0 && shown.every(k => selection.keys.has(k));
            bar.innerHTML = `<span role="status">${tr('{n} selected', { n })}</span><span class="acts">` +
                `<button type="button" data-select-all="1">${all ? tr('none') : tr('all')}</button>` +
                (n ? `<a href="${escapeHtml(downloadUrl())}" download>${tr('Download')}</a>` +
                    `<button type="button" class="danger" data-select-delete="1">${tr('Delete')}</button>` : '') +
                `<button type="button" data-select-cancel="1">${tr('Cancel')}</button></span>` +
                (tickedRecordings().some(x => x.mixed && x.mkv)
                    ? `<span class="hint">${tr('Downloads the mix only; the separate tracks stay in the Recordings folder')}</span>` : '');
        }
    }

    // One after the other: one that is refused (being recorded...) stays
    // ticked and is named, the others go.
    async function removeSelected() {
        if (!selection || selection.busy) {
            return;
        }
        const mine = selection;
        mine.busy = true;
        render();
        const jobs = [];
        recordings.forEach(r => {
            const whole = mine.keys.has('r:' + r.name);
            (whole ? [r] : r.takes || []).filter(x => mine.keys.has('r:' + x.name)).forEach(x => jobs.push({
                url: '/api/recordings/delete', name: x.name, keys: whole ? keysOf(r) : ['r:' + x.name], files: filesOf(x.name),
            }));
        });
        backingTracks.filter(bt => mine.keys.has('b:' + bt.name)).forEach(bt => jobs.push({
            url: '/api/backingtracks/trash', name: bt.name, keys: ['b:' + bt.name], files: ['bt:' + bt.name],
        }));
        let moved = 0;
        const refused = [];
        for (const job of jobs) {
            if (job.files.includes(playingFile())) {
                stopPlayer();
            }
            try {
                const response = await fetch(job.url, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ name: job.name }),
                });
                const data = await response.json();
                if (!data.success) {
                    throw new Error(tr.message(data.error) || tr('refused'));
                }
                moved += job.keys.length;
                job.keys.forEach(k => mine.keys.delete(k));
            } catch (e) {
                refused.push(`${job.name}: ${e.message}`);
            }
        }
        mine.busy = false;
        mine.asking = false;
        if (!refused.length) {
            selection = null;
        }
        if (await load() || refused.length) {
            showNote([tr('Moved {n} to the trash', { n: moved })].concat(refused).join('. '));
        }
    }

    // ===== remix: the mixer, under the row of its song =====

    // The icon opens the mixer, and closes it when it is open.
    function toggleRemix(file) {
        if (remixAsked === file || (!remixAsked && remix && remix.file === file)) {
            closeRemix();
        } else {
            openRemix(file, 'nearest');
        }
    }

    function showMixer(block) {
        const panel = $('remix');
        if (panel) { // not when the search hides its song
            panel.scrollIntoView({ block });
        }
    }

    async function openRemix(file, block) {
        remixAsked = file;
        try {
            const response = await fetch('/api/mix/analyze/' + encodeURIComponent(file), { cache: 'no-store' });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Cannot read the tracks of {name}', { name: file }));
            }
            if (remixAsked !== file) {
                return; // another click since
            }
            const tracks = (data.analysis && data.analysis.tracks) || [];
            remix = { file, label: takeLabel(songName(withoutExt(file))), tracks, saving: false };
            setVolumes(data.saved); // as the last mix was saved
            remixAsked = null;
            render();
            showMixer(block);
        } catch (e) {
            if (remixAsked === file) {
                remixAsked = null;
                showNote(e.message);
            }
        }
    }

    // The volumes of a saved mix, or the default ones.
    function setVolumes(saved) {
        const known = (saved && saved.tracks) || {};
        remix.volumes = {};
        // The mixer looks volumes up by config channel name: the track title.
        remix.tracks.forEach((t, i) => {
            const key = trackKey(t, i);
            remix.volumes[key] = known[key] === undefined ? TRACK_VOLUME : known[key];
        });
        remix.global = saved ? saved.global : GLOBAL_VOLUME;
    }

    function trackKey(t, i) {
        return t.title || t.name || 'Track ' + (i + 1);
    }

    const percent = volume => Math.round(volume * 100) + ' %';

    function sliderRow(label, attr, value, max) {
        return `<div class="row sub"><span>${escapeHtml(label)}</span>` +
            `<input type="range" min="0" max="${max}" step="0.1" value="${value}" ${attr} aria-label="${escapeHtml(tr('{name} volume', { name: label }))}">` +
            `<span class="v">${percent(value)}</span></div>`;
    }

    function remixHtml() {
        const labels = window.JCNames.inputs(remix.tracks.map(trackKey));
        return `<div class="mixer" id="remix"><div class="row"><b>${tr('Remix')} ${escapeHtml(remix.label)}</b>` +
            `<span class="acts"><a data-remix-reset="1" title="${tr('Back to the default volumes')}">${tr('reset')}</a>` +
            `<a data-remix-close="1">${tr('close')}</a></span></div>` +
            remix.tracks.map((t, i) => {
                const key = trackKey(t, i);
                return sliderRow(labels[i], `data-vol="${escapeHtml(key)}"`, remix.volumes[key], 2);
            }).join('') +
            sliderRow(tr('Overall'), 'data-global="1"', remix.global, 3) +
            `<div class="row"><span class="small">${tr('Replaces the mix of this recording')}</span>` +
            `<button type="button" class="primary" data-render="1"${remix.saving ? ' disabled' : ''}>` +
            `${remix.saving ? tr('Saving…') : tr('Save mix')}</button></div></div>`;
    }

    function onInput(event) {
        const el = event.target;
        if (renaming && el && el.id === 'rename-input') {
            renaming.value = el.value; // kept when the list is drawn again
            return;
        }
        if (!remix || !el || !el.dataset) {
            return;
        }
        if (el.dataset.vol !== undefined) {
            remix.volumes[el.dataset.vol] = parseFloat(el.value);
        } else if (el.dataset.global !== undefined) {
            remix.global = parseFloat(el.value);
        } else {
            return;
        }
        const value = el.nextElementSibling;
        if (value) {
            value.textContent = percent(parseFloat(el.value));
        }
    }

    async function renderMix() {
        const mix = remix;
        if (!mix || mix.saving) {
            return;
        }
        mix.saving = true;
        render();
        const data = await postJSON('/api/mix/render', {
            filename: mix.file,
            track_volumes: mix.volumes,
            global_volume: mix.global,
        });
        mix.saving = false;
        if (!data) {
            render(); // the note says why
            return;
        }
        showNote(tr('Mix saved: {file}', { file: data.output_file }));
        playing = null; // mixed again: load the new file, do not pause
        togglePlay('mix:' + data.output_file, data.stream_url + '?t=' + Date.now());
        await load();
        if (remix === mix) {
            showMixer('nearest'); // the new mix is the newest file: its song has moved up
        }
    }

    function closeRemix() {
        remix = null;
        remixAsked = null;
        render();
    }

    // ===== backing tracks =====

    async function postJSON(url, body) {
        try {
            const response = await fetch(url, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(body),
            });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Request failed'));
            }
            return data;
        } catch (e) {
            showNote(e.message);
            return null;
        }
    }

    // Says which track REC plays now.
    function currentText() {
        const current = currentBacking();
        return current ? tr('REC will play {name}', { name: withoutExt(current.name) }) : tr('No track selected');
    }

    // Runs one change of the backing tracks at a time: a second click while
    // the first one is on its way does nothing.
    async function changeBacking(change) {
        if (backingBusy) {
            return;
        }
        backingBusy = true;
        try {
            await change();
        } finally {
            backingBusy = false;
        }
    }

    // Copies the mix to the backing tracks; REC plays it from now on.
    async function backingOn(file) {
        if (!await postJSON('/api/backingtracks/convert', { recording_name: file })) {
            return;
        }
        try {
            localStorage.setItem(BACKING_ON_KEY, 'true');
        } catch (e) {
            // Private browsing: the switch stays as it is on the Record page.
        }
        if (await load()) {
            showNote(currentText());
        }
    }

    // Moves a backing track to the trash: the copy of a recording, or a file
    // added by hand.
    async function backingOff(name, added) {
        const wasCurrent = (currentBacking() || {}).name === name;
        const loops = window.JCNames.keptLoops(backingTracks.find(bt => bt.name === name), added);
        if (playing === 'bt:' + name) {
            stopPlayer();
        }
        const data = await postJSON('/api/backingtracks/trash', { name });
        if (!data) {
            return;
        }
        if (!await load()) {
            return;
        }
        if (added) {
            const first = (data.files || [])[0] || '';
            const folder = first.slice(0, first.lastIndexOf('/'));
            showNote(tr('Moved {name} to the trash', { name: songName(name) }) + (folder ? ' (' + folder + ')' : '') +
                (loops ? '. ' + loops : '') + (wasCurrent ? (loops ? ' ' : '. ') + currentText() : ''));
        } else {
            const removed = tr('{name} removed from the backing tracks', { name: withoutExt(name) });
            showNote(loops ? removed + '. ' + loops + (wasCurrent ? ' ' + currentText() : '') : wasCurrent ? currentText() : removed);
        }
    }

    // Plays a file from this device: uploaded to the server's temp folder.
    async function playLocalFile(file) {
        const form = new FormData();
        form.append('audio_file', file);
        try {
            const response = await fetch('/api/upload-local-file', { method: 'POST', body: form });
            const data = await response.json();
            if (!data.success) {
                throw new Error(tr.message(data.error) || tr('Upload failed'));
            }
            togglePlay('local:' + data.file_name, '/api/backingtrack/' + encodeURIComponent(data.file_name));
        } catch (e) {
            showNote(tr('Could not play the file: {why}', { why: e.message }));
        }
    }

    function onClick(event) {
        const target = event.target;
        const play = target.closest('[data-play]');
        if (play) {
            togglePlay(play.dataset.play, play.dataset.url);
            return;
        }
        if (target.closest('[data-select]')) {
            openSelection();
            return;
        }
        if (selection && !selection.busy) {
            if (target.closest('[data-select-all]')) {
                tickAll();
                return;
            }
            if (target.closest('[data-select-delete]') || target.closest('[data-select-keep]')) {
                selection.asking = !!target.closest('[data-select-delete]');
                render();
                return;
            }
            if (target.closest('[data-select-confirm]')) {
                removeSelected();
                return;
            }
            if (target.closest('[data-select-cancel]')) {
                closeSelection();
                return;
            }
        }
        const remixOpen = target.closest('[data-remix]');
        if (remixOpen) {
            event.preventDefault();
            toggleRemix(remixOpen.dataset.remix);
            return;
        }
        if (target.closest('[data-render]')) {
            renderMix();
            return;
        }
        if (target.closest('[data-remix-reset]')) {
            if (remix) {
                setVolumes(null);
                render();
            }
            return;
        }
        if (target.closest('[data-remix-close]')) {
            closeRemix();
            return;
        }
        const on = target.closest('[data-backing-on]');
        if (on) {
            changeBacking(() => backingOn(on.dataset.backingOn));
            return;
        }
        const off = target.closest('[data-backing-off]');
        if (off) {
            changeBacking(() => backingOff(off.dataset.backingOff, false));
            return;
        }
        const trash = target.closest('[data-trash-backing]');
        if (trash) {
            changeBacking(() => backingOff(trash.dataset.trashBacking, true));
            return;
        }
        if (target.closest('[data-backing-added]')) {
            showNote(window.JCIcons.addedText());
            return;
        }
        if (target.closest('[data-backing-nomix]')) {
            showNote(tr('Mix this take first'));
            return;
        }
        const rename = target.closest('[data-rename]');
        if (rename) {
            event.preventDefault();
            openRename(rename.dataset.rename);
            return;
        }
        if (target.closest('[data-rename-save]')) {
            saveRename();
            return;
        }
        if (target.closest('[data-rename-cancel]')) {
            closeRename();
            return;
        }
        const del = target.closest('[data-delete]');
        if (del) {
            event.preventDefault();
            remove(del.dataset.delete);
        }
    }

    function init() {
        document.addEventListener('click', onClick);
        document.addEventListener('input', onInput);
        document.addEventListener('change', e => {
            if (selection && !selection.busy && e.target.dataset && e.target.dataset.tick !== undefined) {
                tick(e.target.dataset.tick, e.target.checked);
            }
        });
        document.addEventListener('keydown', onKey);
        $('search').addEventListener('input', render);
        $('sort').addEventListener('change', render);
        $('local-file').addEventListener('change', e => {
            const file = e.target.files && e.target.files[0];
            if (file) {
                playLocalFile(file);
            }
        });
        ['play', 'pause', 'ended'].forEach(name => player.addEventListener(name, renderPlayButtons));
        load().then(() => {
            // The remix icon of the Record page leads here.
            const file = new URLSearchParams(window.location.search).get('remix');
            if (file && recordings.some(r => songAndTakes(r).some(x => x.mkv === file))) {
                openRemix(file, 'center');
            }
        });
    }

    init();
})();
