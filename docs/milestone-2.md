# Milestone 2: guided color and optional fine-tuning

Goal: after the grayscale, calibrate red, green, blue, cyan, magenta and yellow with the TV's color tuner (Hue, Saturation and Brightness per color), guided one change at a time like the grayscale.

It uses the same USB files, meter and guided flow as [milestone 1](milestone-1.md). It has been run only against the simulated TV, not on a real TV or meter.

## The flow

1. **Setup:** "Calibrate colors too" is on by default. Turn it off for a picture mode without a color tuner.
2. **Before sweep:** the gray steps, then the color files.
3. **Grayscale,** as in milestone 1. It goes first because white balance shifts every color.
4. **Fine-tuning question:** go further on the grays, or carry on (see [Fine-tuning the grays](#fine-tuning-the-grays)).
5. **Color reference:** one reading of the White color file.
6. **Each color:** read, make the suggested change, read again, until the stop rule ends it. Primaries first, then secondaries, since those are mixes of the primaries. "Leave red as it is" and "Skip all remaining colors" are always there.
7. **Final sweep and report,** with a chromaticity chart of target, before and after. Fine-tuning can also be started from here.

## Color files

Seven more files, numbered after the gray steps: White, Red, Green, Blue, Cyan, Magenta, Yellow. Sticks made with milestone 1 need them added.

| Signal | Level | Colors |
|---|---|---|
| SDR | 75 % | Rec.709 at full saturation |
| HDR10 | 50 % PQ (about 92 nits) | P3 at full saturation, inside a Rec.2020 signal |

HDR10 uses P3 because no TV covers all of Rec.2020 and HDR films are graded in P3. Both levels stay clear of clipping and tone mapping. The Y, Cb and Cr code values of every file are checked after encoding, and targets are worked back from the rounded codes, so 10-bit rounding doesn't count as error.

## How colors are scored

- **Error** is delta E 2000 against the target color, including its brightness. The pass threshold is the same as for grays (under 3.0 by default).
- **Brightness** is relative to the measured White color file. If the TV tracks 10 % too bright at that level, that is a tracking error, which the color tuner can't fix, so it isn't counted against every color.
- **CIELAB white** is the measured peak white for SDR, as for the grays. For HDR10 it is the White color file (about 92 nits): against a 1000 nit peak the colors would be so dark that visible errors would hardly score.

## What to change

For each control the app keeps what one click does to lightness, chroma and hue. It predicts the error after every possible change of one control and suggests the best.

- Until a control has been tried, the effect is assumed and the first change is at most 5 clicks.
- After that the measured effect is used. This also covers controls that move more than one thing, such as Saturation that darkens the color.
- TVs differ in which way Hue turns, so the first Hue change may go the wrong way. The next reading shows it and the app reverses.

## When to stop

| Signal | Message |
|---|---|
| Error under the goal (Quick: the threshold; Thorough: 1.0) | Within target. |
| Passing, and what's left is within meter noise | Good enough: smaller than your meter can see. |
| Passing, and no change is predicted to help by 0.15 or more | Good enough: one more click would overshoot. |
| Not passing, and no change is predicted to help, or the last three didn't | This is as close as the TV's own controls get it. |
| Passing, and the last changes barely helped | Good enough: the last changes barely helped. |
| 12 changes | Stopped after many adjustments. |

If an earlier reading was clearly better than the last one, the app first asks for those values back.

## Fine-tuning the grays

The 2-point grayscale tunes one bright and one dark patch, so steps in between or above can still miss. Fine-tuning uses the TV's 10- or 20-point white balance to adjust red, green and blue at each step. It is always the user's choice: asked after the basic grayscale, and offered again with the report.

- It goes from 100 % down, since peak white is what the other steps are scored against.
- Every step is read. Steps already under 1.0 are left alone; the others are adjusted toward 1.0 whatever the Quick or Thorough setting, with the same stop rule as colors.
- "Leave this step" and "Stop fine-tuning" are always there. What was already changed is kept and shows in the report.
- What a click does is learned per channel and carried from step to step.
- Started from the report, it measures everything again afterwards, but doesn't redo the colors.
- It covers the steps there are pattern files for. A 20-point menu needs the 5 % gray files; with the 10 % files, the steps in between are left alone, which on some TVs makes them uneven.

## Known limits

- Neighboring multi-point steps overlap on real TVs. Each is tuned once, so a later step can shift an earlier one a little; the final sweep shows it.
- Multi-point values are assumed to start at 0. If the TV shows something else, move by the same number of clicks; the report's value is then relative.

- The thresholds and first-guess click sizes are starting points, to tune with real sessions.
- Quick stops as soon as a patch is under the threshold, so meter noise can put a patch that ended at 2.9 just over it in the final sweep.
- One round of colors. If changing one color disturbs another on a real TV, the final sweep shows it but the app doesn't go back.

## Not in this milestone

Saturation steps and a ColorChecker-style set, peak brightness and clipping, and delta E ITP. Per-TV menu paths were added afterwards: see [menu directions per TV](tv-profiles.md).

## Redoing a reading

Added after the first session on a real TV, where Read was pressed before the next pattern was playing.

- The app keeps the state of the guidance before each of the last 40 readings. Redo goes back to it, so stop decisions and learned click effects from the bad reading are gone. Redoing repeatedly goes further back.
- Menu changes entered after the bad reading are kept, since the TV still has them. They count as changes made before the new reading.
- Steps of a sweep don't build on each other, so any of them can be redone alone while that sweep is the newest thing measured, including from the report.
- Discarded readings stay in the session file under `discarded`.
- Sessions started in v0.1.0 have no saved states, so in those only sweep readings can be redone until new readings are made.
- The "was the TV still playing…" question compares a reading with the one before it. It doesn't ask when the two patterns can look the same: near black (5 % and below), and above an HDR TV's peak. Until the peak has been measured it assumes 250 nits, so in the first HDR10 sweep it can't notice a missed change above 60 %.
