// While JamCapture records, "Record" in the menu of the other pages says so,
// and leads back to STOP.
(function () {
    'use strict';

    const POLL_MS = 3000;
    const TEXTS = { RECORDING: 'Recording', READY: 'Waiting' };
    const link = document.querySelector('.nav a[href="/"]');
    let timer = null;

    async function poll() {
        clearTimeout(timer);
        if (!document.hidden) {
            try {
                const status = (await (await fetch('/status')).json()).status;
                link.textContent = TEXTS[status] || 'Record';
                link.title = TEXTS[status] ? 'Back to the recording, to stop it' : '';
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
