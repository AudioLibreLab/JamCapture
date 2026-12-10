// JamCapture theme (light/dark) and music style switches. Loaded in <head> so
// the saved choices apply before the page paints. "auto" follows the browser preference.
(function () {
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
    const STYLES = ['classic', 'jazzy', 'funky'];
    const STYLE_LABELS = { classic: 'Classic', jazzy: 'Jazzy', funky: 'Funky' };
    // Drawn for JamCapture, in the colours of the page: a note, a vinyl with
    // notes, a vinyl on a starburst.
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
            button.title = LABELS[mode];
            button.setAttribute('aria-label', LABELS[mode]);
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
        const renderStyle = () => {
            styleButton.innerHTML = STYLE_ICONS[style];
            styleButton.title = 'Style: ' + STYLE_LABELS[style];
            styleButton.setAttribute('aria-label', 'Style: ' + STYLE_LABELS[style]);
        };
        styleButton.addEventListener('click', () => {
            style = STYLES[(STYLES.indexOf(style) + 1) % STYLES.length];
            try {
                localStorage.setItem(STYLE_KEY, style);
            } catch (e) {
                // Private browsing: the choice lasts for this page only.
            }
            applyStyle(style);
            renderStyle();
        });
        renderStyle();
        header.appendChild(styleButton);
        header.appendChild(button);
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', addToggle);
    } else {
        addToggle();
    }
})();
