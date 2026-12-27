// The picture of a track on the Practice page: outline, A and B, playback
// line. Drag across it to choose a passage, drag A or B to move it, click to
// play from there, wheel to zoom.
(function () {
    'use strict';

    const FLAG = 24;      // the A and B labels, in pixels
    const MIN_VIEW = 0.5; // seconds

    // on: { select(a, b), move('a' or 'b', t), done(), seek(t) }
    window.JCWaveform = function (canvas, on) {
        const g = canvas.getContext('2d');
        let state = { outline: null, duration: 0, a: null, b: null, loop: false, position: 0 };
        let from = 0;     // what is shown, in seconds
        let to = 1;
        let drag = null;
        let before = null; // what was shown before focus()

        const x = t => (t - from) / (to - from) * canvas.clientWidth;
        const time = px => Math.max(0, Math.min(state.duration, from + px / canvas.clientWidth * (to - from)));

        function show(start, length) {
            length = Math.min(state.duration, Math.max(MIN_VIEW, length));
            from = Math.max(0, Math.min(start, state.duration - length));
            to = from + length;
        }

        // Zooms around a time, which stays where it is on the screen.
        function zoomAt(factor, t) {
            const share = (t - from) / (to - from);
            const length = Math.min(state.duration, Math.max(MIN_VIEW, (to - from) * factor));
            show(t - share * length, length);
            draw();
        }

        function draw() {
            const w = canvas.clientWidth;
            const h = canvas.clientHeight;
            const ratio = window.devicePixelRatio || 1;
            if (canvas.width !== Math.round(w * ratio) || canvas.height !== Math.round(h * ratio)) {
                canvas.width = Math.round(w * ratio);
                canvas.height = Math.round(h * ratio);
            }
            const css = getComputedStyle(canvas);
            const color = name => css.getPropertyValue(name).trim();
            g.setTransform(ratio, 0, 0, ratio, 0, 0);
            g.clearRect(0, 0, w, h);
            if (!state.outline) {
                return;
            }
            const { peaks, peakSeconds } = state.outline;
            const both = state.a !== null && state.b !== null;
            const inside = color(both && state.loop ? '--blue' : '--muted');
            if (both) {
                g.globalAlpha = 0.15;
                g.fillStyle = inside;
                g.fillRect(x(state.a), 0, x(state.b) - x(state.a), h);
                g.globalAlpha = 1;
            }
            const outside = color(both ? '--faint' : '--muted');
            for (let px = 0; px < w; px++) {
                const t = from + px / w * (to - from);
                const first = Math.floor(t / peakSeconds);
                const end = Math.max(first + 1, Math.floor((t + (to - from) / w) / peakSeconds));
                let peak = 0;
                for (let i = first; i < end && i < peaks.length; i++) {
                    peak = Math.max(peak, peaks[i]);
                }
                const height = Math.max(1, Math.min(1, peak) * (h - FLAG - 8));
                g.fillStyle = both && t >= state.a && t <= state.b ? inside : outside;
                g.fillRect(px, FLAG + (h - FLAG - height) / 2, 1, height);
            }
            [['A', state.a, '--green'], ['B', state.b, '--orange']].forEach(([name, t, c]) => {
                if (t === null || x(t) < -FLAG || x(t) > w + FLAG) {
                    return;
                }
                const left = name === 'A' ? x(t) : x(t) - FLAG; // the labels point into the passage
                g.fillStyle = color(c);
                g.fillRect(x(t) - 1.5, 0, 3, h);
                g.fillRect(left, 0, FLAG, FLAG - 2);
                g.fillStyle = '#1d1d1f';
                g.font = 'bold 14px system-ui, sans-serif';
                g.textAlign = 'center';
                g.fillText(name, left + FLAG / 2, 16);
            });
            g.fillStyle = color('--text');
            g.fillRect(x(state.position) - 0.75, 0, 1.5, h);
        }

        // The marker under a pointer; wider for a finger.
        function under(e) {
            const px = e.offsetX;
            const reach = e.pointerType === 'touch' ? 22 : 8;
            const far = (t, dir) => {
                if (t === null) {
                    return Infinity;
                }
                const d = (px - x(t)) * dir; // positive on the side of the label
                return d >= 0 && d <= FLAG && e.offsetY <= FLAG ? 0 : Math.abs(d);
            };
            const a = far(state.a, 1);
            const b = far(state.b, -1);
            return Math.min(a, b) > reach ? null : a <= b ? 'a' : 'b';
        }

        canvas.addEventListener('pointerdown', e => {
            if (!state.outline || e.button) {
                return;
            }
            canvas.setPointerCapture(e.pointerId);
            drag = { marker: under(e), px: e.offsetX, moved: false };
        });
        canvas.addEventListener('pointermove', e => {
            if (!drag) {
                canvas.style.cursor = under(e) ? 'ew-resize' : 'crosshair';
                return;
            }
            if (!drag.moved && Math.abs(e.offsetX - drag.px) < 5) {
                return;
            }
            drag.moved = true;
            const t = time(e.offsetX);
            if (drag.marker) {
                on.move(drag.marker, t);
            } else {
                const start = time(drag.px);
                on.select(Math.min(start, t), Math.max(start, t));
            }
        });
        canvas.addEventListener('pointerup', () => {
            const was = drag;
            drag = null;
            if (was && was.moved) {
                on.done(!was.marker);
            } else if (was) {
                on.seek(time(was.px));
            }
        });
        canvas.addEventListener('pointercancel', () => {
            const was = drag;
            drag = null;
            if (was && was.moved) {
                on.done(false);
            }
        });
        canvas.addEventListener('wheel', e => {
            if (state.outline) {
                e.preventDefault();
                zoomAt(e.deltaY > 0 ? 1.25 : 0.8, time(e.offsetX));
            }
        }, { passive: false });
        window.addEventListener('resize', draw);

        return {
            set(newState) {
                const other = newState.outline !== state.outline;
                state = newState;
                if (other) {
                    show(0, state.duration);
                }
                draw();
            },
            zoom(what) {
                if (!state.outline) {
                    return;
                }
                const middle = state.position >= from && state.position <= to ? state.position : (from + to) / 2;
                if (what === 'in' || what === 'out') {
                    zoomAt(what === 'in' ? 0.5 : 2, middle);
                    return;
                }
                if (what === 'loop' && state.a !== null && state.b !== null) {
                    const margin = (state.b - state.a) * 0.15 + 0.1;
                    show(state.a - margin, state.b - state.a + 2 * margin);
                } else {
                    show(0, state.duration);
                }
                draw();
            },
            // Shows these seconds on each side of a marker, until unfocus().
            focus(t, seconds) {
                before = before || { from, to };
                show(t - 1.2 * seconds, 2.4 * seconds);
                draw();
            },
            unfocus() {
                if (before) {
                    show(before.from, before.to - before.from);
                    before = null;
                    draw();
                }
            },
            get dragging() { return !!drag; },
        };
    };
})();
