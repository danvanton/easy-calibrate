# Computer monitors

This page is about calibrating with HDR off. With HDR on, or to leave the monitor's own controls alone, it works differently: see [monitors-hdr.md](monitors-hdr.md).

Choose "A computer monitor" in Setup. The app shows the patterns on the monitor itself, full screen in the browser, and reads them one after another. It stops only when there is a setting to change. No USB stick.

**Tried on one real monitor**, an AORUS FV43U with a Spyder5 (2027-01-01). Gray error went from 7.6 to 2.1. Color error only went from 5.1 to 4.0, because its color space was on Auto, which shows far more than sRGB: Hue and Saturation took green from 44 to 28 % too strong and made it 15 % darker. The app now says so when a color is that far out. Grays from 10 to 50 % measured 38 % too bright with the monitor's own Gamma 2.2.

## How it works

- **The page that shows the patterns takes the readings**, because only it knows what is on the screen (`web/static/screen.js`). It changes the pattern, waits 1.5 seconds for the panel to settle, asks the server for a reading, and goes on. After a setting was changed it first counts down 5 seconds, so the monitor's menu can be closed.
- **One screen:** the step card comes up beside the pattern when it is needed, and nothing but the pattern is lit while reading. **Two screens:** the patterns run in a second window on the monitor, and changes can be entered in either one.
- It pauses when full screen ends, when the window is hidden, when a reading fails, and when a reading looks wrong (the meter slipped, say). A reading during which the pattern was no longer up is thrown away and taken again.
- Patterns are 8-bit sRGB colors, and targets are worked out from the rounded value.

## What differs from a TV

- **HDR off.** What a browser shows in HDR mode depends on Windows, the browser and the monitor together, so [HDR](monitors-hdr.md) has a pattern window of its own.
- **Brightness is left alone.** On a monitor it is the amount of light, so it is set before starting.
- **Red, Green and Blue** are one control each, usually from 0 to 100 and already at the top. The app never asks for more than the highest value: it brings the other colors down. They are judged on white (100 %), since there is no Offset or multi-point white balance.
- **The app may overshoot** when a control does little at first and more later. On an AORUS FV43U, Green 100 to 95 took 1.8 nits off and 95 to 86 took 33. It recovers after a few more changes. Not fixed yet.
- **Colors** have Hue and Saturation, and no Brightness. They may start at 50 instead of 0, so without a value in Setup the app asks what the monitor shows before the first change.
- The target is gamma 2.2 by default.

## What can spoil the readings

The app guides the monitor's own controls and makes no color profile, because that keeps the most brightness and works on every computer. (Ordinary profiles are also ignored by games; the Windows 11 kind in [monitors-hdr.md](monitors-hdr.md) is not.) The patterns therefore have to reach the monitor unchanged.

| Cause | What the app does |
|---|---|
| Windows or macOS HDR | Warns if the browser reports it. Some laptop screens always do, so it can be ignored. |
| A color profile or Windows color management | Warns if the browser reports a wide-gamut screen, and always asks to set sRGB. A profile for a screen close to sRGB **can't be detected** by the page. |
| Contrast themes, inverted colors, extensions that recolor pages | Detected. Reading stops if the square doesn't have the color it was given. |
| Night light, f.lux, True Tone | Can't be detected; the app asks. |
| The monitor's local dimming, dynamic contrast, low blue light | Can't be detected; the app asks. |
| Another window over the square | Can't be detected unless the reading comes out wrong; the app asks. |

An old color profile shouldn't be put back afterwards: it describes the monitor with its old settings.
