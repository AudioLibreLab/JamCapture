// The scenes of the JamCapture guide, played and photographed. Run by
// guide_screenshots.sh, as scenarios of the simulated musician: the
// name of the file says which scenes, so that three sessions play at the same time.
import { BACKING, chooseBacking, end, files, makeSound, open, pickUp, play, RECORDINGS, sleep, until, use, WORK } from './lib.mjs';
import { writeFileSync } from 'node:fs';
import { basename } from 'node:path';

const scenes = basename(process.argv[1], '.mjs'); // guide-record, guide-takes or guide-loop

// Something that looks like music: a chord on each beat, verses softer than the solo.
const music = (hertz, beat) => `(0.16+0.12*gt(mod(t,32),16)+0.05*sin(t/3))*exp(-3*mod(t,${beat}))*` +
  `(sin(2*PI*${hertz}*t)+sin(2*PI*${hertz * 1.26}*t)+0.7*sin(2*PI*${hertz * 1.5}*t)+0.5*random(0)-0.25)`;
makeSound(`${BACKING}/Slow blues in A.flac`, music(220, 0.75), 96);
makeSound(`${BACKING}/Funk groove in E.flac`, music(165, 0.5), 64);
makeSound(`${BACKING}/Bossa in D minor.flac`, music(147, 0.6), 80);
makeSound(`${WORK}/three-songs.wav`, `(lt(t,11)+gt(t,17)*lt(t,28)+gt(t,34))*${music(196, 0.5)}`, 45);

const page = await open('/');
await page.js(() => {
  localStorage.setItem('jamcapture-style', 'jazzy'); // the colours of the site
  localStorage.setItem('jamcapture-theme', 'dark');
});
await page.tell('Emulation.setDeviceMetricsOverride', { width: 620, height: 1000, deviceScaleFactor: 2, mobile: false });

// From the top of one element to the bottom of another, with a margin.
async function picture(name, first, last = first, height) {
  await page.js(() => { document.activeElement.blur(); window.scrollTo(0, 0); });
  const clip = await page.js((first, last, height) => {
    const [a, b] = [first, last].map(s => document.querySelector(s).getBoundingClientRect());
    const y = Math.max(0, a.top - 14);
    return { x: 0, y, width: document.documentElement.clientWidth, height: height || b.bottom + 14 - y, scale: 1 };
  }, first, last, height);
  const { data } = await page.tell('Page.captureScreenshot', { captureBeyondViewport: true, clip });
  writeFileSync(`${process.env.SHOTS}/${name}.png`, Buffer.from(data, 'base64'));
}

if (scenes === 'guide-record') await use('record a first song', async () => {
  await page.go('/');
  await page.type('#song', 'My first song');
  const [guitar, mic] = [pickUp('guitar'), pickUp('mic')];
  await sleep(1);
  await picture('jamcapture-record', '.nav', '.nav', 600);
  await page.rec();
  await until('both lights to be green', 8, async () => (await page.light('guitar')) === 'green' && (await page.light('mic')) === 'green');
  await sleep(7);
  await picture('guide-record', '.nav', '#card');
  await page.stop();
  guitar.kill();
  mic.kill();
});

if (scenes === 'guide-takes') await use('cut a long session', async () => {
  // The player of the tests is not a known app: added in Settings.
  const settings = await open('/config');
  const first = play('jc_speakers', `${WORK}/three-songs.wav`);
  const choice = await until('the player in the list', 8, async () => {
    await settings.click('#refresh-playing');
    await sleep(0.5);
    return settings.js(() => [...document.querySelectorAll('#source-pick option')].filter(o => /pw-(play|cat)/.test(o.textContent)).map(o => o.value)[0]);
  });
  await settings.choose('#source-pick', choice);
  await settings.choose('#source-role', 'backing');
  await settings.type('#source-name', 'Player');
  await settings.click('#add-source');
  await settings.says('#source-hint', 'Player added');
  first.kill();
  await page.front();
  await page.go('/');
  await page.click('#auto-takes');
  await page.type('#song', 'Sunday jam');
  await page.rec();
  const songs = play('jc_speakers', `${WORK}/three-songs.wav`);
  await new Promise(r => songs.on('exit', r));
  await page.stop();
  await until('three takes', 20, () => files(RECORDINGS).filter(f => /take0\d\.flac$/.test(f)).length === 3);
  await page.go('/');
  await picture('guide-takes', '#takes-group', '#latest-group');
});

if (scenes === 'guide-loop') await use('play along with a backing track', async () => {
  await chooseBacking('Slow blues in A.flac');
  await page.go('/');
  if (!await page.sees('#backing-options')) await page.click('#backing-switch');
  await page.click('#backing-change');
  await sleep(0.5);
  await picture('guide-backing', '#backing-group');
});

if (scenes === 'guide-loop') await use('loop a passage', async () => {
  await page.go('/practice');
  await page.type('#a-time', '16');
  await page.type('#b-time', '32');
  await page.click('#loop-save');
  await page.type('#loop-name', 'Solo');
  await page.choose('#speed', '70');
  await page.click('#loop-update');
  await sleep(0.5);
  await picture('guide-loop', '.nav', '#b-here');
});

if (scenes === 'guide-record') await use('mix', async () => {
  await page.go('/recordings');
  await page.click('[data-remix]', { row: 'My first song' });
  await sleep(0.5);
  await page.choose('[data-vol=guitar]', '1.4');
  await page.choose('[data-vol=mic]', '0.6');
  await picture('guide-mix', '.nav', '#list');
});

await end();
