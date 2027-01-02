# Computer monitors: correcting with a Windows color profile

With HDR on, most monitors lock their color controls. So the app corrects the monitor with a **Windows HDR color profile**, which the graphics card applies to everything on the screen. What a monitor does let you change can be set up [first](#the-monitors-own-settings-first). On one PC (Windows 11, GeForce RTX 5070 Ti) such a profile was seen to reach the desktop and an HDR game, Avatar: Frontiers of Pandora, in borderless and fullscreen.

**Status: measured and corrected on one real monitor** (see below). Otherwise the math and the steps are tested against a simulated one, and the pattern window's pixels on Windows in software.

Windows 11 only. On other systems, and without a meter, the demo works. The code is in `internal/hdr`, the page in `web/static/hdr.js`.

## Steps

1. **Put the meter on the square.** A small square is on top of everything, in the middle of the monitor.
2. **Measure.** About 45 to 50 patterns: grays from black to full white, colors, and some checks. If the active profile already corrects something, a neutral one takes its place meanwhile.
3. **Correct and check.** The app makes the profile, has Windows use it, and measures again. If the result is worse overall, the earlier profile comes back by itself.
4. **Keep it or take it off.** White can also be changed by eye. Either way, a last page says what is on now and what to enter in games.

## The monitor's own settings first

Optional, in HDR only. Setup asks "How should it be corrected?", as with HDR off, and the answer is "With the monitor's own controls first, then a Windows color profile". For a laptop with no other screen connected, it isn't asked in either mode. The less the profile has to correct, the less brightness it costs. **Tested on the simulated monitor only.**

1. **HDR modes.** You pick a mode in the monitor's menu and type its name. 14 patterns later the app has its gray, color and brightness errors. The closest of two or three is recommended. Between two that are about as close (one point), the brighter one wins, and one that is over 25 % brighter than the closest is mentioned. Light that changes with what was shown before counts against a mode, because no correction can remove it.
2. **What can be changed.** You tick what isn't locked in that mode. If that's nothing, the app goes on to measuring.
3. **One setting at a time**, in this order:
   - Dark, Light or Color Enhance and the like: off. Not measured.
   - Local dimming: as you want to use it. Not measured, because the patterns can't judge it: they favor "off", which costs deep blacks.
   - Color temperature: choices are compared like modes. Left out if Red, Green and Blue can be changed.
   - Brightness, then Contrast: up if the middle grays (about 30 to 250 nits) are more than 5 % too dark. **Too bright is left alone**, since the profile can take grays down for free, but can't bring back lost highlights. Exceptions: a picture over twice too bright, and a lower Contrast that doesn't cost peak brightness.
   - Red, Green and Blue, on 50 and 65 % gray. Those that can't go higher are what the others come down to.
4. Then the full measurement and the correction, as always. The settings to keep, and what they were, are listed at the end.

Controls respond unevenly (see [monitors.md](monitors.md#for-the-next-version)). So each change is worked out from the newest one, is at most twice as large, no larger if the last one did much less than expected, and stays between values known to be too low and too high. A control that does nothing is noticed and put back. After 8 tries, or 3 without improvement, the best one is used.

The app's correction, or any other, is off from the first comparison until the monitor was measured. Leaving, quitting, or starting the app again after a crash puts it back. The code is in `guided.go` and `adjust.go`, the page in `hdr-guide.js`.

## Patterns

- HDR10 signal values (PQ, BT.2020, 10 bits), drawn in a window of the app's own with Direct3D 11 (`dxgi_windows.go`, `window_windows.go`). It fills rectangles and uses nothing else of it. Windows is told that they are HDR10 values, which it [doesn't tone map](https://learn.microsoft.com/windows/win32/direct3darticles/high-dynamic-range).
- The patch covers 10 % of the screen, on black. The line along the bottom shows progress.
- The Windows setting for SDR brightness has no effect on them.

## The correction

The monitor is taken to be three channels, each with its own curve, that add up (`model.go`):

- **Matrix:** the color of each channel, fitted to Rec.709 colors at about 100 nits. P3 colors are measured too, but only to check.
- **Curves:** each channel's light for each gray. The profile's curves undo them, so that every gray is neutral and as bright as HDR10 asks.
- **The top:** the plan's steps are too far apart where a monitor runs out of brightness, so the app reads five more grays there. Then it tries mixes of red, green and blue, up to eight, to find the brightest neutral white (`top.go`). The curves end there and stay flat, or the brightest whites would be tinted. If no mix is neutral enough, they end at the brightest gray whose readings can be trusted, which costs peak brightness, and the app says so. The profile tells games the new peak.
- **Just below the top:** the FV43U's light there depends on all three signals together, so curves measured with grays are off. In both saved HDR runs the corrected 70 % gray came out 11 to 13 % too dark, with red 3 to 5 % over. So the app also tries mixes for two whites a little darker than the brightest one, at most four times each (up to 45 seconds more). Tested on a model of the monitor made from those two runs (`near_test.go`): 70 % is then within 3 % of its brightness, and the worst gray near the top is 8 to 10 % off, from 13 to 18 %. What is left is a jump in the monitor's own brightness. The first run on the real monitor (test build 8) got the top wrong: the monitor's light jumps from 529 to 676 nits between two nearly equal mixes, the app's guess for the white in that gap had too much green and blue, and as curves can't go down again, everything from 70 % up came out with 6 % too little red. Now a guess stays between a try that was too dark and one that was too bright, and no darker white may ask for more of a channel than the brightest one. Whites inside the jump can't be shown at their brightness, only without a tint. The next run on the monitor (test build 9) confirmed it: all channels within 1 % of each other from 70 % up, gray error 0.8. The 70 % gray is 11 % too bright (687 nits instead of 620), because it falls in that jump.
- **The dark end:** under 2 nits the meter's color isn't trusted (a Spyder5 misses blue there), so those grays get the color correction of the 2-nit one.

Readings that can't be right, such as a brighter gray measuring darker, stop the calibration with a reason. Drift, and bright colors that don't add up to white, give a note. Grays under 10 nits may be much too dark, because local dimming does that. Refused readings are kept in `hdr/<date>-refused.json` in the sessions folder.

Scores are the same as for TVs: tint of the grays in delta E 2000 relative to the measured peak, and the whole error of the colors relative to white at their level.

## With HDR off

Setup has the same thing for SDR, for people who want to leave the monitor's own controls alone (`sdr.go`). [monitors.md](monitors.md) is about the other way, which changes them. The steps, the undo and the profile format are the same. What differs:

- **Patterns:** plain sRGB signals in the same window: 21 grays, the six full colors and a few mixed ones.
- **Target:** gamma 2.2 (or 2.4, or the sRGB curve), D65 white, and sRGB colors unless that is turned off. Everything is relative to the brightest white that stays neutral, so some brightness is lost.
- **Matrix and curves:** in SDR, Windows decodes the signal, applies the matrix, encodes it again and then applies the curves. Sources differ on whether it uses the sRGB curve or gamma 2.2 for that ([Microsoft](https://learn.microsoft.com/windows/win32/wcs/display-calibration-mhc), [dantmnf](https://github.com/dantmnf/MHC2/blob/master/pipeline.md)). So the matrix leaves grays alone and the curves do all of the white balance: grays then come out right either way.
- **Programs that manage color themselves**, such as browsers and photo editors, read the profile. It describes the corrected monitor: sRGB, or the panel's own colors if those were kept.
- **"Automatically manage color for apps" must be off.** Windows then uses profiles in another way.
- **Loading:** if the profile doesn't show up by itself, the app switches HDR on and off for a moment. On a monitor without HDR it can't. It then says so and puts everything back.

Seen on one PC (GeForce RTX 5070 Ti): a profile with altered curves tinted the desktop, Avatar: Frontiers of Pandora and Bastion with HDR off. On the same PC, the correction took an AORUS FV43U (Color Space on Auto, Red 100, Green 88, Blue 91 from the step-by-step way) from a gray error of 2.0 to 0.3, a color error of 5.9 to 0.5, and grays 21 to 0 % off in brightness. The worst color ended at 1.5. The brightest white went from 296 to 293 nits. So the matrix works in SDR too.

Not known: how it loads on a monitor without HDR, and whether the matrix reaches the mouse pointer, which [others report](https://github.com/dantmnf/MHC2) it may not. On an 8-bit connection, smooth gradients may show faint steps.

## A laptop's own screen

It is called "Built-in screen". It has no menu, so the guided settings are skipped, and the advice is about the charger, automatic brightness and the maker's color app instead. A black level of 0, as on an OLED, is fine in the math. The square to put the meter on is dimmed after 5 minutes.

Tried on an ASUS Zenbook Q539ZD with test build 10 and a Spyder5. SDR: gray error 6.1 to 0.8, color error 5.4 to 0.4, white 246 to 219 nits. HDR stopped after measuring: its grays are about 40 % darker than HDR10 asks for, and a check on the color readings mistook that for a meter that had slipped off. Now that check ignores brightness, as the SDR one always did. With the saved readings the correction works out (`zenbook-hdr.txt`), but it hasn't been measured yet.

With test build 11 and the "Laptop OLED" setting, SDR went from a gray error of 4.9 to 0.5 and a color error of 5.5 to 0.4. HDR stopped at "Windows didn't take the color profile".

**Windows dims HDR on a laptop's own screen** (`dim.go`). With a profile for 1280 nits in use, it told programs 2001 nits at 90 % brightness and 1536 at 100 %. So it seems to take 0.64 and 0.83 of the light, and to say that the screen can do that much more. The factor left at 100 % may come from "HDR content brightness", which wasn't tried. What the app does about it:

- To see whether a profile is in use, it compares what Windows says with the profile after allowing for the dimming. What Windows says must also have changed.
- It works out the dimming from the profile in use while measuring, and stops if that changes on the way.
- The curves in a profile get the picture after the dimming, as far as we can tell, so they are made for that. If this is wrong, the check after the correction comes out worse and the correction is taken off.

Measured with test build 12 at 100 % brightness: gray error 5.4 to 3.4, color error 7.7 to 1.6, brightness of grays 22 to 5 % off, white 526 to 525 nits. The grays came out right up to about 60 % signal, but everything above stayed as green as before.

**The peak in the profile changes the picture on this screen.** With the old profile's 1280 nits, it spread bright whites out and reached its full 525 nits at 78 % signal. With the correction's 401 (481 before the dimming) it got there before 70 %, so the curves, measured with the first, no longer fit. We don't know whether the panel, the graphics driver or Windows does this. Now the app first reads the brightest white and a full white screen, tells Windows those in a neutral profile, measures with that, and keeps the same values in the correction's profile. Games are then told the screen's own peak (about 525), a little above the brightest neutral white (about 480), which is the number the app shows.

With that, in test build 13, the same screen went from a gray error of 5.2 to 0.5, a color error of 12.8 to 1.4, and grays 32 to 0 % off in brightness. White went from 527 to 480 nits, and is neutral.

Open questions:

- ASUS's MyASUS (Splendid) [uses color profiles](https://www.asus.com/us/support/faq/1045740/) for its own modes. It may put them back over the app's, or the other way round.
- Laptop OLEDs, such as the [Samsung panel in the Zenbook Q539ZD](https://www.notebookcheck.net/Asus-Zenbook-Flip-15-Q539ZD-OLED-display-is-40-percent-dimmer-than-what-the-manufacturer-is-advertising.631712.0.html), have red, green and blue pixels, unlike LG's TVs. The run above used the meter setting for the TVs, so its white may be a little off. Setup now has "Laptop OLED" for them, see [screen-type.md](screen-type.md).
- The correction is for one brightness, and laptops change theirs often.

## The profile

[Microsoft's format](https://learn.microsoft.com/windows/win32/wcs/display-calibration-mhc): an ICC profile with an `MHC2` tag (`profile.go`). Learned on a real PC:

- Windows **silently ignores** a profile whose full-screen brightness (`lumi`) is above its peak. The calls succeed and it shows as the default.
- So the app checks that Windows now reports the new profile's brightness values. They always differ a little from the old ones for this reason. If they don't show up in 3 seconds, it switches HDR off and on, which makes Windows read the profile again.
- Programs started inside some other apps get a private copy of the registry. Windows then never sees the change. The check catches that as well.

## Before and after

**See before and after** is on the results page, the last page, the first page (for a correction in use) and under Past results. It switches the correction off and on in Windows, so the whole screen changes, other windows included. The page shows grays and colors to look at, or a picture of your own. The code is in `compare.go` and `web/static/compare.js`.

- **Before** is the monitor without any correction, as it was measured: the app's neutral profile is used, as while measuring. It isn't a profile you had before, if that one corrected something too.
- **The correction always comes back:** on closing it, on closing or reloading the page, on quitting, on starting anything else, and after 5 minutes. After a crash it comes back when the app is started again.
- Each switch checks that Windows really uses the profile, as for a new correction. If Windows doesn't take it by itself, HDR goes off and on, which takes some seconds.
- In HDR, a web page is only as bright as Windows makes SDR content. So the page doesn't show what the correction does to the brightest grays. An HDR video or game in another window does.
- A TV or monitor corrected step by step has its changes in its own menu, which the app can't switch.

Tested on the simulated monitor only, not on Windows yet.

## Past results

Each run is saved in the `hdr` or `sdr` folder of the sessions when a step ends. **Past results**, at the top of the page, lists them together with the step-by-step sessions and opens the same results page, with the scores as they were shown at the time. Runs by v0.3.0 and its test versions are there too. A run is marked "In use now" if its profile is the one Windows has as the default. An older one can't be switched back on, because the app deletes its earlier profiles once a new one has passed. Runs that ended before the monitor was measured, and the demo's runs on a monitor, aren't listed.

## Undo

What to put back is written to `undo.json` in the `hdr` or `sdr` folder of the sessions before anything changes. If a new correction measures worse or its check is stopped, the app's earlier correction comes back, or your own profile if there was none. A profile you picked yourself in the meantime is left alone. After switching back, the app checks that Windows really uses the old profile, the same way as for a new one. Setup has a **Take it off** button for as long as a correction is in use. The app only ever removes profiles whose name starts with “Easy Calibrate”. The name also has the monitor, the brightest white in nits (the number to enter in games) and the date. By hand: Settings › System › Display › Color profile.

## Seen on a real monitor

First run on an AORUS FV43U in HDR 1000 with a Spyder5 (2026-12-31, before correcting): about 30 to 40 % darker than HDR10 asks from 40 % gray up, brightest white 788 nits, red 10 to 15 % low. Red, green and blue added up to white within 2 %.

The same 50 % gray read 62 nits after a darker patch and 51 to 52 after a brighter one, with the same tint. So the grays are read from dark to bright, and a dark gray comes before the colors. The repeats are only compared, and the correction isn't worked out from them.

The first correction on it (GeForce RTX 5070 Ti, matrix and curves both applied) took the gray error from 4.0 to 2.1, the color error from 8.6 to 1.9 and the brightness of the grays from 27 to 2 % off. 20 to 70 % gray came out neutral. 75 % and up kept their tint: the monitor goes from 625 to 788 nits between 75 and 80 % signal, most of it by 77 %, and the app had assumed an even rise. That is why the top is now searched.

With that search, the next run took the gray error from 4.4 to 1.0, with whites neutral up to 100 %. The brightest white went from 763 to 680 nits, because the rest of its light was bluish. The color error went from 8.5 to 2.5. It was 1.9 before; part of that is a change in how the colors are fitted, part is that the monitor itself measured differently (red by 10 %). Neither way of fitting predicts the corrected colors better: the monitor isn't quite three channels that add up, and gives about 20 % less extra light than that predicts when red is pushed up inside a strong red. Getting colors closer would take a second round that starts from the readings after correcting.

## Not known yet

- How accurate a Spyder5 is at several hundred nits and on a quantum dot panel. Nothing the app measures can tell, which is why white can be changed by eye.
- Whether graphics cards other than the one above apply the matrix as documented. The check after correcting would show it.
- How much local dimming changes the result for real pictures, which aren't a patch on black. It can make the dark grays measure too dark, and lifting them would then make shadows too bright in a brighter scene. The app gives a note when they are far off, and brightness correction can be turned off. The check after correcting uses the same patches, so it can't show this.
