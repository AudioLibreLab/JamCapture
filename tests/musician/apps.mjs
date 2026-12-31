// Music from another app: add it in Settings, auto takes, what is refused
// during a take.
import { BACKING, check, chooseBacking, end, fileOf, files, level, LOUD, makeSound, open, pickUp, play, read, RECORDINGS, same, sleep, tone, until, use, WORK } from './lib.mjs';

makeSound(`${WORK}/long.wav`, tone(700), 60);
makeSound(`${WORK}/two-songs.wav`, `${tone(500)}*(lt(t,11)+gt(t,17)*lt(t,28))`, 30);
const settings = await open('/config');
const record = await open('/');

await use('the player is added as a backing source', async () => {
  const player = play('jc_speakers', `${WORK}/long.wav`);
  const add = async () => {
    const choice = await until('the player in the list', 8, async () => {
      await settings.click('#refresh-playing');
      await sleep(0.5);
      return settings.js(() => [...document.querySelectorAll('#source-pick option')].filter(o => /pw-(play|cat)/.test(o.textContent)).map(o => o.value)[0]);
    });
    await settings.choose('#source-pick', choice);
    await settings.choose('#source-role', 'backing');
    await settings.type('#source-name', 'Player');
    await settings.click('#add-source');
  };
  try {
    await settings.front();
    await add();
    await settings.says('#source-hint', 'Player added');
    await settings.says('#sources', 'Player');
    await add();
    await settings.says('#source-hint', 'already exists');
  } finally {
    player.kill(); // the next recording would have it
  }
});

await use('two songs in one session, Settings refuse to change', async () => {
  pickUp('guitar');
  await record.front();
  await record.click('#auto-takes');
  await record.type('#song', 'Session');
  await record.rec();
  await sleep(1);
  const player = play('jc_speakers', `${WORK}/two-songs.wav`);
  const over = new Promise(r => player.on('exit', r));
  await record.says('#apps-playing', 'Player');
  await settings.front();
  await settings.click('[data-activate]');
  await settings.says('#note', 'locked');
  await settings.click('[data-source=chrome]');
  await settings.says('#note', 'recording session is active');
  check(await settings.js(() => document.querySelector('[data-source=chrome]').checked), 'the refused tick comes back');
  await settings.says('.menu a[href="/"]', 'Recording');
  await over;
  await record.front();
  await record.stop();
  const takes = files(RECORDINGS).filter(f => /-take\d\d\.mkv$/.test(f));
  same(takes.length, 2, 'two takes');
  check(takes.every(f => { const s = read(`${RECORDINGS}/${f}`).seconds; return s > 12 && s < 20; }), 'each as long as its song', takes.map(f => read(`${RECORDINGS}/${f}`).seconds));
  same(files(RECORDINGS).filter(f => /-take\d\d\.flac$/.test(f)).length, 2, 'both mixed');
  await record.says('#latest-list', 'Session-take02');
});

await use('the browser is not ticked in Settings', async () => {
  await settings.front();
  await settings.click('[data-source=chrome]');
  await sleep(0.5);
  makeSound(`${BACKING}/Tune.wav`, tone(900), 20);
  await chooseBacking('Tune.wav');
  await record.front();
  await record.go('/');
  await record.says('#browser-ask-text', 'The sound of Chrome is not recorded');
  await record.click('#browser-ask-tick');
  await sleep(0.5);
  check(!await record.sees('#browser-ask'), 'one click is enough');
  await record.type('#song', 'Tick');
  await record.rec();
  await sleep(5);
  await record.stop();
  check(level(fileOf('Tick', 'mkv'), 2, 900) > LOUD, 'the backing track is recorded');
});

await use('in French', async () => {
  await settings.front();
  await settings.choose('#language', 'fr');
  await settings.says('.nav', 'Réglages');
  await record.go('/');
  await record.says('#state', 'Prêt à enregistrer');
  await record.type('#song', 'a/b');
  await record.click('#rec');
  await record.says('#detail', "Caractère '/' interdit");
});

await end();
