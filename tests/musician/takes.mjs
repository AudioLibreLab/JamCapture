// Recording: a first take, playing over it, two tabs, a cable that comes out.
import { BACKING, check, chooseBacking, end, fileOf, files, get, GUITAR, level, LOUD, makeSound, MIC, open, pickUp, plug, QUIET, read, RECORDINGS, same, sleep, tone, until, unplug, use } from './lib.mjs';

const page = await open('/');
let guitar = pickUp('guitar');
const song = "Été à l'ombre";

await use('a first take', async () => {
  await page.type('#song', song);
  await page.rec();
  await until('a green light for the guitar', 8, async () => await page.light('guitar') === 'green');
  same(await page.light('mic'), 'blue', 'a silent mic has a blue light');
  await sleep(3);
  await page.stop();
  same(read(fileOf(song, 'mkv')).tracks, ['guitar', 'mic', 'backingtrack'], 'one track for each channel');
  check(level(fileOf(song, 'mkv'), 0, GUITAR) > LOUD, 'the guitar is on its track');
  check(level(fileOf(song, 'mkv'), 1, GUITAR) < QUIET, 'and not on the one of the mic');
  check(level(fileOf(song, 'flac'), 0, GUITAR) > LOUD, 'the mix has the guitar');
  await page.says('#latest-list', song);
});

await use('playing over the first take', async () => {
  guitar.kill();
  const mic = pickUp('mic');
  await page.click('[data-backing-on]');
  await page.says('#backing-name', song);
  await page.type('#song', 'Over');
  await page.rec();
  await page.says('#apps-playing', 'Chrome');
  await sleep(6);
  await page.stop();
  mic.kill();
  const over = fileOf('Over', 'mkv');
  check(level(over, 2, GUITAR) > LOUD, 'the first take is on the backing track');
  check(level(over, 1, MIC) > LOUD, 'the mic is on its track');
  check(level(over, 0, GUITAR) < QUIET, 'the guitar, silent, has nothing');
});

await use('a click on Recordings during a take with a backing track', async () => {
  makeSound(`${BACKING}/Long.wav`, tone(900), 30);
  await chooseBacking('Long.wav');
  await page.go('/');
  await page.type('#song', 'Stay');
  await page.rec();
  await sleep(5);
  page.stays = true;
  await page.click('.nav a[href="/recordings"]');
  await sleep(4);
  same(page.asked, 1, 'asked once');
  await page.stop();
  page.stays = false;
  const take = fileOf('Stay', 'mkv');
  check(level(take, 2, 900, read(take).seconds - 2, 1.5) > LOUD, 'staying, the backing track goes on');
  await page.click('#backing-switch'); // the next takes are without it
});

await use('a double click on REC, then on STOP', async () => {
  const before = files(RECORDINGS).length;
  await page.click('#rec', { times: 2 });
  await page.says('#state', 'Recording', 15);
  await sleep(2);
  await page.click('#rec', { times: 2 });
  await page.says('#state', 'Ready to record', 30);
  await sleep(2);
  same(await page.text('#state'), 'Ready to record', 'nothing starts again');
  same(files(RECORDINGS).length, before + 2, 'one take: its tracks and its mix');
});

await use('STOP as soon as it records', async () => {
  for (let i = 0; i < 3; i++) {
    // Faster than a hand: the click comes with the word.
    await page.js(() => {
      const state = document.getElementById('state');
      new MutationObserver((_, me) => {
        if (state.textContent !== 'Recording') return;
        me.disconnect();
        const stop = setInterval(() => {
          const rec = document.getElementById('rec');
          if (!rec.disabled) { clearInterval(stop); rec.click(); }
        }, 5);
      }).observe(state, { childList: true, characterData: true, subtree: true });
    });
    await page.click('#rec');
    await sleep(3);
    same([await page.text('#state'), await page.text('#detail')], ['Ready to record', ''], 'no error');
  }
});

await use('the page is loaded again, another tab stops', async () => {
  await page.type('#song', 'Tabs');
  await page.rec();
  await sleep(4);
  await page.go('/');
  await page.says('#state', 'Recording');
  check(Number((await page.text('#timer')).split(':')[1]) >= 4, 'the time goes on', await page.text('#timer'));
  const other = await open('/');
  await other.stop();
  await other.close();
  await page.front();
  await page.says('#state', 'Ready to record');
  await page.says('#latest-list', 'Tabs');
  check(level(fileOf('Tabs', 'flac'), 0, GUITAR) < QUIET, 'the take is there, the guitar was silent');
});

await use('the cable of the guitar comes out, and back', async () => {
  guitar = pickUp('guitar');
  await page.type('#song', 'Cable');
  await page.rec();
  await sleep(3);
  unplug('guitar');
  guitar.kill();
  await page.says('#detail', 'guitar: not connected', 10);
  same(await page.light('guitar'), 'grey', 'its light goes out');
  plug('guitar');
  await sleep(0.5);
  guitar = pickUp('guitar');
  await until('the guitar to be heard again', 10, async () => await page.light('guitar') === 'green');
  same(await page.text('#detail'), '', 'the warning goes away');
  await sleep(2);
  await page.stop();
  const cable = fileOf('Cable', 'mkv');
  check(level(cable, 0, GUITAR, read(cable).seconds - 1.5, 1) > LOUD, 'the end of the take has the guitar');
});

await use('a missing guitar: cancel, or record without it', async () => {
  unplug('guitar');
  await until('the light to be grey', 10, async () => await page.light('guitar') === 'grey');
  await page.click('#rec');
  await page.says('#ask-text', 'guitar: not connected');
  await page.click('#ask-cancel');
  await page.says('#state', 'Ready to record');
  await page.type('#song', 'Without');
  await page.click('#rec');
  await page.says('#ask-text', 'guitar: not connected');
  await page.click('#ask-record');
  await page.says('#state', 'Recording');
  await sleep(2);
  await page.stop();
  same((await get('/api/latest-recording')).files.length, 1, 'there is a take');
});

await end();
