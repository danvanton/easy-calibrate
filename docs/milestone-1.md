# Milestone 1: laptop build, Spyder5, USB patterns, guided grayscale

> Changed since the first session on a real TV: see [milestone 3](milestone-3.md) for how changes are now suggested, the order of the steps, and when Quick stops.

Goal: calibrate the grayscale (2-point white balance) of a Hisense 55U8H with a Spyder5, using pattern files on a USB stick played in the TV's own media player, guided one step at a time.

## What's in it

| Part | Where | Notes |
|---|---|---|
| Controller and web UI | `cmd/easycal`, `internal/server`, `web/` | One Go binary that serves the UI. Runs on Windows, macOS and Linux (and builds for Linux ARM, for the Pi later). |
| Meter driver | `internal/meter` | ArgyllCMS `spotread` run as a separate program, plus a simulated meter and TV for trying the app without hardware. |
| Pattern files | `internal/patterns` | Gray steps as HEVC Main 10 files, HDR10 or SDR, with unique numbered names and embedded titles. |
| Guidance | `internal/guide` | What to play, when to read, which control to change and by how much, and when to stop. |
| Color math | `internal/colorsci` | delta E 2000, CCT, RGB balance, PQ, BT.1886. |
| Sessions | `internal/session` | Setup, start and end snapshots, every reading (with spotread's raw line) and every menu change, saved after each step. |

## The guided flow

1. **Setup:** TV, input, picture mode, signal (HDR10 or SDR), color temperature preset, other settings as they are now, and the current white balance values. This is the start snapshot.
2. **Pattern files:** the app writes one file per gray step. Copy the folder to a USB stick.
3. **Before sweep (optional, on by default):** play each file in turn and press Read.
4. **Meter noise:** three readings of the Gain patch, to learn how steady the meter is.
5. **Gain:** on the 80 % patch. The app reads, then says, for example, "Lower Blue Gain by 2 (from 0 to -2)". You change it on the TV, enter the value you set, and press Read again on the same pattern.
6. **Offset:** the same on the 20 % patch.
7. **Another round** if Gain no longer passes after the Offset changes (they interact), up to 3 rounds.
8. **Final sweep** and the before and after report, with the settings to keep.

Pattern changes are by remote: the app names the file to play at each step. Automatic "pattern changed" detection is planned, not in this milestone.

## How errors are measured

- **Error (delta E 2000)** for a gray step is the white balance error: the reading compared with D65 at the reading's own luminance, in CIELAB relative to the TV's measured peak white (as Calman and HCFR score it, so dark grays read lower for the same tint). Sessions without a before sweep start with one 100 % reading for that white. That is what Gain and Offset fix. The pass threshold is under 3.0 by default (adjustable; 1.0 is the strict option).
- **Luminance tracking** is shown separately against the format's target: PQ for HDR10 (capped at the TV's measured peak, where it tone maps), BT.1886 or a power gamma for SDR. It is informational in this milestone, since 2-point Gain and Offset are not the controls that fix tracking.
- **RGB balance** is the reading in linear R, G, B relative to its luminance (Rec.2020 primaries for HDR10, Rec.709 for SDR). A perfect gray is 100 / 100 / 100.
- 0 % (black) is shown but not scored.

## Which control to suggest

The channel furthest from 100 % is moved, in the direction that brings it back. The number of clicks is the deviation divided by how much one click moves that channel. That sensitivity starts at 1 % per click for Gain and 1.5 % for Offset, and is learned from your own changes as you go (each change is logged with the readings before and after it).

## When to stop

After every reading the app checks, in this order:

| Signal | Rule | Message |
|---|---|---|
| Within target | error under the goal (Quick: the pass threshold; Thorough: 1.0) | Within target. |
| Below meter noise | error within the noise spread measured at the start, or the last two changes both moved it by less than that spread (and it already passes) | Good enough: further changes are smaller than your meter can see. |
| Next step would overshoot | one click moves the channel by more than twice what's left | Good enough: one more click would overshoot and make it worse. |
| Progress has flattened (Quick only) | error dropped by less than 0.3 over the last two changes (and it already passes) | Good enough: the last changes barely helped. |
| Gain and Offset trading error | still not settled after 3 rounds | The app recommends the round with the best combined error. |

Thorough keeps going toward 1.0 until overshoot or noise ends it, with a safety limit of 12 changes per patch and round. All thresholds are starting points to tune with real sessions.

## Pattern files

- 3840x2160, 24 fps (60 for the videos with many patterns), HEVC Main 10 in MP4 (`hvc1`), a 10 % window on video black by default (full field and other sizes available).
- Code values follow the usual 10-bit limited range naming: C64 (0 %) to C940 (100 %).
- HDR10: BT.2020, PQ, P3-D65 mastering primaries, MaxDML 1000, MaxCLL 1000, MaxFALL 400 (the Mehanik defaults for TVs that can't switch off tone mapping).
- Each file is encoded once for 2 seconds and then repeated without re-encoding to 10 minutes, so making a set takes under a minute and each file is about 10 MB.
- After encoding, the first frame of each file is decoded and its window, background and chroma code values are checked, so a bad ffmpeg build can't silently shift levels.
- A README and a SHA256SUMS file go on the stick with the patterns.

Uses the `ffmpeg` that comes with the ready-made downloads (see [packaging](../packaging/README.md)), or one with `libx265` on the PATH.

## Meter: Spyder5 through ArgyllCMS

- The ready-made downloads include ArgyllCMS. Otherwise install it: the app looks for `spotread` on the PATH and in the usual install folders, or takes a path.
- On Windows the Spyder5 needs ArgyllCMS's own USB driver (see ArgyllCMS's Windows install notes). The Windows download has a button for it in Setup.
- To unlock the Spyder5's display types (see [screen-type.md](screen-type.md)), Setup has a button that runs ArgyllCMS's `oeminst` on the Datacolor software or installer you already own. Vendor files are never shipped with the app.
- `spotread` runs with `-e -x` (emissive, absolute nits), plus `-y` display type and `-X` correction if chosen.
- **Session mode** (default on macOS and Linux) keeps one `spotread` running and presses a key for each reading. **One-shot mode** (default on Windows) runs `spotread -O` for each reading, because Windows consoles don't reliably take key presses through a pipe. Both are selectable.
- Every reading keeps spotread's raw result line, so the math can be redone later.

ArgyllCMS is AGPL licensed. Easy Calibrate only runs it as a separate program; none of its code is in this repository or linked into the binary.

## Phone use and safety

`easycal -lan` also listens on the home network and prints the address to open on a phone at the TV. Settings that name programs or folders (the spotread path, correction file, pattern folder) can only be set on the computer running the app, and cross-site requests are refused.

## Not in this milestone

Automatic pattern-change detection, multi-point white balance, color (CMS, since added in [milestone 2](milestone-2.md)), HDR10+ and Dolby Vision patterns, bundled ArgyllCMS and ffmpeg (since added, see [packaging](../packaging/README.md)), the Cast test, the Pi box, a desktop window wrapper, and per-TV profiles with menu paths (since added, see [tv-profiles.md](tv-profiles.md)).
