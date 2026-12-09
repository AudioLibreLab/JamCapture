// Settings page: profiles, backing sources, adding a source, general settings.
// Calls the same endpoints as the former Configuration page.
(function () {
    'use strict';

    const $ = id => document.getElementById(id);
    const NOTE_MS = 6000;

    let profiles = [];       // [{ name, config, error }]
    let activeProfile = '';
    let openProfile;         // name whose channels are shown; the active one at first
    let sources = [];
    let playing = [];        // apps playing now, for "Add a source"
    let noteTimer = null;

    function escapeHtml(value) {
        return String(value === undefined || value === null ? '' : value)
            .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
    }

    function showNote(text) {
        const note = $('note');
        note.textContent = text;
        note.classList.remove('hidden');
        clearTimeout(noteTimer);
        noteTimer = setTimeout(() => note.classList.add('hidden'), NOTE_MS);
    }

    async function getJSON(url) {
        const response = await fetch(url, { cache: 'no-store' });
        return response.json();
    }

    // POSTs a form; returns the answer when it succeeded, null after showing the error.
    async function postForm(url, fields) {
        try {
            const response = await fetch(url, { method: 'POST', body: new URLSearchParams(fields) });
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

    // ===== profiles =====

    async function loadProfiles() {
        try {
            const [list, active] = await Promise.all([getJSON('/config/profiles'), getJSON('/config/active')]);
            activeProfile = active.active_profile || '';
            if (openProfile === undefined) {
                openProfile = activeProfile;
            }
            const names = list.profiles || [];
            profiles = await Promise.all(names.map(async name => {
                try {
                    const data = await getJSON('/config/details/' + encodeURIComponent(name));
                    return data.config ? { name, config: data.config } : { name, error: data.error || 'Cannot read this profile' };
                } catch (e) {
                    return { name, error: e.message };
                }
            }));
        } catch (e) {
            profiles = [];
            showNote('Cannot load the profiles: ' + e.message);
        }
        renderProfiles();
    }

    function channelLine(c) {
        let from = '';
        if (c.role === 'backing') {
            from = 'backing sources';
        } else if (Array.isArray(c.match) && c.match.length) {
            from = 'recognised live: ' + c.match.join(', ');
        } else if (Array.isArray(c.sources)) {
            from = c.sources.join(', ');
        }
        return `<b>${escapeHtml(c.name)}</b> · ${escapeHtml(c.role || c.type)} · ${escapeHtml(from)}` +
            ` · volume ${escapeHtml(c.volume)} · delay ${escapeHtml(c.delay)} ms`;
    }

    function profileHtml(p) {
        const isActive = p.name === activeProfile;
        const action = isActive
            ? '<span class="ok">✓ active</span>'
            : `<a data-activate="${escapeHtml(p.name)}">activate</a>`;
        let detail = '';
        if (p.error) {
            detail = `<div class="row sub detail-row err">${escapeHtml(p.error)}</div>`;
        } else if (openProfile === p.name) {
            const cfg = p.config;
            detail = `<div class="row sub detail-row">${(cfg.channels || []).map(channelLine).join('<br>')}` +
                `<br>${escapeHtml(cfg.format)} · ${escapeHtml(cfg.sample_rate)} Hz · into ${escapeHtml(cfg.output_dir)}</div>`;
        }
        const n = p.config ? (p.config.channels || []).length : 0;
        const count = p.config ? ` <span class="date">${n} channel${n === 1 ? '' : 's'}</span>` : '';
        return `<div class="row"><span><a data-details="${escapeHtml(p.name)}">${escapeHtml(p.name)}</a>${count}</span>` +
            `<span class="acts">${action}</span></div>${detail}`;
    }

    function renderProfiles() {
        const list = profiles.slice().sort((a, b) =>
            (b.name === activeProfile) - (a.name === activeProfile) || a.name.localeCompare(b.name));
        $('profiles').innerHTML = list.length
            ? list.map(profileHtml).join('')
            : '<div class="row sub">No profile found</div>';
    }

    async function activate(name) {
        if (await postForm('/config/select', { profile: name })) {
            showNote('Profile ' + name + ' active');
            await loadProfiles();
        }
    }

    // ===== backing sources =====

    async function loadSources() {
        let failed = '';
        try {
            const data = await getJSON('/api/backing-sources');
            if (data.success === false) {
                throw new Error(data.error || 'Cannot list the backing sources');
            }
            sources = data.sources || [];
        } catch (e) {
            sources = [];
            failed = e.message;
            showNote(failed);
        }
        $('sources').innerHTML = failed
            ? `<div class="row sub err">${escapeHtml(failed)}</div>`
            : sources.length
            ? sources.map(s => `<div class="row sub"><label><input type="checkbox" data-source="${escapeHtml(s.id)}"` +
                `${s.enabled ? ' checked' : ''}> ${escapeHtml(s.name)}${sourceLabel(s)}</label>` +
                `${s.playing ? '<span class="ok">playing</span>' : ''}</div>`).join('')
            : '<div class="row sub">No backing source</div>';
    }

    function sourceLabel(s) {
        if (s.custom) {
            return ' <span class="date">custom</span>';
        }
        return s.verified ? ''
            : ' <span class="date" title="Not yet checked on a real stream: JamCapture still tries to recognise this app">unverified</span>';
    }

    // Saves what the box shows (the browser has already flipped it); the box
    // stays disabled until the server answers, so quick clicks cannot cross.
    async function toggleSource(id, box) {
        box.disabled = true;
        await postForm('/api/backing-sources/toggle', { id, enabled: box.checked ? 'true' : 'false' });
        await loadSources();
        box.disabled = false;
    }

    // ===== add a source =====

    async function loadPlaying() {
        try {
            const data = await getJSON('/api/sources/playing');
            playing = data.success ? (data.sources || []) : [];
        } catch (e) {
            playing = [];
        }
        $('source-pick').innerHTML = playing.length
            ? playing.map((p, i) => `<option value="${i}">${p.running ? '● ' : ''}${escapeHtml(p.name)}` +
                `${p.known_as ? ' (already: ' + escapeHtml(p.known_as) + ')' : ''}</option>`).join('')
            : '<option value="">No app playing: start it, then refresh</option>';
        $('source-pick').value = playing.length ? '0' : '';
        $('add-source').disabled = !playing.length;
        pickChanged();
    }

    function picked() {
        const value = $('source-pick').value;
        return value === '' ? null : playing[Number(value)] || null;
    }

    function pickChanged() {
        const source = picked();
        $('source-name').value = source ? source.name : '';
        $('source-hint').textContent = source ? 'Recognised by ' + source.suggested_match : '';
        // A JACK client is usually an instrument (Carla), an app a backing source
        $('source-role').value = source && source.jack ? 'instrument' : 'backing';
        roleChanged();
    }

    function roleChanged() {
        $('source-to-profile-row').classList.toggle('hidden', $('source-role').value !== 'instrument');
    }

    async function addSource() {
        const source = picked();
        if (!source) {
            showNote('Start the app, refresh the list and pick it.');
            return;
        }
        const role = $('source-role').value;
        const name = $('source-name').value.trim() || source.name;
        const data = await postForm('/api/sources/add', {
            name,
            role,
            match: source.suggested_match,
            add_to_profile: role === 'instrument' && $('source-to-profile').checked ? 'true' : 'false',
        });
        if (data) {
            showNote(name + ' added');
            await Promise.all([loadSources(), loadPlaying(), loadProfiles()]);
        }
    }

    // ===== general =====

    async function loadGlobals() {
        try {
            const data = await getJSON('/api/config/globals');
            $('audio-player').value = data.audio_player || '';
            $('folders').innerHTML =
                `<div class="row sub"><span>Recordings folder</span><code>${escapeHtml(data.recordings_directory)}</code></div>` +
                `<div class="row sub"><span>Backing tracks folder</span><code>${escapeHtml(data.backingtracks_directory)}</code></div>`;
        } catch (e) {
            $('folders').innerHTML = '';
        }
    }

    async function savePlayer() {
        if (await postForm('/api/config/globals', { audio_player: $('audio-player').value.trim() })) {
            showNote('Audio player saved');
        }
    }

    // ===== events =====

    function onClick(event) {
        const target = event.target;
        const activateLink = target.closest('[data-activate]');
        if (activateLink) {
            event.preventDefault();
            activate(activateLink.dataset.activate);
            return;
        }
        const details = target.closest('[data-details]');
        if (details) {
            event.preventDefault();
            openProfile = openProfile === details.dataset.details ? null : details.dataset.details;
            renderProfiles();
            return;
        }
        const source = target.closest('[data-source]');
        if (source) {
            toggleSource(source.dataset.source, source);
            return;
        }
        if (target.closest('#save-player')) {
            savePlayer();
        } else if (target.closest('#add-source')) {
            addSource();
        } else if (target.closest('#refresh-playing')) {
            loadPlaying();
        }
    }

    document.addEventListener('click', onClick);
    $('source-pick').addEventListener('change', pickChanged);
    $('source-role').addEventListener('change', roleChanged);
    loadProfiles();
    loadSources();
    loadPlaying();
    loadGlobals();
})();
