// The player of the Record and Practice pages. A take plays on the <audio>
// element, as it was recorded. A backing track plays with its settings (loop,
// speed, pitch) through Signalsmith Stretch, whose loop is exact; where the
// browser has no AudioWorklet (http:// from another device), on <audio> too,
// which jumps back a little late and keeps the original key. Same names as
// <audio>, so that JCProgress takes both.
(function () {
    'use strict';

    const tr = window.JCText;

    // Muted, but not silent: Chrome may drop a stream of zeros after a while,
    // and REC relies on it. 80 dB down is under any noise floor.
    const MUTED = 0.0001;
    const PEAK_SAMPLES = 256;
    // The library's own 120 and 30 ms play the bass up to 20 cents sharp when
    // transposed; with these, 5, and the attacks are as sharp.
    const ENGINE = { blockMs: 150, intervalMs: 20 };

    class Refused extends Error {}

    // "1:02.500", for the markers.
    window.JCFormatMs = function (seconds) {
        const ms = Math.round(seconds * 1000);
        const s = Math.floor(ms / 1000);
        return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}.${String(ms % 1000).padStart(3, '0')}`;
    };

    // "+2", with a real minus sign.
    window.JCFormatSigned = n => (n > 0 ? '+' : n < 0 ? '−' : '') + Math.abs(n);

    // "+2 semitones −8 cents"; empty in the original key.
    window.JCFormatPitch = function ({ transpose, tune }) {
        const part = (n, one, many) => (n ? tr(Math.abs(n) > 1 ? many : one, { n: window.JCFormatSigned(n) }) : '');
        return [part(transpose, '{n} semitone', '{n} semitones'), part(tune, '{n} cent', '{n} cents')].filter(Boolean).join(' ');
    };

    window.JCPlayer = function (audio) {
        const listeners = {};
        let url = null;
        let settings = null;     // null: a take
        let part = null;         // a short part heard over and over: { start, end, from, until }
        let volume = 1;
        let ctx = null;
        let gain = null;
        let node = null;
        let starting = null;     // the promise of the node
        let engineFails = false; // no worklet after all
        let failedUrl = null;    // this file cannot be decoded: <audio> may do better
        let held = null;         // the decoded track: { url, duration, peaks, channels until the engine has them }
        let audioUrl = null;     // what <audio> holds
        let holding = null;      // the same, on its way: { url, promise }
        let wanted = false;      // asked to play
        let running = false;     // the engine plays
        let pos = 0;             // seconds in the track, at the time "stamp" of the context
        let stamp = 0;
        let ticks = null;
        let run = 0;             // a new load or pause outdates what is under way

        function fire(name) {
            (listeners[name] || []).forEach(f => f({ type: name, target: self }));
        }

        const hasEngine = () => !engineFails && window.isSecureContext !== false && !!window.AudioContext &&
            !!window.AudioWorkletNode && !!window.SignalsmithStretch;
        const onEngine = () => !!settings && hasEngine() && failedUrl !== url;
        const isHeld = () => !!held && held.url === url;
        const speed = () => (settings ? settings.speed / 100 : 1);

        function trackLength() {
            if (isHeld()) {
                return held.duration;
            }
            return onEngine() ? NaN : audio.duration;
        }

        // The passage set by the markers, or null. Markers past the end (the
        // file has changed since) are ignored.
        function passage() {
            const loop = settings && settings.loop;
            if (!loop || !(loop.end > loop.start)) {
                return null;
            }
            const length = trackLength();
            const end = length > 0 ? Math.min(loop.end, length) : loop.end;
            return loop.end > end + 0.05 || end - loop.start < 0.01 ? null : { start: loop.start, end };
        }

        // What repeats now, or null.
        function region() {
            if (part) {
                // <audio> would stop at the very end.
                const last = onEngine() ? trackLength() : trackLength() - 0.05;
                return { start: part.start, end: last > 0 ? Math.min(part.end, last) : part.end };
            }
            if (!settings || !settings.loop.enabled) {
                return null;
            }
            return passage() || (trackLength() > 0 ? { start: 0, end: trackLength() } : null);
        }

        // ----- the engine -----

        function context() {
            if (!ctx) {
                ctx = new window.AudioContext();
                gain = ctx.createGain();
                gain.connect(ctx.destination);
                setGain();
            }
            return ctx;
        }

        function setGain() {
            if (gain) {
                gain.gain.value = Math.max(volume, MUTED);
            }
        }

        // One engine, even if asked for again while it starts.
        function makeNode() {
            if (!starting) {
                // One input, never connected: the library stays silent without.
                starting = Promise.resolve(window.SignalsmithStretch(context(),
                    { numberOfInputs: 1, numberOfOutputs: 1, outputChannelCount: [2] })).then(async made => {
                    await made.configure(ENGINE);
                    made.connect(gain);
                    node = made;
                }).catch(e => {
                    engineFails = true;
                    throw e;
                });
            }
            return starting;
        }

        function peaksOf(samples) {
            const peaks = new Float32Array(Math.ceil(samples.length / PEAK_SAMPLES));
            for (let i = 0; i < samples.length; i++) {
                const v = Math.abs(samples[i]);
                const k = (i / PEAK_SAMPLES) | 0;
                if (v > peaks[k]) {
                    peaks[k] = v;
                }
            }
            return peaks;
        }

        async function decode(from) {
            const response = await fetch(from);
            if (!response.ok) {
                throw new Error(tr('Could not load the backing track'));
            }
            const buffer = await context().decodeAudioData(await response.arrayBuffer());
            const channels = [];
            for (let c = 0; c < buffer.numberOfChannels; c++) {
                channels.push(buffer.getChannelData(c));
            }
            return {
                url: from,
                duration: buffer.duration,
                peaks: peaksOf(channels[0]),
                peakSeconds: PEAK_SAMPLES / buffer.sampleRate,
                channels: hasEngine() ? channels : null, // only the outline is of use without
            };
        }

        // Gives the held track to the engine. Apart from hold(): the browser
        // keeps the engine asleep until the first click.
        async function fillEngine() {
            await makeNode();
            const track = held;
            if (!track || !track.channels) {
                return;
            }
            const channels = track.channels.map(c => c.slice());
            track.channels = null;
            // Asked together: another track must not come in between.
            node.dropBuffers();
            await node.addBuffers(channels, channels.map(c => c.buffer)); // moved, not copied
        }

        // Decodes the current track once; one at a time, for the memory.
        function hold() {
            if (isHeld()) {
                return Promise.resolve();
            }
            if (!holding || holding.url !== url) {
                const mine = { url };
                const before = holding ? holding.promise.catch(() => {}) : Promise.resolve();
                mine.promise = before.then(() => {
                    if (url !== mine.url) {
                        return;
                    }
                    return decode(mine.url).then(track => {
                        if (url === mine.url) { // else another one was chosen meanwhile
                            held = track;
                            fire('loadedmetadata');
                        }
                    });
                }).finally(() => {
                    if (holding === mine) {
                        holding = null;
                    }
                });
                holding = mine;
            }
            return holding.promise;
        }

        function position() {
            if (!onEngine()) {
                return audio.currentTime;
            }
            let t = pos;
            if (running) {
                t += (ctx.currentTime - stamp) * speed();
                const loop = region();
                if (loop && t >= loop.end) {
                    t = loop.start + (t - loop.start) % (loop.end - loop.start);
                }
            }
            return isHeld() ? Math.min(t, held.duration) : t;
        }

        function mark(t) {
            pos = t;
            stamp = ctx ? ctx.currentTime : 0;
        }

        function schedule(more) {
            const loop = region();
            node.schedule(Object.assign({
                rate: speed(),
                semitones: (settings.transpose || 0) + (settings.tune || 0) / 100,
                loopStart: loop ? loop.start : 0,
                loopEnd: loop ? loop.end : 0, // both 0: no loop
            }, more));
        }

        // Past what is to be heard after the jump from the end to the start?
        function partDone(t) {
            return !!part && t >= part.until && t < part.from;
        }

        function engineTick() {
            if (partDone(position())) {
                self.currentTime = part.from;
            }
            if (!region() && position() >= held.duration) {
                stopEngine();
                pos = held.duration;
                wanted = false;
                fire('pause');
                fire('ended');
                return;
            }
            fire('timeupdate');
        }

        function stopEngine() {
            clearInterval(ticks);
            ticks = null;
            if (running) {
                pos = position();
                running = false;
                node.schedule({ active: false });
            }
            // A context at rest is not a playing app.
            if (ctx) {
                ctx.suspend();
            }
        }

        function tickEngine() {
            clearInterval(ticks);
            ticks = setInterval(engineTick, part ? 20 : 100);
        }

        async function playEngine() {
            const mine = run;
            const resumed = Promise.resolve(context().resume()).then(() => true); // within the click
            try {
                await hold();
                if (mine !== run) {
                    return;
                }
                if (!await Promise.race([resumed, new Promise(r => setTimeout(r, 2000))])) {
                    if (mine === run) {
                        wanted = false;
                        fire('pause');
                        throw new Refused(tr('the browser did not allow the sound'));
                    }
                    return;
                }
                await fillEngine();
            } catch (e) {
                if (e instanceof Refused) {
                    throw e;
                }
                if (mine !== run) {
                    return;
                }
                failedUrl = url;
                wanted = false;
                console.warn('Backing track on the simple player:', e);
                fire('fallback');
                return playAudio(pos);
            }
            if (mine !== run) {
                return;
            }
            const loop = region();
            if (loop && pos >= loop.end) {
                pos = loop.start;
            } else if (pos >= held.duration - 0.01) {
                pos = 0;
            }
            running = true;
            mark(pos);
            schedule({ active: true, input: pos });
            tickEngine();
        }

        // ----- the <audio> element -----

        function useAudio() {
            if (audioUrl !== url) {
                audio.src = url;
                audioUrl = url;
            }
            applyAudio();
        }

        function releaseAudio() {
            audio.pause();
            audioUrl = null;
            audio.removeAttribute('src');
        }

        function applyAudio() {
            const loop = settings && settings.loop.enabled;
            audio.loop = !!loop && !part && !passage();
            audio.preservesPitch = true;
            audio.defaultPlaybackRate = speed(); // a new source starts at this one
            audio.playbackRate = speed();
        }

        // <audio> tells its time 4 times a second only: too late for a loop.
        function audioTick() {
            const loop = part ? region() : settings && settings.loop.enabled && passage();
            if (loop && !audio.paused && audio.currentTime >= loop.end) {
                audio.currentTime = loop.start;
            } else if (!audio.paused && partDone(audio.currentTime)) {
                audio.currentTime = part.from;
            }
        }

        function playAudio(from) {
            useAudio();
            audio.volume = volume;
            if (from !== undefined) {
                audio.currentTime = from;
            }
            clearInterval(ticks);
            ticks = settings ? setInterval(audioTick, 5) : null;
            return audio.play();
        }

        ['play', 'pause', 'ended', 'loadedmetadata', 'durationchange', 'timeupdate', 'seeked', 'emptied'].forEach(name =>
            audio.addEventListener(name, () => {
                if (!onEngine()) {
                    fire(name);
                }
            }));

        // ----- what the pages use -----

        const self = {
            // Chooses what to play: a backing track with its settings, or a
            // take (no settings). The same one goes on playing.
            load(newUrl, newSettings) {
                if (newUrl === url && !newSettings === !settings) {
                    if (newSettings) {
                        self.setSettings(newSettings);
                    }
                    return;
                }
                self.pause();
                run++;
                url = newUrl;
                settings = newSettings || null;
                part = null;
                pos = 0;
                if (onEngine()) {
                    releaseAudio();
                } else {
                    useAudio();
                }
                fire('emptied');
            },
            unload() {
                self.pause();
                run++;
                url = null;
                settings = null;
                part = null;
                pos = 0;
                releaseAudio();
                fire('emptied');
            },
            // Decodes the backing track before it is played.
            prepare: () => hold(),
            // Loop, speed and pitch, live.
            setSettings(newSettings) {
                const t = position();
                settings = newSettings;
                if (!onEngine()) {
                    applyAudio();
                    return;
                }
                const loop = region();
                if (loop && t >= loop.end) {
                    self.currentTime = loop.start;
                } else if (running) {
                    mark(t);
                    schedule();
                } else {
                    pos = t;
                }
            },
            // Repeats a short part, whatever the loop of the settings: from
            // "from" to "end", then from "start" to "until". The jump from the
            // end to the start is the one of the loop, as exact. null: as before.
            hear(newPart) {
                const t = position();
                part = newPart;
                if (!onEngine()) {
                    applyAudio();
                } else if (running) {
                    tickEngine();
                }
                if (part) {
                    self.currentTime = part.from;
                } else if (onEngine()) {
                    mark(t);
                    self.setSettings(settings);
                }
            },
            play() {
                if (!url) {
                    return Promise.reject(new Error(tr('nothing to play')));
                }
                if (!onEngine()) {
                    return playAudio();
                }
                if (wanted) {
                    return Promise.resolve();
                }
                wanted = true;
                run++;
                fire('play');
                return playEngine();
            },
            pause() {
                if (!onEngine()) {
                    clearInterval(ticks);
                    ticks = null;
                    audio.pause();
                    return;
                }
                run++;
                stopEngine();
                if (wanted) {
                    wanted = false;
                    fire('pause');
                }
            },
            // Where "from the start" is: the start of the passage, repeated or not.
            startPoint() {
                const loop = passage();
                return loop ? loop.start : 0;
            },
            addEventListener(name, f) {
                (listeners[name] = listeners[name] || []).push(f);
            },
            get url() { return url; },
            get paused() { return onEngine() ? !wanted : audio.paused; },
            get duration() { return trackLength(); },
            get currentTime() { return position(); },
            set currentTime(t) {
                if (!onEngine()) {
                    audio.currentTime = t;
                    return;
                }
                mark(Math.max(0, isHeld() ? Math.min(t, held.duration) : t));
                if (running) {
                    schedule({ active: true, input: pos });
                }
                fire('seeked');
            },
            get volume() { return volume; },
            set volume(v) {
                volume = v;
                audio.volume = v;
                setGain();
            },
            // Is the loop exact, and the pitch free?
            get exact() { return hasEngine() && (!url || failedUrl !== url); },
            // The outline of the decoded track: { peaks, peakSeconds }, or null.
            get outline() { return isHeld() ? held : null; },
        };
        return self;
    };
})();
