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

    // The backing tracks come from anywhere: each one is brought to this
    // loudness, in LUFS (ITU-R BS.1770), as long as its peaks do not distort. Any
    // higher, the quiet tracks with strong peaks would stay behind the others.
    const LOUDNESS = -20;
    const HIGHEST_PEAK = 0.9;
    const LIMITED_TO = 4; // the highest sound the limiter takes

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

    // The two filters of BS.1770, close to how the ear hears: the highs count
    // more, the very low end less.
    function earFilters(rate) {
        let k = Math.tan(Math.PI * 1681.974450955533 / rate);
        const q = 0.7071752369554196;
        const high = Math.pow(10, 3.999843853973347 / 20);
        const mid = Math.pow(high, 0.4996667741545416);
        let a0 = 1 + k / q + k * k;
        const shelf = [(high + mid * k / q + k * k) / a0, 2 * (k * k - high) / a0, (high - mid * k / q + k * k) / a0,
            2 * (k * k - 1) / a0, (1 - k / q + k * k) / a0];
        k = Math.tan(Math.PI * 38.13547087602444 / rate);
        const q2 = 0.5003270373238773;
        a0 = 1 + k / q2 + k * k;
        return [shelf, [1, -2, 1, 2 * (k * k - 1) / a0, (1 - k / q2 + k * k) / a0]];
    }

    // The loudness of a whole track, in LUFS, without its silences and its very
    // quiet parts. -Infinity: nothing to measure.
    window.JCLoudness = function (channels, rate) {
        const step = Math.round(rate / 10); // blocks of 400 ms, one every 100 ms
        const steps = new Float64Array(Math.floor(channels[0].length / step));
        const [[b0, b1, b2, a1, a2], [, , , c1, c2]] = earFilters(rate);
        channels.forEach(samples => {
            let x1 = 0, x2 = 0, y1 = 0, y2 = 0, z1 = 0, z2 = 0;
            for (let s = 0, i = 0; s < steps.length; s++) {
                let sum = 0;
                for (const end = i + step; i < end; i++) {
                    const x = samples[i];
                    const y = b0 * x + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2;
                    const z = y - 2 * y1 + y2 - c1 * z1 - c2 * z2;
                    x2 = x1; x1 = x;
                    y2 = y1; y1 = y;
                    z2 = z1; z1 = z;
                    sum += z * z;
                }
                // A mono track is heard from both speakers.
                steps[s] += sum / step * (channels.length === 1 ? 2 : 1);
            }
        });
        const blocks = [];
        for (let s = 3; s < steps.length; s++) {
            blocks.push((steps[s] + steps[s - 1] + steps[s - 2] + steps[s - 3]) / 4);
        }
        const loudness = power => -0.691 + 10 * Math.log10(power);
        const mean = list => list.reduce((sum, power) => sum + power, 0) / list.length;
        const heard = blocks.filter(power => loudness(power) > -70);
        if (!heard.length) {
            return -Infinity;
        }
        const floor = loudness(mean(heard)) - 10;
        return loudness(mean(heard.filter(power => loudness(power) > floor)));
    };

    // What brings a track to the common loudness: 1 leaves it as it is.
    function levelOf(channels, rate) {
        const loudness = window.JCLoudness(channels, rate);
        if (!isFinite(loudness)) {
            return 1;
        }
        let peak = 0;
        channels.forEach(samples => {
            for (let i = 0; i < samples.length; i++) {
                peak = Math.max(peak, Math.abs(samples[i]));
            }
        });
        return Math.min(Math.pow(10, (LOUDNESS - loudness) / 20), HIGHEST_PEAK / peak);
    }

    // Nothing changes up to HIGHEST_PEAK; higher, for a track set louder, the
    // peaks are rounded instead of cut, which would crackle.
    function limiterCurve() {
        const curve = new Float32Array(8193);
        const room = 1 - HIGHEST_PEAK;
        for (let i = 0; i < curve.length; i++) {
            const x = (i / (curve.length - 1) * 2 - 1) * LIMITED_TO;
            const height = Math.abs(x);
            curve[i] = height <= HIGHEST_PEAK ? x : Math.sign(x) * (HIGHEST_PEAK + room * Math.tanh((height - HIGHEST_PEAK) / room));
        }
        return curve;
    }

    window.JCPlayer = function (audio) {
        const listeners = {};
        let url = null;
        let settings = null;     // null: a take
        let part = null;         // a short part heard over and over: { start, end, from, until }
        let volume = 1;          // of the page: 0 while REC waits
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
        // The volume of the page, with the one of the track.
        const ownVolume = () => volume * (settings && settings.volume ? settings.volume / 100 : 1);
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
                const scale = ctx.createGain(); // the curve goes from -1 to 1
                scale.gain.value = 1 / LIMITED_TO;
                const limiter = ctx.createWaveShaper();
                limiter.curve = limiterCurve();
                gain.connect(scale);
                scale.connect(limiter);
                limiter.connect(ctx.destination);
                setGain();
            }
            return ctx;
        }

        function setGain() {
            if (gain) {
                gain.gain.value = Math.max(ownVolume() * (isHeld() ? held.level : 1), MUTED);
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
                level: levelOf(channels, buffer.sampleRate),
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
                            setGain();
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
            audio.volume = Math.min(1, ownVolume());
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
                setGain();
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
            // Loop, speed, pitch and volume, live.
            setSettings(newSettings) {
                const t = position();
                settings = newSettings;
                setGain();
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
                audio.volume = Math.min(1, ownVolume());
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
