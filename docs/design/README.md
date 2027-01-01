# Design docs

These are the original design notes for Easy Calibrate, written before any code (December 2026). Start with [decisions.md](decisions.md), then [overview.md](overview.md).

## Decided since these were written

The notes below win where the design docs say otherwise.

- **Name:** Easy Calibrate (was "Calibrator App, working name", O6).
- **First TV:** the Hisense 55U8H (Google TV, mini-LED), calibrated through its built-in apps. This replaces the Samsung TV fed by an Apple TV (D10) as the first target.
- **First pattern source:** pattern files made by the app and played in the TV's own media player from a USB stick (a media server is allowed with a Direct Play check). The Raspberry Pi box (D9) stays for HDMI sources and the Pi-only kit. No Google TV player app for now.
- **Phase 0 test added:** casting HDR10 and Dolby Vision patterns to the Hisense's built-in Cast player, compared with USB. If it passes, casting becomes the default on Google TV sets.
- **Platforms (O2):** laptop setup on Windows, macOS and Linux, plus a Pi-only all-in-one setup later.
- **Stack (P5, P6):** Go controller plus a web UI usable from a phone.
- **Guidance or charts first (O4):** step-by-step guidance first. Pass threshold delta E 2000 under 3 for now (1.0 as a strict option), plus a diminishing-returns stop rule with Quick and Thorough levels.
- **Bundled tools (D4, P7):** ArgyllCMS and a small ffmpeg ship inside each download, instead of being fetched on first run, so the app works offline and its source is offered next to it.
- **License (part of O5):** free and open source under the GNU AGPL, version 3 or later. People who share a changed version, or let others use one over a network, have to offer its source. Donations are still open.
- **Meter:** a real meter is required (no phone-camera mode). First meter: Datacolor Spyder5.

## What is built

- Milestone 1, grayscale: [../milestone-1.md](../milestone-1.md)
- Milestone 2, colors: [../milestone-2.md](../milestone-2.md)
- Menu directions per TV: [../tv-profiles.md](../tv-profiles.md)
- Computer monitors, with the patterns shown by the app: [../monitors.md](../monitors.md)
- Ready-made downloads: [../../packaging/README.md](../../packaging/README.md)
