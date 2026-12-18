# Decisions

Three kinds of entry: **Decided** (what I want), **Proposed** (recommended, waiting for my yes), **Open** (not settled).

## Decided

- **D1. All in one app.** One app covers the whole job: patterns, showing them on the TV, reading the meter, results and guidance.
- **D2. Works with pretty much any calibrator** people already own, the way an old Spyder5 works with HCFR. See [meters.md](meters.md).
- **D3. Published for other people to use,** not just for my TV.
- **D4. ArgyllCMS comes with the app** (shipped or downloaded by the app). Users never install it themselves.
- **D5. Test patterns come with the app.** The app makes its own patterns rather than using a third-party pack.
- **D6. Formats:** SDR, HDR10, HLG, HDR10+, Dolby Vision, and game modes (including HGIG). See [formats.md](formats.md).
- **D7. User friendly** for people who aren't calibration experts. See [publishing.md](publishing.md).
- **D8. Delivery paths must handle the HDR patterns, not just SDR** (2026-12-15). A way of getting patterns onto the TV is kept only if it shows the HDR patterns correctly: exact code values, and the right HDR mode and metadata reaching the TV. Chromecast and AirPlay casting are dropped unless phase 0 proves they do this. Screen mirroring is never used.
- **D9. First delivery path: a Raspberry Pi "calibration box"** (2026-12-15). The Pi plugs into the TV's HDMI input and draws the patterns itself, with full control of the HDR signalling. Extra hardware is acceptable (was open question O3). See [delivery.md](delivery.md).
- **D10. My setup is the first target:** a Samsung TV, watched through an Apple TV on one of its HDMI inputs. So the first job is calibrating that HDMI input, and phase 0 runs on these devices.
- **D11. HDR10+ matters** (Samsung's main HDR format). It moves up the format order, and the Pi's ability to send HDR10+ is a phase 0 question. If the Pi can't, a thin Apple TV (tvOS) player covers HDR10+.
- **D12. Google TV player is fine as a later path** for Google TV sets and boxes.

## Proposed

- **P1. Meters through ArgyllCMS,** run as a separate program, behind the app's own meter driver interface; manual entry as the fallback.
- **P2. On players that play video (Apple TV, Google TV, Tizen), patterns are short video clips** with the right HDR signalling and metadata, played by the device's own decoder. On the Pi, patterns are drawn directly.
- **P3. Delivery order** ([delivery.md](delivery.md)): Pi box first; then a thin tvOS player (HDR10+ if the Pi can't, and to verify the real Apple TV path); then Google TV and Tizen players; manual mode as the last resort. One command protocol for all of them.
- **P4. The app has its own controller with guidance,** rather than being only a pattern source for HCFR. Possible later extra: also drive PGenerator for people who own one.
- **P5. Controller UI is a web UI,** usable from a phone at the TV.
- **P6. Languages:** Go for the controller (same as Discern, and it runs on the Pi too); Swift for the tvOS player; Kotlin with Media3 for the Google TV player. The Pi's pattern drawing may need C or Go with the Linux display interface (DRM/KMS).
- **P7. Bundled tools download on first run** at pinned versions with checksums; common pattern clips pre-made at build time for the video players.
- **P8. Format order for my setup:** HDR10 and SDR, then HDR10+, then HLG, then game modes. Dolby Vision last, and not needed on Samsung (no Dolby Vision support).
- **P9. Dolby Vision ships only after legal advice,** as a separately switchable feature. Same check for the HDR10+ name and adopter program.
- **P10. No path is used for a format it can't show correctly;** the app says which path to use for each format instead.
- **P11. The Pi grows into the whole kit:** first the Pi only draws patterns, driven by the controller on the laptop; later the controller and Argyll move onto the Pi, the meter plugs into it, and the phone is the only screen needed.

## Open

- **O2. Laptop platforms** for the controller while it still runs on a laptop: Windows only, or more?
- **O4. What matters more first:** detailed measurement charts, or plain-language "do this next" guidance?
- **O5. Business model:** free and open source, paid, or free with donations?
- **O6. Name.**
- **O7. HDR10+ test metadata:** what the dynamic metadata should say for a test pattern so results mean something.
- **O8. TV profiles:** write them myself, or a community-editable list from the start?
- **O9. Which Apple TV model?** HDR10+ needs the Apple TV 4K from 2022 or later.
- **O10. Is a Mac available?** Building the tvOS player needs one, with Xcode.
- **O11. Pi model.** I have a **Pi 3**, which can't do HDR: HDMI 1.4, at most 1080p60 in 8-bit, and a user reports PGenerator gives no HDR output on a Pi 3 but works on a Pi 4. **Proposed (P12): get a Pi 4 Model B** (2 or 4 GB) for phase 0, since it's the proven HDR platform (PGenerator, LibreELEC). The Pi 5 has had reported HDR problems; consider it later. The Pi 3 is still useful for early SDR-only work: the pattern service, the command protocol, and running Argyll with the meter on a Pi.

## Prior art to study before building

- **PGenerator:** what it does on the Pi (HDR10, Dolby Vision tunneling), how it outputs 10-bit HDR, and its protocol.
- **pgen_client** (github.com/quietvoid/pgen_client, by the dovi_tool author): an open-source client that drives PGenerator; shows the protocol in practice.
- **LibreELEC's Raspberry Pi HDR work:** how HDR output is set up on Pi 4 and Pi 5, and known problems.
- **Linux display interface:** the HDR metadata, colorspace, bit depth and RGB range settings of the Pi's HDMI driver, and whether it can send HDR10+ dynamic metadata.
- **HCFR, DisplayCAL:** how they drive Argyll and meters.
- **dovi_tool, hdr10plus_tool:** what they can generate, and their licenses.
