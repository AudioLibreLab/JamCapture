# Save several loops for a song: design

Issue: #72 (Practice page: save several loops for a song).

## Why

A song has several passages worth practising (intro, solo, bridge), and placing one by ear takes minutes. Only one is kept today.

## Practice page

    [Hear A] [Hear B → A]     [2 s ▾]
    Intro   [Solo ✎ 🗑]   Bridge       update Solo   + save

- **+ save** keeps the current A, B and speed under a name: "Loop 1" is proposed, Enter accepts it.
- **A name** loads its A, B and speed, and plays from A if the track plays. It lights up.
- **update Solo** appears when A, B or the speed is no longer the one of the lit loop. Nothing changes a saved loop by itself.
- The pencil renames the lit loop, the bin deletes it.
- **undo** covers it all: load, save, update, rename, delete.
- The loops are in the order of the song. The row appears once A and B are set, or when the song has loops.

## Rules

- 50 loops for a song at most, names of 1 to 40 characters, two loops of a song never have the same name.
- Key and tuning stay those of the song. REC plays the loop on the screen, as before.

## What is saved

In `conf.yaml` of the backing tracks folder, with the other settings of the track, so they follow a rename and are seen from every device:

    tracks:
      Blues.mp3:
        loop: {enabled: true, start: 62.5, end: 74.31}
        speed: 60
        loops:
          - {name: Solo, start: 62.5, end: 74.31, speed: 60}

- A request without `loops` leaves them as they are: a page opened before the update, or one that did not change them, does not erase them.

## Approaches

1. **`conf.yaml` (picked).** Already there, already follows renames and the trash, written safely.
2. A file beside each song. The loops travel with a song copied by hand, but the folder fills up, and a rename by hand leaves an orphan.
3. Inside the audio file. Backing tracks are mostly MP3, FLAC or WAV, and JamCapture never modifies them.
4. In the browser. Lost on another device.

## Non-goals

Playing loops one after the other, sharing them, a key for each loop.
