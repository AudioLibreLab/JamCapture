// JamCapture theme switch. Loaded in <head> so the saved theme applies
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
        header.appendChild(button);
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', addToggle);
    } else {
        addToggle();
    }
})();
