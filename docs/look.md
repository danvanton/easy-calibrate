# How the app looks, and why

The look is called "Picture guide". Every step has a drawing of what to do: the pattern with the meter on it, or the menu with the line to change lit and its old and new value. Under it is one instruction and one main button. The app is used in a dim room, on a laptop or a phone, by someone who is also holding a TV remote.

Tested with the demo only, in Chromium at phone and laptop size.

## Rules to keep

- **One instruction and one main button at a time.** Everything else is behind "It says something else", "See the measurement" and "Something wrong?" (skip, leave a setting as it is). The one exception is redoing the last reading, which is always in view below the step: playing the wrong file is the easiest mistake to make, and in the first TV calibration the button was too hidden.
- **The first line says what to do with what number:** "Lower Brightness to 47". Why comes after it, smaller.
- **Setup asks one question per screen.** To add one, add a `.page` to `index.html` and a line to `PAGES` in `web/static/setup.js`, which says when it applies.
- **The bar at the top has six stages:** Setup, First look, Brightness, Grays, Colors, Check. Correcting a monitor by color profile has four, or five with its own HDR settings first.
- **Backgrounds are true grays,** without a tint, because the eye adapts to whatever is around the picture. Red, green and blue only stand for the three channels. Green and amber text means good or off target, and the words say so too.
- **Nothing changes around a pattern that is being measured.** The pattern screens (`screen.js`, `hdr.js`) keep their black surroundings.
- **The menu drawings are sketches.** They use the names in the TV's profile, and dash the ones that come from similar models. Don't draw them as if they were a screenshot.
- **It works without a mouse and with a screen reader.** When another screen comes up, the focus goes to its heading (`focusHeading` in `app.js`). Things to press are at least 44 pixels high, a set of choices is named by its question, and everything fits a window 320 pixels wide. Contrast is checked with axe-core.
- **No files from other servers.** The font, Atkinson Hyperlegible, is in `web/static/fonts`, with its license. Its digits are hard to mix up, and it has a slashed zero.

## Where things are

| File | What it has |
|---|---|
| `setup.js` | The order of the questions, and the list of answers |
| `screentype.js` | The question about the kind of screen, and what the meter is set to (see [screen-type.md](screen-type.md)) |
| `pictures.js` | All drawings, and the stages bar |
| `app.js` | The step card, the report |
| `hdr.js`, `hdr-guide.js` | Correcting a monitor with a color profile, and setting it up in HDR before that |
| `compare.js` | Before and after on the screen itself, for a monitor's color profile |
| `results.js` | Past results: the list, and one calibration from before |
| `graphs.js` | Graphs |
| `style.css` | Colors and sizes, as variables at the top |
