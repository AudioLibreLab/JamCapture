// JamCapture Recordings page: every song, newest first, with the takes
// split from it. Play, download, delete (to the trash folder, no undo).
(function () {
    'use strict';

    const SEARCH_FROM = 11; // search and sort only past 10 songs
    const NOTE_MS = 6000;

    const $ = id => document.getElementById(id);
    const player = $('player');

    let recordings = [];
    let backingTracks = [];
    let remix = null; // { file, song, tracks, volumes, global } while the panel is open
    const TRACK_VOLUME = 1.0;   // default per track, as the old Mix page
    const GLOBAL_VOLUME = 1.5;
    let playing = null; // file played by the page player
    let noteTimer = null;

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
        noteTimer = setTimeout(() => note.classList.add('hidden'), NOTE_MS);
    }

    // ===== list =====

    async function load() {
        try {
            const response = await fetch('/api/recordings', { cache: 'no-store' });
            const data = await response.json();
            if (!data.success) {
                throw new Error(data.error || 'Cannot list the recordings');
            }
            recordings = data.recordings || [];
        } catch (e) {
            recordings = [];
            showNote(e.message);
        }
        render();
    }

    function sorted() {
        const query = ($('search').value || '').trim().toLowerCase();
        const list = recordings.filter(r => !query || r.name.toLowerCase().includes(query) ||
            (r.takes || []).some(t => t.name.toLowerCase().includes(query)));
        switch ($('sort').value) {
        case 'old':
            return list.slice().reverse();
        case 'name':
            return list.slice().sort((a, b) => a.name.localeCompare(b.name));
        default:
            return list; // the server sends newest first
        }
    }

    // The take's label: "take 2" for "<song>-take02".
    function takeLabel(name) {
        const m = name.match(/-take(\d+)$/);
        return m ? 'take ' + Number(m[1]) : name;
    }

    // One row: play what can be played (the mix, else the MKV), download, delete.
    function rowHtml(r, label, sub) {
        const file = r.mixed || r.mkv;
        const play = file
            ? `<button type="button" class="play" data-play="${escapeHtml(file)}" aria-label="Play">▶</button> `
            : '';
        const download = file
            ? `<a href="/api/files/download/${encodeURIComponent(file)}" download>download</a>`
            : '';
        const convert = r.mixed
            ? `<a data-convert="${escapeHtml(r.mixed)}" title="Copy the mix to the backing tracks">use as backing</a>`
            : '';
        const remixLink = r.mkv
            ? `<a data-remix="${escapeHtml(r.mkv)}" title="Mix the tracks again">remix</a>`
            : '';
        return `<div class="row${sub ? ' sub' : ''}"><span>${play}<span>${escapeHtml(label)}</span>` +
            (sub ? '' : ` <span class="date">${escapeHtml(formatDate(r.mod_time))}</span>`) + '</span>' +
            `<span class="acts">${download}${remixLink}${convert}` +
            `<a class="del" data-delete="${escapeHtml(r.name)}" title="Move to the trash">delete</a></span></div>`;
    }

    function render() {
        $('search-row').classList.toggle('hidden', recordings.length < SEARCH_FROM);
        const list = sorted();
        $('list').innerHTML = list.length
            ? list.map(r => '<div class="group">' + rowHtml(r, r.name, false) +
                (r.takes || []).map(t => rowHtml(t, takeLabel(t.name), true)).join('') + '</div>').join('')
            : '<div class="group"><div class="row sub">No recording yet</div></div>';
        renderPlayButtons();
    }

    function renderPlayButtons() {
        document.querySelectorAll('[data-play]').forEach(btn => {
            const on = btn.dataset.play === playing && !player.paused;
            btn.textContent = on ? '❚❚' : '▶';
            btn.setAttribute('aria-label', on ? 'Pause' : 'Play');
        });
    }

    // ===== actions =====

    // Plays a recording (by file name) or, with url, any other source.
    function togglePlay(file, url) {
        if (playing === file && !player.paused) {
            player.pause();
        } else {
            if (playing !== file) {
                player.src = url || '/api/recording/' + encodeURIComponent(file);
                playing = file;
            }
            player.play().catch(e => showNote('Could not play: ' + e.message));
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
        try {
            if (playing && filesOf(name).includes(playing)) {
                stopPlayer();
            }
            const response = await fetch('/api/recordings/delete', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ name }),
            });
            const data = await response.json();
            if (!data.success) {
                throw new Error(data.error || 'Could not delete ' + name);
            }
            const first = (data.files || [])[0] || '';
            const folder = first.slice(0, first.lastIndexOf('/'));
            showNote(`Moved ${name} to the trash${folder ? ' (' + folder + ')' : ''}`);
            await load();
        } catch (e) {
            showNote(e.message);
        }
    }

    // ===== remix (the former Mix page) =====

    async function openRemix(file) {
        try {
            const response = await fetch('/api/mix/analyze/' + encodeURIComponent(file), { cache: 'no-store' });
            const data = await response.json();
            if (!data.success) {
                throw new Error(data.error || 'Cannot read the tracks of ' + file);
            }
            const tracks = (data.analysis && data.analysis.tracks) || [];
            const volumes = {};
            // The mixer looks volumes up by config channel name: the track title.
            tracks.forEach((t, i) => { volumes[trackKey(t, i)] = TRACK_VOLUME; });
            remix = { file, song: file.replace(/\.mkv$/i, ''), tracks, volumes, global: GLOBAL_VOLUME };
            renderRemix();
        } catch (e) {
            showNote(e.message);
        }
    }

    function trackKey(t, i) {
        return t.title || t.name || 'Track ' + (i + 1);
    }

    function sliderRow(label, attr, value, max) {
        return `<div class="row sub"><span>${escapeHtml(label)}</span>` +
            `<input type="range" min="0" max="${max}" step="0.1" value="${value}" ${attr} aria-label="${escapeHtml(label)} volume">` +
            `<span class="v">${Number(value).toFixed(1)}</span></div>`;
    }

    function renderRemix() {
        const panel = $('remix');
        panel.classList.toggle('hidden', !remix);
        if (!remix) {
            panel.innerHTML = '';
            return;
        }
        panel.innerHTML = `<div class="row"><b>Remix ${escapeHtml(remix.song)}</b>` +
            '<a data-remix-close="1">close</a></div>' +
            remix.tracks.map((t, i) => {
                const key = trackKey(t, i);
                return sliderRow(key, `data-vol="${escapeHtml(key)}"`, remix.volumes[key], 2);
            }).join('') +
            sliderRow('Overall', 'data-global="1"', remix.global, 3) +
            '<div class="row"><span class="small">Replaces the mix of this recording</span>' +
            '<button type="button" class="primary" data-render="1">Mix</button></div>';
    }

    function onInput(event) {
        const el = event.target;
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
            value.textContent = parseFloat(el.value).toFixed(1);
        }
    }

    async function renderMix() {
        if (!remix) {
            return;
        }
        showNote('Mixing ' + remix.song + '…');
        const data = await postJSON('/api/mix/render', {
            filename: remix.file,
            track_volumes: remix.volumes,
            global_volume: remix.global,
        });
        if (data) {
            showNote('Mix saved: ' + data.output_file);
            togglePlay('mix:' + data.output_file, data.stream_url + '?t=' + Date.now());
            await load();
        }
    }

    function closeRemix() {
        remix = null;
        renderRemix();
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
                throw new Error(data.error || 'Request failed');
            }
            return data;
        } catch (e) {
            showNote(e.message);
            return null;
        }
    }

    async function loadBacking() {
        try {
            const response = await fetch('/api/backingtracks', { cache: 'no-store' });
            const data = await response.json();
            backingTracks = data.backingtracks || [];
        } catch (e) {
            backingTracks = [];
        }
        renderBacking();
    }

    function renderBacking() {
        $('backing-list').innerHTML = backingTracks.length
            ? backingTracks.map(bt => `<div class="row sub"><span><button type="button" class="play" ` +
                `data-play="bt:${escapeHtml(bt.name)}" data-url="${escapeHtml(bt.stream_url)}" aria-label="Play">▶</button> ` +
                `<a data-select="${escapeHtml(bt.name)}" title="Play it with REC">${escapeHtml(bt.name)}</a>` +
                `${bt.is_selected ? ' ✓' : ''}</span>` +
                `<span class="acts"><a class="del" data-trash-backing="${escapeHtml(bt.name)}" title="Move to the trash">delete</a></span></div>`).join('')
            : '<div class="row sub">No backing track yet: use a recording, or add files to the backing tracks folder</div>';
        renderPlayButtons();
    }

    async function trashBacking(name) {
        if (playing === 'bt:' + name) {
            stopPlayer();
        }
        const data = await postJSON('/api/backingtracks/trash', { name });
        if (data) {
            const first = (data.files || [])[0] || '';
            const folder = first.slice(0, first.lastIndexOf('/'));
            showNote(`Moved ${name} to the trash${folder ? ' (' + folder + ')' : ''}`);
            await loadBacking();
        }
    }

    async function convertRecording(file) {
        const data = await postJSON('/api/backingtracks/convert', { recording_name: file });
        if (data) {
            showNote(`${file} added to the backing tracks`);
            await loadBacking();
        }
    }

    // Plays a file from this computer: uploaded to the server's temp folder.
    async function playLocalFile(file) {
        const form = new FormData();
        form.append('audio_file', file);
        try {
            const response = await fetch('/api/upload-local-file', { method: 'POST', body: form });
            const data = await response.json();
            if (!data.success) {
                throw new Error(data.error || 'Upload failed');
            }
            togglePlay('local:' + data.file_name, '/api/backingtrack/' + encodeURIComponent(data.file_name));
        } catch (e) {
            showNote('Could not play the file: ' + e.message);
        }
    }

    function onClick(event) {
        const target = event.target;
        const play = target.closest('[data-play]');
        if (play) {
            togglePlay(play.dataset.play, play.dataset.url);
            return;
        }
        const remixOpen = target.closest('[data-remix]');
        if (remixOpen) {
            event.preventDefault();
            openRemix(remixOpen.dataset.remix);
            return;
        }
        if (target.closest('[data-render]')) {
            renderMix();
            return;
        }
        if (target.closest('[data-remix-close]')) {
            closeRemix();
            return;
        }
        const select = target.closest('[data-select]');
        if (select) {
            event.preventDefault();
            postJSON('/api/backingtracks/select', { name: select.dataset.select }).then(loadBacking);
            return;
        }
        const trash = target.closest('[data-trash-backing]');
        if (trash) {
            event.preventDefault();
            trashBacking(trash.dataset.trashBacking);
            return;
        }
        const convert = target.closest('[data-convert]');
        if (convert) {
            event.preventDefault();
            convertRecording(convert.dataset.convert);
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
        $('search').addEventListener('input', render);
        $('sort').addEventListener('change', render);
        $('local-file').addEventListener('change', e => {
            const file = e.target.files && e.target.files[0];
            if (file) {
                playLocalFile(file);
            }
        });
        ['play', 'pause', 'ended'].forEach(name => player.addEventListener(name, renderPlayButtons));
        Promise.all([load(), loadBacking()]).then(() => {
            // "manage ›" on the Record page links to #backing; the browser jumped
            // there before the lists were in, and the recordings pushed it down.
            if (window.location.hash === '#backing') {
                $('backing').scrollIntoView();
            }
        });
    }

    init();
})();
