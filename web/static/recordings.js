// JamCapture Recordings page: every song, newest first, with the takes
// split from it. Play, download, delete (to the trash folder, no undo).
(function () {
    'use strict';

    const SEARCH_FROM = 11; // search and sort only past 10 songs
    const NOTE_MS = 6000;

    const $ = id => document.getElementById(id);
    const player = $('player');

    let recordings = [];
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
        return `<div class="row${sub ? ' sub' : ''}"><span>${play}<span>${escapeHtml(label)}</span>` +
            (sub ? '' : ` <span class="date">${escapeHtml(formatDate(r.mod_time))}</span>`) + '</span>' +
            `<span class="acts">${download}` +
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

    function togglePlay(file) {
        if (playing === file && !player.paused) {
            player.pause();
        } else {
            if (playing !== file) {
                player.src = '/api/recording/' + encodeURIComponent(file);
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

    function onClick(event) {
        const target = event.target;
        const play = target.closest('[data-play]');
        if (play) {
            togglePlay(play.dataset.play);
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
        $('search').addEventListener('input', render);
        $('sort').addEventListener('change', render);
        ['play', 'pause', 'ended'].forEach(name => player.addEventListener(name, renderPlayButtons));
        load();
    }

    init();
})();
