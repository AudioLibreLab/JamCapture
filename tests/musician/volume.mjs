// Backing tracks that are not equally loud: recorded at the same level, and
// lower with the volume of the track.
import { BACKING, backingTracks, check, chooseBacking, end, fileOf, level, makeSound, open, same, sleep, use } from './lib.mjs';

makeSound(`${BACKING}/Loud.flac`, '0.9*sin(2*PI*700*t)', 20);
makeSound(`${BACKING}/Quiet.flac`, '0.05*sin(2*PI*700*t)', 20);

const recorded = {};
async function record(name, page) {
  await page.rec();
  await sleep(8);
  await page.stop();
  return level(fileOf(name, 'mkv'), 2, 700, 4, 3);
}

await use('a loud track and a quiet one', async () => {
  for (const name of ['Loud', 'Quiet']) {
    await chooseBacking(`${name}.flac`);
    const page = await open('/');
    recorded[name] = await record(name, page);
    await page.close();
  }
  check(Math.abs(recorded.Loud - recorded.Quiet) < 2, 'recorded at the same level (25 dB apart in the files)', recorded);
});

await use('the volume, set on the Practice page', async () => {
  await chooseBacking('Loud.flac');
  const practice = await open('/practice');
  await practice.choose('#volume', '50');
  await practice.go('/practice');
  same([await practice.value('#volume'), await practice.text('#volume-value')], ['50', '50 %'], 'remembered');
  await practice.close();
  const page = await open('/');
  same(await page.value('#backing-volume'), '50', 'the same on the Record page');
  await page.choose('#backing-volume', '25');
  same((await backingTracks()).find(t => t.name === 'Loud.flac').settings.volume, 25, 'saved from there too');
  await page.type('#song', 'Lower');
  const lower = await record('Lower', page);
  check(Math.abs(recorded.Loud - lower - 12) < 2, 'recorded 12 dB lower', { before: recorded.Loud, lower });
  await page.choose('#backing-volume', '200');
  await page.type('#song', 'Higher');
  const higher = await record('Higher', page);
  check(Math.abs(higher - recorded.Loud - 6) < 2, 'or 6 dB higher', { before: recorded.Loud, higher });
  await page.close();
});

await end();
