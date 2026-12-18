# Formats and modes the app calibrates

Goal: SDR, HDR10, HLG, HDR10+, Dolby Vision and game modes (HGIG and the game picture modes for each format).

All patterns are **made by the app**, not taken from a pattern pack, so they can be published freely. On the **Raspberry Pi box** (the first path, D9) they're drawn directly, and the Pi sets the HDMI HDR signalling itself. For the **video players** (Apple TV, Google TV, Tizen) they're short HEVC clips (Main 10 for HDR, 8 or 10-bit for SDR), flat fields with a chosen window size and background, played by the device's own decoder. The video tools are open source (ffmpeg/x265 for encoding; the metadata tools named below), and the app ships or downloads them like Argyll.

**My first target (D10):** a Samsung TV fed by an Apple TV. Samsung supports SDR, HDR10, HLG and HDR10+, **not Dolby Vision**.

## What is measured, for every format

- **Brightness tracking** against the format's target curve (gamma for SDR, PQ for HDR10/HDR10+/Dolby Vision, HLG's curve for HLG).
- **White balance** (RGB balance) across the grayscale.
- **Color:** primaries and secondaries, saturation steps, a ColorChecker-style set.
- **Peak brightness and clipping,** at several window sizes (local dimming and brightness limiting change it).
- **Black level and near-black.**

The guidance then maps results to the controls that the TV offers *in that picture mode*. TVs often lock or hide controls in some modes, so the per-TV profile lists what each mode allows.

## SDR

- **Target:** Rec.709 color, BT.1886 or a chosen gamma (2.2 / 2.4), and a brightness level chosen for the room (for example "dark room" or "bright room").
- **Patterns:** easy, no metadata.
- **Difficulty:** low. Good first format alongside HDR10.

## HDR10

- **Target:** PQ (ST 2084) tracking up to the point where the TV starts tone mapping, then the TV's own roll-off. Color within Rec.2020, with P3 and Rec.709 subsets.
- **Patterns:** static metadata (MaxDML, MaxCLL, MaxFALL, mastering primaries) set per plan. The default is 1000-nit metadata for TVs that can't switch off tone mapping (as the Mehanik pattern authors recommend), with 4000-nit and others available to check how the TV handles them.
- **Difficulty:** medium. This is the reference format for phase 0.

## HLG

- **Target:** HLG curve, with the system gamma worked out from the TV's measured peak brightness (BT.2100). No metadata.
- **Patterns:** easy, HLG signalling only.
- **Difficulty:** low once HDR10 works.

## HDR10+

- **Target:** as HDR10, but the TV's tone mapping follows **dynamic metadata** (ST 2094-40) that changes per scene.
- **Matters for my setup (D11):** HDR10+ is Samsung's main HDR format.
- **On the Pi:** HDR10+ over HDMI means sending new metadata every frame. Unknown whether the Pi's driver can, or could with a change; a phase 0 question.
- **On video players:** x265 can insert HDR10+ metadata into clips from a JSON description; `hdr10plus_tool` (open source) can too. The Apple TV 4K (2022 and later) plays HDR10+, so a tvOS player is the fallback if the Pi can't.
- **Open question:** what the dynamic metadata should say for a test pattern so the results mean something, for example metadata that describes each pattern exactly, versus metadata describing a typical movie scene. Needs testing and reading up.
- **Licensing:** HDR10+ has an adopter program and a trademark; check what's needed for an app that creates HDR10+ streams and uses the name. See [publishing.md](publishing.md).
- **Difficulty:** medium to high.

## Dolby Vision

The hardest, for both technical and legal reasons.

- **Not needed for my setup:** Samsung TVs don't support Dolby Vision.
- **On the Pi:** TV-led Dolby Vision can be signalled by hiding the metadata in the picture's pixels ("tunneling"); a user reports PGenerator doing this.
- **On video players:** the open-source `dovi_tool` can generate Dolby Vision metadata (profile 8.1, which has an HDR10 base layer) and insert it into HEVC clips. So making Dolby Vision test clips is technically possible.
- **What the TV does:** in Dolby Vision mode the TV applies Dolby's own display mapping for that panel. Below the TV's peak it should track PQ; near the peak, the expected roll-off is Dolby's and isn't published in detail. So the app can check tracking, white balance and color in the lower and middle range, but can't fully define the "correct" result near the peak.
- **TV controls:** many TVs limit which settings can be changed in Dolby Vision modes. Professional Dolby Vision calibration on some TVs uses licensed tools working with the TV's own internal pattern generator; that route isn't open to us.
- **Licensing:** Dolby Vision is licensed technology and a trademark. An app published in stores that creates Dolby Vision streams and uses the name is a legal risk (takedown, trademark complaints). **Get legal advice, or contact Dolby, before publishing this feature.**
- **Recommendation:** build it late, as a separately switchable feature, after the legal check. Describe it honestly in the app ("checks tracking and color in Dolby Vision modes; can't change Dolby's own mapping").
- **Difficulty:** high.

## Game modes

- **What differs:** game picture modes (SDR and HDR) process the picture differently and keep their own settings; HGIG mode switches off the TV's tone mapping so the console does it instead.
- **How:** measured from the console's HDMI input with game mode on (see "Game modes" in [delivery.md](delivery.md)). Consoles can't run our pattern app, so the Pi box (or a Google TV box) goes on the console's port.
- **Result for the user:** the TV's real peak and clipping point with HGIG on and off, and the values to enter in the console's own HDR calibration (PS5, Xbox, Windows HDR Calibration).
- **Not covered:** Dolby Vision for gaming (Xbox) needs the console itself as the source.
- **Difficulty:** medium, once the Pi box works.

## Order (P8, for my Samsung + Apple TV setup)

1. HDR10 and SDR (phase 0–1).
2. HDR10+ (D11): Pi if it can, otherwise the tvOS player; after the test-metadata question (O7) and the licensing check.
3. HLG.
4. Game modes.
5. Dolby Vision (not on Samsung; for other TVs, after legal advice).
