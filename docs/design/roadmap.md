# Roadmap

Build order, smallest risky thing first. Phase 0 decides whether the core idea works at all. Built around my setup (D10): a Samsung TV, watched through an Apple TV, with the Raspberry Pi box as the first pattern source (D9).

## Phase 0: feasibility on my devices (no real app yet)

Goal: prove the Pi can put correct SDR and HDR10 patterns on the Samsung on command, find out whether it can do HDR10+, and check that two meters read them through Argyll.

**Hardware needed:** a **Raspberry Pi 4 Model B** (P12; my Pi 3 can't output HDR), its USB-C power supply (5 V 3 A), a micro-HDMI to HDMI cable rated for 4K (18 Gbps), a microSD card; the Spyder5; ideally a borrowed i1Display Pro.

0. **While waiting for the Pi 4, on the Pi 3 (SDR only):** first version of the pattern service and command protocol at 1080p, and Argyll reading the Spyder5 plugged into the Pi.
1. **Study first:** PGenerator, pgen_client, LibreELEC's Pi HDR setup, and the Pi HDMI driver's HDR settings.
2. **Bare pattern service on the Pi:** draws a full-field or windowed color at a given 10-bit value, sets SDR or HDR10 with given metadata, on command from the laptop. 4K at 24/30 Hz.
3. **Confirm what the TV receives:** the Pi reports what it sent; the Samsung's own info screen should show HDR10. If an HDMI analyser is available (for example an HDFury), use it to read the actual signal and metadata.
4. **Measure** with the Spyder5 through Argyll `spotread`: gray steps and primaries in SDR and HDR10. Readings should be steady and plausible; compare with the Mehanik patterns played from a USB stick or Plex as a cross-check.
5. **Samsung behaviour:**
   - Switches correctly between SDR and HDR10, and applies new metadata between patterns.
   - How long switching and settling take (local dimming).
   - **Settings stay with the input:** with the Pi on the Apple TV's port, change a setting, plug the Apple TV back in, and check it's still applied.
6. **HDR10+ on the Pi (D11):** find out whether the Pi's HDMI driver can send HDR10+ dynamic metadata, or what it would take. The answer decides whether the tvOS player is needed for HDR10+.
7. **Second meter,** ideally an i1Display Pro, so the meter interface isn't built around the Spyder's quirks.

**Stop or rethink if:** the Pi can't produce correct 10-bit HDR10 on the Samsung, or the Samsung's settings don't stay with the input.

## Phase 1: automated sweep, SDR and HDR10

- Pi system image with the pattern service; discovery on the home network.
- Controller on the laptop: meter driver interface with the Argyll driver, bundled tools manager (Argyll at a pinned version).
- Plans: grayscale (10 % and 5 % steps), primaries and secondaries, peak brightness at several window sizes.
- Runs unattended: show, wait to settle, read, next.
- Saves sessions; basic charts.
- Setup wizard: TV, meter (drivers, one-time setup, correction, test reading), what's watched and through what.

## Phase 2: guidance and HDR10+

- Per-TV profile for my Samsung: controls per picture mode.
- Plain-language suggested changes, re-reading only what a change affects; change log for undoing; before/after report.
- Confidence shown per meter and correction.
- **HDR10+:** on the Pi if phase 0 found a way; otherwise the **tvOS player** (needs a Mac, O10, and an Apple TV 4K from 2022 or later, O9).
- **Apple TV path check:** with the tvOS player, re-measure a few patterns through the Apple TV to confirm its path matches the Pi calibration.

## Phase 3: HLG, game modes, everything on the Pi

- HLG plans.
- Game mode plans: Pi on the console's port, game mode on; peak and clipping with HGIG on and off; values for PS5, Xbox and Windows HDR Calibration.
- Move the controller and Argyll onto the Pi, meter plugged into the Pi, phone as the only screen (P11).

## Phase 4: more players and formats

- Google TV player (D12); Tizen player if Samsung's built-in apps need their own calibration.
- Dolby Vision for other TVs, after legal advice (P9).
- Manual mode with automatic pattern-change detection.

## Phase 5: publish and broaden

- Pi image releases and updates; signed laptop installer if the laptop controller is still offered; store listings for the players.
- License, source offers for bundled tools and the Pi image, privacy, docs.
- More TV profiles (community list, O8).
