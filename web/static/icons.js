// The icon buttons of a recording, shared by the Record and Recordings pages:
// download, remix, backing track on/off, delete. One set of shapes; each music
// style sets the line and the colours (jc.css). The pages handle the clicks,
// through the data- attributes.
window.JCIcons = (function () {
    'use strict';

    const tr = window.JCText;

    const svg = shapes => '<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">' + shapes + '</svg>';
    const DOWNLOAD = svg('<path d="M12 4v11M7.5 10.5L12 15l4.5-4.5M4.5 19.5h15"/>');
    const REMIX = svg('<path d="M6 4v9M6 17v3M12 4v3M12 11v9M18 4v7M18 15v5"/>' +
        '<circle cx="6" cy="15" r="2"/><circle cx="12" cy="9" r="2"/><circle cx="18" cy="13" r="2"/>');
    // A vinyl record: an outline when off, a filled disc when on.
    const VINYL = svg('<circle class="disc" cx="12" cy="12" r="9"/><circle class="label" cx="12" cy="12" r="3.5"/>' +
        '<circle class="hole" cx="12" cy="12" r=".6"/>');
    const DELETE = svg('<path d="M4.5 7h15M9.5 7V4.5h5V7M6.5 7l1 13h9l1-13M10.5 11v5.5M13.5 11v5.5"/>');

    function escapeHtml(text) {
        const map = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
        return (text == null ? '' : String(text)).replace(/[&<>"']/g, c => map[c]);
    }

    const named = text => `title="${text}" aria-label="${text}"`;
    const link = (href, text, icon, extra) => `<a class="icon" href="${href}" ${named(text)}${extra || ''}>${icon}</a>`;
    const button = (attr, value, text, icon, cls, extra) =>
        `<button type="button" class="icon${cls || ''}" data-${attr}="${escapeHtml(value)}" ${named(text)}${extra || ''}>${icon}</button>`;

    // r: { name, mixed, mkv } from /api/recordings. options.backing: the file
    // names of the backing tracks; options.remixLink: remix on the Recordings page;
    // options.mixing: its mixer is open.
    function actions(r, options) {
        const file = r.mixed || r.mkv;
        let html = file ? link('/api/files/download/' + encodeURIComponent(file), tr('Download'), DOWNLOAD, ' download') : '';
        if (r.mkv) {
            html += options.remixLink
                ? link('/recordings?remix=' + encodeURIComponent(r.mkv), tr('Remix'), REMIX)
                : button('remix', r.mkv, options.mixing ? tr('Close the mixer') : tr('Remix'), REMIX, options.mixing ? ' on' : '',
                    ` aria-expanded="${options.mixing ? 'true' : 'false'}"`);
        }
        if (r.mixed && options.backing.has(r.mixed)) {
            html += button('backing-off', r.mixed, tr('Remove from backing tracks'), VINYL, ' on', ' aria-pressed="true"');
        } else if (file) {
            html += button(r.mixed ? 'backing-on' : 'backing-nomix', r.mixed || r.name,
                tr('Use as backing track'), VINYL, '', ' aria-pressed="false"');
        }
        return html + button('delete', r.name, tr('Delete'), DELETE, ' del');
    }

    // A file added to the backing tracks: one until deleted. Its disc is not a
    // switch: a click says why.
    function addedActions(bt) {
        return link('/api/backingtracks/download/' + encodeURIComponent(bt.name), tr('Download'), DOWNLOAD, ' download') +
            button('backing-added', bt.name, addedText(), VINYL, ' added') +
            button('trash-backing', bt.name, tr('Delete'), DELETE, ' del');
    }

    const addedText = () => tr('Imported backing track: it can’t be switched off, only deleted.');

    return { actions, addedActions, addedText };
})();
