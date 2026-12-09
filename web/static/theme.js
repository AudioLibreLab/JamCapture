// JamCapture theme (light/dark) and music style switches. Loaded in <head> so the saved theme applies
// before the page paints. "auto" follows the browser preference.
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
            styleButton.textContent = '♪ ' + STYLE_LABELS[style];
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
