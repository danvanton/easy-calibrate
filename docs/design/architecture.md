# Architecture

Four parts: a **controller**, a **pattern source** that puts patterns on the TV, the **meter**, and the **bundled tools** the controller uses. The first pattern source is a Raspberry Pi calibration box (D9).

## Phase 1 layout: laptop controller, Pi draws patterns

```
 ┌───────────────────────────┐   home network     ┌──────────────────────────┐
 │ Controller (laptop)       │ ───── commands ──▶ │ Raspberry Pi box         │
 │ - setup wizard            │ ◀──── "on screen"  │ - draws patterns         │
 │ - measurement plans       │                    │ - sets HDMI HDR signal   │
 │ - results and guidance    │                    └────────────┬─────────────┘
 │ - web UI (laptop/phone)   │                                 │ HDMI
 │ - Argyll (meter)          │                                 ▼
 └────────────┬──────────────┘                     ┌──────────────────────────┐
              │ USB                                │ TV input (where the      │
              └──────────── meter on screen ◀───── │ Apple TV normally goes)  │
                                                   └──────────────────────────┘
```

## Later layout: everything on the Pi (P11)

```
 phone (web UI) ── Wi-Fi ──▶ Pi box: controller + Argyll + pattern drawing ── HDMI ──▶ TV
                                  ▲ USB
                                  └── meter on screen
```

The controller is written so it runs on either (Go builds for Windows and for the Pi's ARM Linux), and Argyll runs on Linux. Moving it onto the Pi is then mostly packaging, plus USB access for the meter.

## Controller

- **Setup wizard:** TV model, meter, what the user watches and through what, room lighting. Picks formats, delivery paths and plans from the answers.
- **Measurement plans:** ordered lists of patterns, each with code values, window size, background level, format and metadata.
- **Reads the meter** through the meter layer ([meters.md](meters.md)).
- **Works out results** against each format's target ([formats.md](formats.md)): brightness tracking, white balance, color error (ΔE ITP / ΔE2000), peak and clipping.
- **Guidance:** which TV control to change, by roughly how much, then re-reads only the affected patterns. Uses a per-TV profile listing the controls each picture mode has.
- **UI:** a web UI served by the controller, usable from a laptop or a phone at the TV ([publishing.md](publishing.md)).
- **Sessions:** readings, settings, meter and correction used, suggested changes, before/after reports.
- **Bundled tools manager:** Argyll, and for the video players ffmpeg/x265, dovi_tool and hdr10plus_tool, at pinned versions with checksums.

## Raspberry Pi box

- **Our own small system image** for the Pi: boots straight into the pattern service, no desktop. Setup is "flash the card, plug in power and HDMI, join Wi-Fi".
- **Draws patterns directly** through the Linux display interface (DRM/KMS), not a desktop or video player:
  - 10-bit frame buffer and 10 or 12-bit HDMI output.
  - HDMI signal settings per pattern: HDR mode and HDR10 static metadata (the driver's HDR metadata setting), BT.2020 colorspace, full or limited RGB range.
  - 4K at 24/30 Hz (fits the Pi's HDMI bandwidth at 10-bit full color; the Pi can't output 4:2:0).
- **HDR10+:** needs dynamic metadata sent every frame. Whether the Pi's HDMI driver can do this, or could with a driver change, is a phase 0 question (D11).
- **Dolby Vision (later, other TVs):** TV-led "tunneling", metadata hidden in the pixels; legal check first.
- **Reports back** what it actually sent (resolution, refresh, bit depth, colorspace, HDR metadata) and what the TV says it supports (its EDID).
- Language idea: Go or C, using the Linux display interface. Study PGenerator and LibreELEC's Pi HDR work first.

## Thin native players (later paths)

Apple TV (tvOS), Google TV and Samsung (Tizen) players, described in [delivery.md](delivery.md). Each only plays a short HDR video clip on command and reports the display mode. Patterns for them are pre-made or generated clips (HEVC with the right HDR signalling and metadata).

## Commands between controller and pattern source (first sketch)

The same small JSON protocol for the Pi and every player, over a local connection such as WebSocket:

- `hello` → source replies with device type, supported formats, current output mode, and (Pi) the TV's reported capabilities, or (players) output settings such as Apple TV's "Match Dynamic Range".
- `pattern {id, format, rgb10, window, background, metadata}` → the Pi draws it; replies `shown {id, timestamp, output}`.
- `load {id, url, sha256}` / `show {id}` → for video players: cache a clip, then play it; replies `shown`.
- `blank` → black between patterns.
- `status` → current output mode, errors.

Discovery: the source announces itself on the local network (mDNS), or the user types a code shown on the TV.

## Open technical questions (phase 0)

- Does the Pi reach the Samsung with exact 10-bit values and the HDR10 metadata we set? Does the Samsung switch modes correctly between SDR and HDR10, and apply new metadata between patterns?
- Can the Pi send HDR10+ dynamic metadata, or could it with a driver change?
- Do the Samsung's settings for that input stay the same when the Apple TV is plugged back in?
- How long does the Samsung take to switch and settle (local dimming)?
