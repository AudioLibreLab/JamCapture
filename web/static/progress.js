// The line under the song being played: a button to play from the start,
// elapsed time, a bar to move in the song, total time. Shared by the Record, Recordings and Practice pages.
(function () {
    'use strict';

    const tr = window.JCText;

    function formatTime(seconds) {
        seconds = Math.floor(seconds);
        const h = Math.floor(seconds / 3600);
        const m = Math.floor((seconds % 3600) / 60);
        const s = String(seconds % 60).padStart(2, '0');
        return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
    }

    // Follows an <audio> element; show(row) puts the line under that row,
    // show(null) takes it away. A page with more to do gives its own restart()
    // and seek(seconds).
    window.JCProgress = function (player, does = {}) {
        const line = document.createElement('div');
        line.classList.add('progress');
        const restart = document.createElement('button');
        restart.setAttribute('type', 'button');
        restart.setAttribute('title', tr('Play from the start'));
        restart.setAttribute('aria-label', tr('Play from the start'));
        restart.textContent = '⏮\uFE0E'; // as text, not as an emoji
        const elapsed = document.createElement('span');
        const bar = document.createElement('input');
        bar.setAttribute('type', 'range');
        bar.setAttribute('min', '0');
        bar.setAttribute('step', 'any');
        bar.setAttribute('aria-label', tr('Position in the song'));
        const total = document.createElement('span');
        line.append(restart, elapsed, bar, total);
        let current = null;

        function update() {
            const known = isFinite(player.duration) && player.duration > 0;
            bar.disabled = !known;
            bar.max = known ? player.duration : 1;
            bar.value = known ? player.currentTime : 0;
            elapsed.textContent = formatTime(player.currentTime || 0);
            total.textContent = known ? formatTime(player.duration) : '–:––';
        }

        restart.addEventListener('click', () => {
            if (does.restart) {
                does.restart();
            } else {
                // A backing track with a loop starts at its first marker.
                player.currentTime = player.startPoint ? player.startPoint() : 0;
                // A song just removed cannot play: the page has already said so.
                player.play().catch(() => {});
            }
            update();
        });
        bar.addEventListener('input', () => {
            if (does.seek) {
                does.seek(Number(bar.value));
            } else {
                player.currentTime = Number(bar.value);
            }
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
