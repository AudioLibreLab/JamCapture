// When things go wrong: a computer that freezes, a folder that cannot be
// written, wrong names and links.
import { chmodSync } from 'node:fs';
import { check, end, fileOf, files, open, pickUp, read, RECORDINGS, same, sleep, use } from './lib.mjs';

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

await end();
