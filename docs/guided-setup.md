# Guided setup

What happens between Setup and the first measurements, unless you choose to enter the TV's settings yourself. It came out of the first SDR session on a real TV, which went wrong before any calibration: a list of seven things to do at once was unclear, the picture mode may have been the wrong one, and the readings taken to compare settings weren't saved.

Tested with the demo TV only, not on a real TV yet.

## The screens

Each screen asks for one thing and names the exact file that should be playing. The app does the math.

| | SDR | HDR10 |
|---|---|---|
| 1 | Picture mode, picked while a pattern of this format is playing | the same |
| 2 | Light sensor and energy saving off, Local dimming noted | the same |
| 3 | Backlight: white is measured, and you say if you like it | the same |
| 4 | Color Temperature, compared on 100 % | the picture mode again, as the file changes |
| 5 | The picture mode again, as the file changes | Color Temperature, compared on the patch used for Gain |
| 6 | Gamma, compared on 50 % | Gamma is ST.2084 (PQ), if the TV has the setting |
| 7 | Brightness, Contrast and white balance values, as they are | the same |

**Back** returns to the screen before. **Skip the guided setup** starts measuring with what was entered so far. A setting the TV doesn't have can be passed.

## Choices made here

- **How bright white is, is up to the viewer.** It is measured and never argued with.
- **The look sets the SDR target.** The 50 % gray as a share of white gives the gamma the TV really has. "Keep this look" makes that the target: 2.2 or 2.4 if it is within 0.1 of either, otherwise the measured gamma to one decimal. The name in the TV's menu is only noted, because on the first TV "BT1886" measured about 2.1.
- **Another target** (2.2 or BT.1886) has the user try the TV's Gamma choices until one is within 15 %. If the TV already is, a screen says to leave Gamma as it is, and lets the user try another choice anyway. Without it, the first user who picked another target never saw a place to change Gamma, and wondered. The calibration then doesn't ask about Gamma again.
- **Color Temperature** is good enough under the target error (3 by default). The user is asked for a warmer or cooler choice until one passes, or there is one on each side. White balance does the rest.
- **HDR compares Color Temperature below the TV's peak,** because at its peak a TV can run out of one color.
- **If the picture mode changed with the file,** everything measured until then is set aside and the setup starts again, with the answers filled in.

Everything is part of the session, so it is saved after every step, and a closed app carries on at the same screen. The code is in `internal/guide/prep.go`.
