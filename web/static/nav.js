// While JamCapture records, "Record" in the menu of the other pages says so,
// and leads back to STOP.
(function () {
    'use strict';

    const tr = window.JCText;

    const POLL_MS = 3000;
    const TEXTS = { RECORDING: 'Recording', READY: 'Waiting', ERROR: 'Stopped' };
    const TITLES = { RECORDING: 'Back to the recording, to stop it', READY: 'Back to the recording, to stop it', ERROR: 'The recording stopped: see why' };
    const link = document.querySelector('.menu a[href="/"]');
    let timer = null;

    async function poll() {
        clearTimeout(timer);
        if (!document.hidden) {
            try {
                const status = (await (await fetch('/status')).json()).status;
                link.querySelector('span').textContent = tr(TEXTS[status] || 'Record');
                link.title = tr(TITLES[status] || '');
                link.classList.toggle('live', !!TEXTS[status]);
            } catch (e) {
                // Keep the last known state.
            }
        }
        clearTimeout(timer);
        timer = setTimeout(poll, POLL_MS);
    }

    if (link) {
        document.addEventListener('visibilitychange', poll);
        poll();
    }
})();
