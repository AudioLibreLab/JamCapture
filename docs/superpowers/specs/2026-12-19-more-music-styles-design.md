# Bluesy, hip-hop and electro styles: design

Issue: #16 (Web UI: music styles). Rock'n'roll is out, on hold in #36 (Web UI: rock'n'roll style).

## Why

Three more moods, and a classic dark theme whose blue is easier to read (contrast 3.5 on the cards).

## Goals

- **Bluesy**: denim and late night; slab serif; guitar. **Hip-hop**: concrete and graffiti, magenta or pink; narrow
  letters, thick icons; boombox. **Electro**: a screen in a dark club, teal or cyan; monospace, thin icons; sound wave.
- **Classic dark**: lighter blue (`#64b0ff`). Classic light does not change. The "input found" dot is lighter on
  dark cards, the same in every style.
- No red or green accent: red is REC and green is sound. Links and text reach a contrast of 4.5 on the cards and the
  page, in every style (tested); the jazzy light accent is slightly darker for this.
- Fonts already on the device, nothing to download.
- **Style menu**: the style button opens a list of the styles (icon, name, tick). Closes on a choice, Escape or a
  click elsewhere; arrows move in it; Space in it never starts a recording.

## Approaches

1. **Menu (picked).** Shows every choice; one click more than before for the next style.
2. Keep cycling: nothing to learn, but up to five clicks, blind.
3. A choice in Settings: room for previews, but far from the page whose look changes.
