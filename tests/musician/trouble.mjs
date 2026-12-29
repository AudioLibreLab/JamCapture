// When things go wrong: a computer that freezes, a folder that cannot be
// written, wrong names and links.
import { chmodSync, writeFileSync } from 'node:fs';
import { BACKING, check, chooseBacking, end, fileOf, files, GUITAR, killJamCapture, level, LOUD, open, pickUp, read, RECORDINGS, same, sleep, startJamCapture, use } from './lib.mjs';

const server = Number(process.env.SERVER_PID);
const page = await open('/');
pickUp('guitar');

await use('song names', async () => {
  for (const [name, why] of [['.hidden', "'.'"], ['a/b', "'/'"], ['100% rock', "'%'"]]) {
    await page.type('#song', name);
    await page.click('#rec');
    await page.says('#detail', `Invalid character ${why}`);
  }
  same(files(RECORDINGS), [], 'nothing is recorded');
  const long = 'é'.repeat(100);
  await page.type('#song', long);
  await page.rec();
  await sleep(1.5);
  await page.stop();
  check(read(fileOf('é', 'flac')).seconds > 0.5, 'a very long name is recorded and mixed');
});

await use('JamCapture freezes for 5 seconds during a take', async () => {
  await page.type('#song', 'Frozen');
  await page.rec();
  await sleep(2);
  process.kill(server, 'SIGSTOP');
  await sleep(5);
  process.kill(server, 'SIGCONT');
  await sleep(1);
  await page.stop();
  check(read(fileOf('Frozen', 'mkv')).seconds > 7, 'the take is complete', read(fileOf('Frozen', 'mkv')).seconds);
});

await use('the folder cannot be written', async () => {
  chmodSync(RECORDINGS, 0o555);
  try {
    await page.type('#song', 'Locked');
    await page.click('#rec');
    await page.says('#state', 'Not recording', 10);
    await page.says('#detail', 'Nothing could be kept');
  } finally {
    chmodSync(RECORDINGS, 0o755);
  }
  await page.type('#song', 'Unlocked');
  await page.rec();
  await sleep(1.5);
  await page.stop();
  check(read(fileOf('Unlocked', 'mkv')).seconds > 0.5, 'then REC works again');
});

await use('wrong links', async () => {
  await page.click('#backing-change');
  for (const [link, why] of [['nothing', 'not a link'], ['ftp://example.com/a.mp3', 'not a link'], ['http://localhost:1/a.mp3', 'local network are refused']]) {
    await page.type('#link-url', link);
    await page.says('#link-error', why);
  }
});

await use('JamCapture crashes during a take', async () => {
  await page.go('/');
  await page.type('#song', 'Crash');
  await page.rec();
  await sleep(4);
  killJamCapture();
  await page.says('#state', 'JamCapture does not answer', 8);
  await startJamCapture();
  await page.says('#state', 'Ready to record', 8);
  const crash = fileOf('Crash', 'mkv');
  check(read(crash).seconds > 3 && level(crash, 0, GUITAR) > LOUD, 'what was played before is kept');
  await page.type('#song', 'Again');
  await page.rec();
  await sleep(3);
  await page.stop();
  check(level(fileOf('Again', 'mkv'), 0, GUITAR) > LOUD, 'REC works again');
});

await use('JamCapture is closed, its page is not', async () => {
  killJamCapture();
  await page.says('#state', 'JamCapture does not answer', 8);
  await page.click('#rec');
  await sleep(1);
  check(!(await page.text('#card')).includes('fetch'), 'REC says nothing of the browser', await page.text('#card'));
  await startJamCapture();
  await page.says('#state', 'Ready to record', 8);
});

await use('a damaged backing track', async () => {
  writeFileSync(`${BACKING}/Damaged.mp3`, 'not music');
  await chooseBacking('Damaged.mp3');
  await page.go('/');
  await page.says('#backing-name', 'Damaged');
  await page.type('#song', 'Alone');
  await page.rec();
  await page.says('#detail', 'Could not play the backing track');
  same(await page.text('#state'), 'Recording', 'the take goes on');
  await sleep(1);
  await page.stop();
  check(level(fileOf('Alone', 'mkv'), 0, GUITAR) > LOUD, 'and has the guitar');
});

await end();
