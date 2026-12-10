// The line under the song being played: elapsed time, a bar to move in the
// song, total time. Shared by the Record and Recordings pages.
(function () {
    'use strict';

    function formatTime(seconds) {
        seconds = Math.floor(seconds);
        const h = Math.floor(seconds / 3600);
        const m = Math.floor((seconds % 3600) / 60);
        const s = String(seconds % 60).padStart(2, '0');
        return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
    }

    // Follows an <audio> element; show(row) puts the line under that row,
    // show(null) takes it away.
    window.JCProgress = function (player) {
        const line = document.createElement('div');
        line.classList.add('progress');
        const elapsed = document.createElement('span');
        const bar = document.createElement('input');
        bar.setAttribute('type', 'range');
        bar.setAttribute('min', '0');
        bar.setAttribute('step', 'any');
        bar.setAttribute('aria-label', 'Position in the song');
        const total = document.createElement('span');
        line.append(elapsed, bar, total);
        let current = null;

        function update() {
            const known = isFinite(player.duration) && player.duration > 0;
            bar.disabled = !known;
            bar.max = known ? player.duration : 1;
            bar.value = known ? player.currentTime : 0;
            elapsed.textContent = formatTime(player.currentTime || 0);
            total.textContent = known ? formatTime(player.duration) : '–:––';
        }

        bar.addEventListener('input', () => {
            player.currentTime = Number(bar.value);
            update();
        });
        ['loadedmetadata', 'durationchange', 'timeupdate', 'seeked', 'emptied'].forEach(name =>
            player.addEventListener(name, update));

        return {
            show(row) {
                if (current && current !== row) {
                    current.classList.remove('playing');
                    line.remove();
                }
                if (row && current !== row) {
                    row.classList.add('playing');
                    row.after(line);
                }
                current = row || null;
                update();
            },
        };
    };
})();
