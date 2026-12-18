# Meter support: "use the calibrator you already have"

Goal: people can use pretty much any calibrator they own, the way an old Spyder5 works with HCFR today.

## Approach

- The app has its own small **meter driver interface**. Every driver does the same four things:
  1. Report **what the meter can do** (type, brightness ceiling, supported corrections, setup steps needed).
  2. **Set it up** (display type mode, corrections, spectrometer white-tile calibration).
  3. **Take a reading** with a given integration time and number of averaged readings.
  4. Return **XYZ** (plus the spectrum, for spectrometers), with the settings used.
- **First driver: ArgyllCMS, included with the app** (shipped or downloaded on first run, at a pinned version; see [publishing.md](publishing.md)). The user never installs it separately. Argyll already supports most consumer and prosumer meters, and HCFR and DisplayCAL rely on it for most of theirs. The app runs Argyll's `spotread` as a **separate program** in a long-lived session and feeds it commands (look at how DisplayCAL automates Argyll before writing this).
- **More drivers later** for meters Argyll doesn't cover, for example some lab-grade Konica Minolta units, without changing the rest of the app.
- **Manual entry** as the last resort: the user types in readings from an unsupported meter. Slow, but nobody is locked out.

## Meters Argyll covers (roughly)

Check Argyll's current supported list before promising any of these.

| Family | Examples | Notes |
|---|---|---|
| Datacolor | Spyder2–5, SpyderX | Need calibration data extracted from Datacolor's own installer (Argyll `spyd2en` / `spyd4en`). Check SpyderX2 support. |
| X-Rite / Calibrite colorimeters | i1Display Pro, ColorMunki Display, newer Calibrite models | The most common meters. Check which Argyll version supports the newest Calibrite models. |
| Spectrometers | i1Pro 1/2/3, ColorMunki Photo | Accurate color, noisy near black. |
| High-end | Klein K10-A, JETI | Fast and accurate. |

## What differs between meters, and how the app adapts

| Difference | What the app does |
|---|---|
| **Brightness ceiling.** Some older colorimeters can't read HDR highlights; "HL" models go far higher. | Know or test each meter's limit, cap the plan to it, and warn rather than record clipped readings. |
| **Speed near black.** Colorimeters (Spyders especially) need long readings in the dark. | Settle time, integration time and averaging per meter and per brightness level. |
| **Accuracy corrections.** A colorimeter needs a correction for the panel type (quantum-dot, mini-LED, OLED…) to be trustworthy on a wide-gamut TV. | Correction picker with sensible defaults: spectral sample files (CCSS) and matrices made with a spectrometer (CCMX), both via Argyll. Users with a spectrometer can make their own matrix for their TV. |
| **Setup steps.** Spectrometers need white-tile calibration; Spyders need data from the vendor installer. | A guided setup wizard per meter. |
| **Windows USB drivers.** Some meters need Argyll's USB driver instead of the vendor's, and the two can conflict. | Its own wizard step, with a check that the meter is visible to Argyll. |
| **Spectrometer noise in the dark.** | Suggest using a colorimeter for near-black, corrected with a matrix from the spectrometer, if the user has both. |

## Meter setup wizard (first screen of the app)

1. Detect the meter (or let the user pick it).
2. Check drivers; fix or explain if Argyll can't see it.
3. Do any one-time setup (Spyder data from the vendor installer, spectrometer calibration).
4. Pick a correction for the TV's panel type.
5. Take a test reading on a white pattern and show it.

## Honest confidence

Show how much to trust the results, based on meter and correction. For example: "Spyder5, generic correction: color error roughly ±2 to 3" against "i1Display Pro with a matrix from a spectrometer: high". Beginners otherwise trust the numbers too much.

## Licensing

- **ArgyllCMS is AGPL.** Running it as a separate program keeps the app's own code under whatever license is chosen. Building Argyll's code into the app would put the whole app under the AGPL.
- **Including Argyll** (decided, see [decisions.md](decisions.md)) means also offering Argyll's exact source and license text. Downloading it on first run from Argyll's own site, with a pinned version and checksum, is the lighter option. Details in [publishing.md](publishing.md).
- **Vendor calibration data** (Datacolor's Spyder files and similar) is never shipped. The wizard has each user extract it from the installer they already own.

Check the license points with the actual license text before publishing; this is a plain reading, not legal advice.
