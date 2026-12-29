// The Recordings page: listen, rename, remix, backing tracks, the trash.
import { BACKING, backingTracks, check, end, fileOf, files, get, GUITAR, level, LOUD, MIC, open, pickUp, post, QUIET, RECORDINGS, run, same, sleep, tone, use, WORK } from './lib.mjs';
import { writeFileSync } from 'node:fs';

// Songs already there, with the tracks of the profile.
const source = hertz => ['-f', 'lavfi', '-i', `aevalsrc='${tone(hertz)}':s=48000:d=5`];
run('ffmpeg', '-v', 'error', ...source(GUITAR), ...source(MIC), ...source(900), '-map', '0', '-map', '1', '-map', '2',
  '-metadata:s:a:0', 'title=guitar', '-metadata:s:a:1', 'title=mic', '-metadata:s:a:2', 'title=backingtrack', '-c:a', 'flac', `${WORK}/tracks.mkv`);
run('ffmpeg', '-v', 'error', '-i', `${WORK}/tracks.mkv`, '-filter_complex', 'amix=inputs=3', `${WORK}/mix.flac`);
for (const name of ['Alpha_20261201_100000', 'Bravo', 'Set-take01', 'Set-take02', 'What?', "L'été #1 & <b>"]) {
  run('cp', `${WORK}/tracks.mkv`, `${RECORDINGS}/${name}.mkv`);
  run('cp', `${WORK}/mix.flac`, `${RECORDINGS}/${name}.flac`);
}

const page = await open('/recordings');
const rename = async (from, to) => {
  await page.click('a.name', { row: from });
  await page.type('#rename-input', to);
  await sleep(0.6);
  const refused = await page.sees('#rename-input') ? await page.text('#note') : '';
  if (refused) await page.key('Escape');
  return refused;
};

await use('every song plays and downloads', async () => {
  const songs = await page.js(() => [...document.querySelectorAll('[data-play]')].map(e => e.dataset.play));
  same(songs.length, 6, 'they are all listed');
  const silent = [];
  for (const song of songs) {
    await page.click(`[data-play="${song.replace(/"/g, '\\"')}"]`);
    await sleep(0.6);
    if (!await page.js(() => { const p = document.getElementById('player'); return !p.paused && p.currentTime > 0.05; })) silent.push(song);
  }
  same(silent, [], 'they all play');
  const links = await page.js(() => [...document.querySelectorAll('a[download]')].map(a => a.href));
  const broken = [];
  for (const link of links) {
    const response = await fetch(link);
    if (!response.ok || (await response.arrayBuffer()).byteLength < 10000) broken.push(link);
  }
  same([links.length, broken], [6, []], 'they all download');
});

await use('rename', async () => {
  check((await rename('Bravo', '')).includes('cannot be empty'), 'not without a name');
  check((await rename('Bravo', 'a/b')).includes('invalid character'), 'not with a /');
  check((await rename('Bravo', 'New-take01')).includes('cannot end like a take'), 'not like a take');
  same(await rename('Bravo', 'bravo'), '', 'capital letters can change');
  check((await rename('Alpha', 'Tango')) === '' && files(RECORDINGS).includes('Tango_20261201_100000.mkv'), 'the date stays in the file');
  same(await rename('Set', "C'est l'été"), '', 'a song goes with its takes');
  same(files(RECORDINGS).filter(f => f.startsWith("C'est")), ["C'est l'été-take01.flac", "C'est l'été-take01.mkv", "C'est l'été-take02.flac", "C'est l'été-take02.mkv"], 'four files renamed');
});

await use('remix without the mic', async () => {
  await page.click('[data-remix]', { row: 'Tango' });
  await page.choose('[data-vol=mic]', '0');
  await page.click('[data-render]');
  await page.says('#note', 'Mix saved', 15);
  check(level(fileOf('Tango', 'flac'), 0, MIC) < QUIET, 'the mic is gone');
  check(level(fileOf('Tango', 'flac'), 0, GUITAR) > LOUD, 'the guitar is there');
  await page.click('[data-remix-close]');
  await page.click('[data-remix]', { row: 'Tango' });
  same(await page.value('[data-vol=mic]'), '0', 'the volumes are remembered');
  await page.click('[data-remix-close]');
});

await use('remix a file copied by hand, with special characters', async () => {
  const song = "L'été #1 & <b>";
  await page.click('[data-remix]', { row: song });
  await page.choose('[data-vol=mic]', '0');
  await page.click('[data-render]');
  await page.says('#note', `Mix saved: ${song}`, 15);
  check(level(`${RECORDINGS}/${song}.flac`, 0, MIC) < QUIET, 'the mic is gone');
  await page.click('[data-remix-close]');
});

await use('remix with another profile than the one of the recording', async () => {
  const settings = await open('/config');
  const profile = async name => {
    await settings.click(`[data-activate="${name}"]`);
    await settings.says('#note', `Profile ${name} active`);
  };
  await profile('solo'); // the guitar only
  await page.click('[data-remix]', { row: 'bravo' });
  await page.choose('[data-vol=mic]', '0');
  await page.click('[data-render]');
  await page.says('#note', 'Mix saved: bravo', 15);
  check(level(fileOf('bravo', 'flac'), 0, MIC) < QUIET, 'the mic, not in this profile, is gone');
  check(level(fileOf('bravo', 'flac'), 0, GUITAR) > LOUD, 'the guitar is still there');
  await page.click('[data-remix-close]');
  await profile('band');
  await settings.close();
});

await use('a backing track keeps its loops: off, on, renamed, and stays without its song', async () => {
  await page.click('[data-backing-on]', { row: 'bravo' });
  await page.says('#note', 'REC will play bravo');
  const loops = [{ name: 'Riff', start: 1, end: 2, speed: 80 }];
  await post('/api/backingtracks/settings', { name: 'bravo.flac', loop: { enabled: true, start: 1, end: 2 }, speed: 80, loops });
  await page.go('/recordings');
  await page.click('[data-backing-off]', { row: 'bravo' });
  await page.says('#note', 'Its loop is kept');
  await page.click('[data-backing-on]', { row: 'bravo' });
  await page.says('#note', 'REC will play bravo');
  await rename('bravo', 'Charlie');
  const [track] = await backingTracks();
  same([track.name, track.is_selected, track.settings.loops], ['Charlie.flac', true, loops], 'renamed, still chosen, with its loop');
  await page.click('[data-delete]', { row: 'Charlie' });
  await page.says('#note', 'to the trash');
  same((await backingTracks()).map(t => t.name), ['Charlie.flac'], 'the song is gone, its backing track stays');
});

await use('the song being recorded cannot be renamed, deleted or remixed', async () => {
  pickUp('guitar');
  const record = await open('/');
  await record.type('#song', 'Live');
  await record.rec();
  await sleep(2); // its file is there
  await page.go('/recordings');
  await page.click('[data-delete]', { row: 'Live' });
  await page.says('#note', 'being recorded');
  check((await rename('Live', 'Dead')).includes('being recorded'), 'not renamed');
  await page.click('[data-remix]', { row: 'Live' });
  await page.click('[data-render]');
  await sleep(2);
  check((await page.text('#note')).includes('stop the recording first'), 'not remixed', await page.text('#note'));
  same(files(RECORDINGS).filter(f => f.startsWith('Live') && f.endsWith('.flac')), [], 'no mix of an unfinished file');
  await page.click('[data-remix-close]');
  await record.front();
  await record.stop();
  await record.close();
  check(level(fileOf('Live', 'mkv'), 0, GUITAR) > LOUD, 'the take is complete');
});

await use('a file from this device', async () => {
  await page.go('/recordings');
  await page.pickFile('#local-file', `${WORK}/mix.flac`);
  await sleep(1.5);
  const [at, seconds] = await page.js(() => { const p = document.getElementById('player'); return [p.currentTime, p.duration]; });
  check(at > 0.5 && Math.round(seconds) === 5, 'it plays', { at, seconds });
});

await use('several at once: one zip, then the trash', async () => {
  await page.go('/recordings');
  await page.click('#select');
  await page.click('[data-select-all]');
  const count = (await get('/api/recordings')).recordings.flatMap(r => [r, ...(r.takes || [])]).filter(r => r.mixed).length + (await backingTracks()).length;
  const response = await fetch(await page.js(() => document.querySelector('#select-bar a').href));
  writeFileSync(`${WORK}/songs.zip`, Buffer.from(await response.arrayBuffer()));
  const inside = JSON.parse(run('python3', '-I', '-c', 'import json, sys, zipfile; z = zipfile.ZipFile(sys.argv[1]); assert z.testzip() is None; print(json.dumps(z.namelist()))', `${WORK}/songs.zip`));
  same([inside.length, inside.every(f => f.endsWith('.flac'))], [count, true], 'the zip has every mix');
  await page.click('[data-select-delete]');
  await page.click('[data-select-confirm]');
  await page.says('#list', 'No recording yet', 10);
  same([...files(RECORDINGS), ...files(BACKING)].filter(f => /\.(mkv|flac)$/.test(f)), [], 'the folders are empty');
  check(files(`${RECORDINGS}/.trash`).includes('What?.mkv'), 'they are in the trash');
});

await end();
