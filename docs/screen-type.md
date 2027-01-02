# What kind of screen is it?

A colorimeter sees color through filters that don't match the eye exactly. How far off it is depends on what lights the screen, so meters have settings for some kinds of screen, and take a correction file for others. Setup asks for the kind in plain words, after the meter. The demo doesn't ask.

"I don't know" leaves the meter at its usual setting, which is what the app always did before. It is the answer until someone picks another, unless the app knows the model (`screen` in its [profile](tv-profiles.md)): then that is filled in, and marked as a suggestion.

## What the answer does

The app runs `spotread -?`, which lists what the meter that is plugged in can be set to, and looks for a setting made for that kind of screen (`internal/meter/screen.go`).

- **There is one:** it is used (`-y`).
- **There is none:** the meter stays at its usual setting, and the app says so. It doesn't pick a near miss, because that can be worse and nobody would notice.
- **A correction file was chosen:** it is used instead (`-X`). The app keeps a copy in the `corrections` folder next to the sessions.

| Screen | Spyder5 | Spyder5 with the maker's settings | Display Pro family with the maker's settings |
|---|---|---|---|
| Ordinary LED | – | LCD, White LED Backlight | LCD White LED |
| Older LCD | – | LCD, CCFL Backlight | LCD CCFL |
| Wide color LED | – | – | LCD PFS Phosphor, if it is among the maker's files |
| Plasma or tube | Generic Refresh Display | the same | Refresh display |
| Quantum dot, OLED, QD-OLED | – | only if a file for it is added | only if a file for it is added |

The Spyder5's settings are from ArgyllCMS 3.5.0's source (`spyd2.c`), and the Display Pro's from its documentation. The first column was checked with a real Spyder5 on Windows on January 1, 2027. The others haven't been checked on a real meter.

OLEDs come in kinds whose light differs, so they are asked for apart. "OLED TV or monitor" takes a file for white OLEDs (WOLED), as in LG's TVs. "Laptop OLED" takes one for OLEDs with red, green and blue pixels. Until test build 10 there was only "OLED", and an ASUS Zenbook was measured with the file for an LG TV. How much that changed its white isn't known.

## Correction files

Only `.ccss` files can be picked. They describe the light of a screen, and suit a Spyder4, a Spyder5 and the i1Display Pro family. A `.ccmx` file only suits the kind of meter it was made with, and `spotread` doesn't check that, so it takes the path field under "Other settings of the meter".

Owners share files in [DisplayCAL's database](https://colorimetercorrections.displaycal.net/). On January 1, 2027 it had several for the FV43U and none for the U8H. No license is given there, so the app links to it and ships none. ArgyllCMS's own source has two, for a CRT and a 2016 MacBook Pro, which are no use here.

Go by the model, not by the backlight a file names. The three tried for the FV43U say "PFS Phosphor" or "GB-R Phosphor", but the two looked at have one smooth red peak at 630 nm, about 25 nm wide. That fits quantum dots, as Gigabyte says. PFS phosphor has separate peaks near 613, 631 and 648 nm.

On January 1, 2027, those three were tried with a real Spyder5 on an FV43U with HDR off:

| | No file | With a file |
|---|---|---|
| White, x and y | 0.3112, 0.3296 | 0.3170 to 0.3179, 0.3323 to 0.3327 |
| White, nits | 287 | 291.5 |
| Change (delta E 2000) | | white 3 to 4; red, green and blue under 1 |

So the files agree with each other, and the Spyder5's usual setting reads this screen cooler than they do. Which is right isn't known: a file can't correct a fault in the meter itself.

## What is recorded

A session and a saved profile keep the answer, the meter's setting with its name, and the correction file. The letters in `spotread`'s list change when settings are added, so an earlier choice is found again by name. Readings taken with different settings can't be compared: when Setup was filled in from an earlier calibration and the answer is changed, it says so. A monitor corrected by color profile has it in the meter line of its record.

## Not known yet

- Whether a Calibrite Display Pro HL works. ArgyllCMS doesn't name it. Owners [report](https://hub.displaycal.net/forums/topic/fix-display-pro-hl-and-instrument-access-failed/) that it does, some after trouble with version 3.0.1. The app ships 3.5.0.
- Whether ArgyllCMS finds the files of Calibrite's own software. It looks in X-Rite's folders.
- With two meters plugged in, the app reads the first one in ArgyllCMS's list, and says so.
