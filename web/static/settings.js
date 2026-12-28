// Settings page: profiles, backing sources, adding a source, folders.
// Calls the same endpoints as the former Configuration page.
(function () {
    'use strict';

    const tr = window.JCText;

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
                throw new Error(tr.message(data.error) || tr('Request failed'));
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
                    return data.config ? { name, config: data.config } : { name, error: tr.message(data.error) || tr('Cannot read this profile') };
                } catch (e) {
                    return { name, error: e.message };
                }
            }));
        } catch (e) {
            profiles = [];
            showNote(tr('Cannot load the profiles: {why}', { why: e.message }));
        }
        renderProfiles();
    }

    // "alsa_input.usb-BEHRINGER_XR18_production_03-00.pro-input-0:capture_AUX0"
    // -> "BEHRINGER XR18 · AUX0". Other names are kept as they are.
    function shortPort(port) {
        const m = /^alsa_(?:input|output)\.(?:usb-)?([^:]+):(?:capture_|playback_)?(.+)$/.exec(port);
        if (!m) {
            return port;
        }
        const words = [];
        for (const word of m[1].split('_')) {
            if (!word || /^(usb|production)$/i.test(word) || /[-.]/.test(word)) {
                break;
            }
            words.push(word);
        }
        return (words.length ? words.join(' ') + ' · ' : '') + m[2];
    }

    // A folded line per channel: name and short input; unfolded, the details.
    // label: its name, short.
    function channelRow(c, label) {
        let from;
        let full; // HTML
        if (c.role === 'backing') {
            from = tr('backing sources');
            full = escapeHtml(from);
        } else if (Array.isArray(c.match) && c.match.length) {
            from = tr('app: {names}', { names: c.match.join(', ') });
            full = escapeHtml(from);
        } else {
            const ports = Array.isArray(c.sources) ? c.sources : [];
            // "XR18 · AUX16 + XR18 · AUX17" -> "XR18 · AUX16 + AUX17"
            let device = null;
            from = ports.map(shortPort).map(p => {
                const at = p.lastIndexOf(' · ');
                const dev = at < 0 ? '' : p.slice(0, at);
                const same = dev && dev === device;
                device = dev;
                return same ? p.slice(at + 3) : p;
            }).join(' + ');
            if (/^(FL|FR|MONO)( \+ (FL|FR))*$/.test(from)) {
                from = ''; // left and right of the only input: nothing to tell apart
            }
            full = ports.map(escapeHtml).join('<br>');
        }
        return `<details class="chan"><summary><span class="chan-name" title="${escapeHtml(c.name)}">${escapeHtml(label)}</span>` +
            `<span class="chan-from">${escapeHtml(from)}</span></summary>` +
            '<div class="chan-info">' +
            (label === c.name ? '' : `<span>${tr('Name')}</span><span>${escapeHtml(c.name)}</span>`) +
            `<span>${tr('Input')}</span><span class="chan-full">${full}</span>` +
            `<span>${tr('Volume')}</span><span>${escapeHtml(c.volume)}</span>` +
            `<span>${tr('Delay')}</span><span>${escapeHtml(c.delay || 0)} ms</span>` +
            `<span>${tr('Role')}</span><span>${escapeHtml(tr(c.role || c.type))}</span></div></details>`;
    }

    function profileHtml(p) {
        const isActive = p.name === activeProfile;
        const action = isActive
            ? `<span class="ok">✓ ${tr('active')}</span>`
            : `<a data-activate="${escapeHtml(p.name)}">${tr('activate')}</a>`;
        let detail = '';
        if (p.error) {
            detail = `<div class="row sub detail-row err">${escapeHtml(p.error)}</div>`;
        } else if (openProfile === p.name) {
            const channels = p.config.channels || [];
            const labels = window.JCNames.inputs(channels.map(c => c.name));
            detail = `<div class="row sub detail-row"><div class="chans">${channels.map((c, i) => channelRow(c, labels[i])).join('')}</div></div>`;
        }
        const n = p.config ? (p.config.channels || []).length : 0;
        const count = p.config ? ` <span class="date">${n === 1 ? tr('{n} channel', { n }) : tr('{n} channels', { n })}</span>` : '';
        return `<div class="row"><span><a data-details="${escapeHtml(p.name)}">${escapeHtml(window.JCNames.profile(p.name))}</a>${count}</span>` +
            `<span class="acts">${action}</span></div>${detail}`;
    }

    function renderProfiles() {
        const list = profiles.slice().sort((a, b) =>
            (b.name === activeProfile) - (a.name === activeProfile) || a.name.localeCompare(b.name));
        $('profiles').innerHTML = list.length
            ? list.map(profileHtml).join('')
            : `<div class="row sub">${tr('No profile found')}</div>`;
        const shown = list.find(p => p.config && p.name === openProfile) || list.find(p => p.config);
        $('format').textContent = shown
            ? `${shown.config.format} · ${shown.config.sample_rate} Hz · ${tr('into {folder}', { folder: shown.config.output_dir })}` : '';
    }

    async function activate(name) {
        if (await postForm('/config/select', { profile: name })) {
            showNote(tr('Profile {name} active', { name: window.JCNames.profile(name) }));
            await loadProfiles();
        }
    }

    // ===== backing sources =====

    async function loadSources() {
        let failed = '';
        try {
            const data = await getJSON('/api/backing-sources');
            if (data.success === false) {
                throw new Error(tr.message(data.error) || tr('Cannot list the backing sources'));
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
                `${s.playing ? `<span class="ok">${tr('playing')}</span>` : ''}</div>`).join('')
            : `<div class="row sub">${tr('No backing source')}</div>`;
    }

    function sourceLabel(s) {
        return s.custom ? ` <span class="date">${tr('custom')}</span>` : '';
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
                `${p.known_as ? ' ' + escapeHtml(tr('(already: {name})', { name: p.known_as })) : ''}</option>`).join('')
            : `<option value="">${tr('No app playing: start it, then refresh')}</option>`;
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
        $('source-hint').textContent = source ? tr('Recognised by {match}', { match: source.suggested_match }) : '';
        $('source-hint').classList.remove('err');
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
            showNote(tr('Start the app, refresh the list and pick it.'));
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
            showNote(tr('{name} added', { name }));
            await Promise.all([loadSources(), loadPlaying(), loadProfiles()]);
            $('source-hint').textContent = tr('{name} added', { name });
        } else {
            // The note is at the top of the page: say it next to Add too.
            $('source-hint').textContent = $('note').textContent;
            $('source-hint').classList.add('err');
        }
    }

    // ===== general =====

    async function loadGlobals() {
        try {
            const data = await getJSON('/api/config/globals');
            $('folders').innerHTML =
                `<div class="row sub"><span>${tr('Recordings folder')}</span><code class="path">${escapeHtml(data.recordings_directory)}</code></div>` +
                `<div class="row sub"><span>${tr('Backing tracks folder')}</span><code class="path">${escapeHtml(data.backingtracks_directory)}</code></div>`;
        } catch (e) {
            $('folders').innerHTML = '';
        }
    }

    // ===== language =====

    async function loadLanguage() {
        try {
            const data = await getJSON('/api/language');
            const system = data.languages.find(l => l.code === data.system);
            $('language').innerHTML = [{ code: '', name: tr('As the computer ({name})', { name: system.name }) }].concat(data.languages)
                .map(l => `<option value="${escapeHtml(l.code)}">${escapeHtml(l.name)}</option>`).join('');
            $('language').value = data.language;
        } catch (e) {
            $('language').disabled = true;
        }
    }

    // Saved by the server: the same the next time, and on the phone.
    async function chooseLanguage() {
        if (await postForm('/api/language', { language: $('language').value })) {
            window.location.reload();
        } else {
            loadLanguage(); // shows the one that is kept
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
        if (target.closest('#add-source')) {
            addSource();
        } else if (target.closest('#refresh-playing')) {
            loadPlaying();
        }
    }

    document.addEventListener('click', onClick);
    $('source-pick').addEventListener('change', pickChanged);
    $('source-role').addEventListener('change', roleChanged);
    $('language').addEventListener('change', chooseLanguage);
    loadLanguage();
    loadProfiles();
    loadSources();
    loadPlaying();
    loadGlobals();
})();
