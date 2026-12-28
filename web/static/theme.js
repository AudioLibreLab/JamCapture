// JamCapture theme (light/dark) and music style switches. Loaded in <head> so
// the saved choices apply before the page paints. "auto" follows the browser preference.
(function () {
    const tr = window.JCText;
    const KEY = 'jamcapture-theme';
    const MODES = ['auto', 'light', 'dark'];
    const ICONS = { auto: '🌗', light: '☀️', dark: '🌙' };
    const LABELS = { auto: 'Theme: auto', light: 'Theme: light', dark: 'Theme: dark' };

    function load() {
        try {
            const mode = localStorage.getItem(KEY);
            return MODES.includes(mode) ? mode : 'auto';
        } catch (e) {
            return 'auto';
        }
    }

    function save(mode) {
        try {
            localStorage.setItem(KEY, mode);
        } catch (e) {
            // Private browsing: the choice lasts for this page only.
        }
    }

    function apply(mode) {
        if (mode === 'auto') {
            document.documentElement.removeAttribute('data-theme');
        } else {
            document.documentElement.setAttribute('data-theme', mode);
        }
    }

    let mode = load();
    apply(mode);

    // Music style (issue #16): classic is the default and sets no attribute.
    const STYLE_KEY = 'jamcapture-style';
    const STYLES = ['classic', 'jazzy', 'funky', 'bluesy', 'hiphop', 'electro'];
    const STYLE_LABELS = { classic: 'Classic', jazzy: 'Jazzy', funky: 'Funky',
        bluesy: 'Bluesy', hiphop: 'Hip-hop', electro: 'Electro' };
    // Drawn for JamCapture, in the colours of the page: a note, a vinyl with
    // notes, a vinyl on a starburst, a guitar, a boombox, a sound wave.
    const svg = shapes => '<svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">' + shapes + '</svg>';
    const vinyl = (x, y, r) =>
        `<circle cx="${x}" cy="${y}" r="${r}" fill="var(--text)"/>` +
        `<circle cx="${x}" cy="${y}" r="${r * 0.7}" fill="none" stroke="var(--bg)" stroke-width=".7" opacity=".6"/>` +
        `<circle cx="${x}" cy="${y}" r="${r * 0.4}" fill="var(--blue)"/>` +
        `<circle cx="${x}" cy="${y}" r="${r * 0.12}" fill="var(--bg)"/>`;
    const NOTES = '<path d="M14.5 11V3.2L21.5 1.5V9.3" fill="none" stroke-width="1.8" stroke-linejoin="round"/>' +
        '<ellipse cx="12.9" cy="11.2" rx="2.1" ry="1.6"/><ellipse cx="19.9" cy="9.5" rx="2.1" ry="1.6"/>';
    const STYLE_ICONS = {
        classic: svg('<path d="M10 17.5V4c.6 3.2 6.5 3.6 5.5 8.5" fill="none" stroke="currentColor" ' +
            'stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>' +
            '<ellipse cx="7.4" cy="17.8" rx="3" ry="2.3" fill="currentColor"/>'),
        jazzy: svg(vinyl(9, 15, 8.5) +
            '<g fill="var(--bg)" stroke="var(--bg)" stroke-width="3">' + NOTES.replace('stroke-width="1.8"', 'stroke-width="4"') + '</g>' +
            '<g fill="var(--blue)" stroke="var(--blue)" stroke-width="0">' + NOTES + '</g>'),
        funky: svg('<path fill="var(--blue)" d="M12.0 0.2L14.2 3.7L17.9 1.8L18.1 5.9L22.2 6.1L20.3 9.8L23.8 12.0L20.3 14.2L22.2 17.9L18.1 18.1L17.9 22.2L14.2 20.3L12.0 23.8L9.8 20.3L6.1 22.2L5.9 18.1L1.8 17.9L3.7 14.2L0.2 12.0L3.7 9.8L1.8 6.1L5.9 5.9L6.1 1.8L9.8 3.7z"/>' + vinyl(12, 12, 7)),
        bluesy: svg('<g transform="rotate(45 12 12)" stroke="var(--text)" stroke-width="1.6" stroke-linejoin="round">' +
            '<path d="M12 1v11" stroke-width="2.4"/><path fill="var(--blue)" d="M9.2 10.5c-2 .4-2.2 2.6-1.2 4-2.6 1.5-2.4 7.5 4 7.5' +
            's6.6-6 4-7.5c1-1.4.8-3.6-1.2-4z"/></g><circle cx="9" cy="15" r="1.5" fill="var(--bg)"/>'),
        hiphop: svg('<g fill="none" stroke="var(--text)" stroke-width="1.8"><rect x="1.5" y="7" width="21" height="13" rx="1.5"/>' +
            '<path d="M6 7V3.5h12V7"/></g><g fill="var(--blue)"><circle cx="7" cy="14" r="3.4"/><circle cx="17" cy="14" r="3.4"/></g>' +
            '<g fill="var(--bg)"><circle cx="7" cy="14" r="1.1"/><circle cx="17" cy="14" r="1.1"/></g>'),
        electro: svg('<path d="M1.5 12h3l2-7 3.5 14 3.5-16 3.5 13 2-4h3.5" fill="none" stroke="var(--blue)" ' +
            'stroke-width="1.9" stroke-linejoin="round"/>'),
    };

    function loadStyle() {
        try {
            const style = localStorage.getItem(STYLE_KEY);
            return STYLES.includes(style) ? style : 'classic';
        } catch (e) {
            return 'classic';
        }
    }

    function applyStyle(name) {
        if (name === 'classic') {
            document.documentElement.removeAttribute('data-style');
        } else {
            document.documentElement.setAttribute('data-style', name);
        }
    }

    let style = loadStyle();
    applyStyle(style);

    function addToggle() {
        const header = document.querySelector('.nav-header');
        if (!header || header.querySelector('.theme-toggle')) {
            return;
        }
        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'theme-toggle';
        const render = () => {
            button.textContent = ICONS[mode];
            button.title = tr(LABELS[mode]);
            button.setAttribute('aria-label', tr(LABELS[mode]));
        };
        button.addEventListener('click', () => {
            mode = MODES[(MODES.indexOf(mode) + 1) % MODES.length];
            save(mode);
            apply(mode);
            render();
        });
        render();

        const styleButton = document.createElement('button');
        styleButton.type = 'button';
        styleButton.className = 'style-toggle';
        styleButton.setAttribute('aria-haspopup', 'menu');
        const menu = document.createElement('div');
        menu.className = 'style-menu';
        menu.setAttribute('role', 'menu');
        menu.setAttribute('aria-label', tr('Style'));
        const openMenu = open => {
            menu.hidden = !open;
            styleButton.setAttribute('aria-expanded', open ? 'true' : 'false');
        };
        const items = STYLES.map(name => {
            const item = document.createElement('button');
            item.type = 'button';
            item.dataset.style = name;
            item.setAttribute('role', 'menuitemradio');
            item.innerHTML = STYLE_ICONS[name] + `<span>${STYLE_LABELS[name]}</span>`;
            item.addEventListener('click', () => {
                style = name;
                try {
                    localStorage.setItem(STYLE_KEY, style);
                } catch (e) {
                    // Private browsing: the choice lasts for this page only.
                }
                applyStyle(style);
                renderStyle();
                openMenu(false);
                styleButton.focus();
            });
            menu.appendChild(item);
            return item;
        });
        const renderStyle = () => {
            styleButton.innerHTML = STYLE_ICONS[style];
            styleButton.title = tr('Style: {name}', { name: STYLE_LABELS[style] });
            styleButton.setAttribute('aria-label', tr('Style: {name}', { name: STYLE_LABELS[style] }));
            items.forEach(item => item.setAttribute('aria-checked', item.dataset.style === style ? 'true' : 'false'));
        };
        styleButton.addEventListener('click', () => {
            openMenu(menu.hidden);
            if (!menu.hidden) {
                items[STYLES.indexOf(style)].focus();
            }
        });
        menu.addEventListener('keydown', event => {
            // Space chooses here: on the Record page it would start a recording.
            event.stopPropagation();
            const at = items.indexOf(event.target);
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                items[(at + (event.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length].focus();
            } else if (event.key === 'Escape' || event.key === 'Tab') { // Tab goes on from the button
                openMenu(false);
                styleButton.focus();
            }
        });
        document.addEventListener('click', event => {
            if (!menu.contains(event.target) && !styleButton.contains(event.target)) {
                openMenu(false);
            }
        });
        openMenu(false);
        renderStyle();
        header.appendChild(styleButton);
        header.appendChild(button);
        header.appendChild(menu);
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', addToggle);
    } else {
        addToggle();
    }
})();
