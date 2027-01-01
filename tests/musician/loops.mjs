// Practising a passage, then REC over it. The song: 300 Hz, 600 Hz from 10 s
// to 14 s (the passage), then 1200 Hz.
import { BACKING, backingTracks, check, chooseBacking, end, fileOf, level, LOUD, makeSound, open, read, same, sleep, until, use } from './lib.mjs';

makeSound(`${BACKING}/Song.flac`, '0.4*sin(2*PI*t*if(lt(t,10),300,if(lt(t,14),600,1200)))', 24);
makeSound(`${BACKING}/Other.flac`, '0.4*sin(2*PI*700*t)', 12);
await chooseBacking('Song.flac');

const page = await open('/practice');
const shown = async () => [await page.value('#a-time'), await page.value('#b-time'), await page.value('#loop-choice'), await page.value('#speed')];
const settings = async () => (await backingTracks()).find(t => t.name === 'Song.flac').settings;
const saveLoop = async name => {
  await page.click('#loop-save');
  await page.type('#loop-name', name);
};

await use('A and B typed', async () => {
  await page.type('#a-time', '10');
  await page.type('#b-time', '14,0');
  same(await shown(), ['0:10.000', '0:14.000', 'passage', '100'], 'a passage from A to B');
  await page.type('#b-time', '5');
  await page.says('#note', 'B must come after A');
  await page.type('#a-time', 'abc');
  await page.says('#note', 'A time looks like');
  same(await shown(), ['0:10.000', '0:14.000', 'passage', '100'], 'wrong times change nothing');
});

await use('a saved loop: update, undo, reload', async () => {
  await saveLoop('Solo');
  same(await shown(), ['0:10.000', '0:14.000', 'loop:Solo', '100'], 'saved');
  await page.type('#a-time', '10.5');
  await page.click('#loop-update');
  same((await settings()).loops, [{ name: 'Solo', start: 10.5, end: 14, speed: 100 }], 'updated');
  await page.undo();
  await page.undo();
  await sleep(0.5);
  same((await settings()).loops, [{ name: 'Solo', start: 10, end: 14, speed: 100 }], 'undone');
  await page.type('#a-time', '2');
  await page.type('#b-time', '4');
  const odd = `<b>"x"</b> & 'y'`;
  await saveLoop(odd);
  await page.go('/practice');
  same(await shown(), ['0:02.000', '0:04.000', `loop:${odd}`, '100'], 'an odd name, kept after a reload');
});

await use('listening: it stays in the passage', async () => {
  await page.choose('#loop-choice', 'loop:Solo');
  await page.choose('#speed', '50');
  await page.key(' ');
  await sleep(1);
  const out = [];
  let moved = 0;
  let last = 0;
  for (let i = 0; i < 40; i++) { // 10 s: a pass takes 8 s
    const [m, s] = (await page.text('#pos')).split(':').map(Number);
    const at = m * 60 + s;
    if (at < 9.9 || at > 14.1) out.push(at);
    if (at !== last) moved++;
    last = at;
    await sleep(0.25);
  }
  same(out, [], 'between A and B');
  check(moved > 30, 'the position moves', moved);
  await page.key(' ');
  await page.says('#play', '▶');
});

await use('REC plays the loop', async () => {
  const record = await open('/');
  same([await record.value('#backing-plays'), await record.value('#backing-speed')], ['loop:Solo', '50'], 'the Record page has the same choice');
  await record.choose('#backing-speed', '100');
  await record.rec();
  await sleep(10);
  check(await page.sees('#blocked'), 'the Practice page says that it records');
  await record.stop();
  const take = fileOf('Song_', 'mkv'); // named after the track
  const seconds = read(take).seconds - 5; // the count-in, then more than one pass
  check(seconds > 4.5, 'more than one pass', seconds);
  const [before, passage, after] = [300, 600, 1200].map(hertz => level(take, 2, hertz, 4, seconds));
  // Compared with the passage: a slow computer clicks, and a click has every note.
  check(passage > LOUD && Math.max(before, after) < passage - 25, 'the take has the passage, and only it', { before, passage, after });
  same((await settings()).loops.find(l => l.name === 'Solo').speed, 100, 'the saved loop keeps its speed');
  await record.close();
});

await use('the speed, saved from the Record page', async () => {
  const record = await open('/');
  await record.choose('#backing-speed', '80');
  await record.click('#backing-speed-save');
  await sleep(0.5);
  same((await settings()).loops.find(l => l.name === 'Solo').speed, 80, 'for the loop');
  await record.choose('#backing-plays', 'whole');
  same(await record.value('#backing-speed'), '100', 'the song has its own');
  await record.choose('#backing-speed', '90');
  await record.click('#backing-speed-save');
  await sleep(0.5);
  await record.choose('#backing-plays', 'loop:Solo');
  same(await record.value('#backing-speed'), '80', 'back to the loop');
  await record.click('#backing-loop');
  await sleep(0.5);
  same([await record.sees('#backing-plays'), await record.value('#backing-speed')], [false, '90'], 'Loop off: the song');
  await record.click('#backing-loop');
  await sleep(0.5);
  same([await record.value('#backing-plays'), await record.value('#backing-speed')], ['loop:Solo', '80'], 'Loop on: the same loop');
  await record.choose('#backing-plays', 'whole');
  same([await record.value('#backing-speed'), await record.sees('#backing-speed-save')], ['90', false], 'back to the song');
  await record.close();
  await page.go('/practice');
});

await use('two tabs save a loop each', async () => {
  const other = await open('/practice');
  await other.type('#a-time', '5');
  await other.type('#b-time', '6');
  await other.click('#loop-save');
  await other.type('#loop-name', 'Two');
  await other.close();
  await page.front();
  await sleep(0.5);
  await page.type('#a-time', '15');
  await page.type('#b-time', '17');
  await saveLoop('One');
  const names = (await settings()).loops.map(l => l.name);
  check(names.includes('One') && names.includes('Two'), 'both are kept', names);
});

await use('on a phone: another track chosen on the page, the targets A and B', async () => {
  const phone = await open('/practice', { phone: true });
  await phone.click('#track-change');
  await phone.click('#track-list [data-select="Other.flac"]');
  await until('the other track', 8, async () => (await phone.text('#track-name')) === 'Other' && !(await phone.sees('#track-list')));
  await phone.click('#play');
  await sleep(2);
  await phone.click('#a-here');
  await sleep(1.5);
  await phone.click('#b-here');
  await phone.click('#play');
  await sleep(0.5);
  const { loop } = (await backingTracks()).find(t => t.name === 'Other.flac').settings;
  check(loop.enabled && loop.start > 1 && loop.end - loop.start > 1 && loop.end - loop.start < 3, 'a passage is saved', loop);
  await phone.close();
});

await end();
