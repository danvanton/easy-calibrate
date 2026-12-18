# Getting the test patterns onto the TV

The app makes its own patterns (see [formats.md](formats.md)). This file is about how they reach the screen.

## The key fact: TVs keep settings per input and per picture mode

A TV calibrated through its own apps is **not** calibrated for its HDMI inputs. Picture settings are stored separately for each input (internal apps, HDMI 1, HDMI 2…), and for each picture mode and signal type (SDR, HDR10, HLG, HDR10+, Dolby Vision, game mode). So:

> **Patterns must arrive by the same path as the content being calibrated for.**

The setup wizard asks "what do you watch on this TV, and through what?" and picks the path for each.

**The rule for every path (D8):** a path is kept only if it shows the HDR patterns correctly, with exact code values and the right HDR mode and metadata reaching the TV. A path is used only for the formats it shows correctly (P10).

## First path: the Raspberry Pi calibration box (D9)

A Raspberry Pi plugged into the HDMI input being calibrated. It **draws the patterns itself** (no video decoding) and sets the HDMI signal directly.

**Why first:**
- Exact pixel values, any window size and background, instant switching, no video-player quirks.
- Our app decides the HDR signalling and metadata the TV receives, not a streaming box's settings.
- Works with any TV with HDMI.
- Can grow into the whole kit: Pi + meter + phone, no laptop (P11).

**For my setup (D10):** move the Apple TV's HDMI cable to the Pi, so the Pi uses the same Samsung input. Calibrate that input; plug the Apple TV back in.

**Format support (to confirm in phase 0):**

| Format | On the Pi | Confidence |
|---|---|---|
| SDR | Yes | High |
| HDR10 | Yes. PGenerator does it; Linux's HDMI driver can send HDR10 metadata. | High |
| HLG | Very likely, same signalling with a different curve. | Medium |
| HDR10+ | **Unknown.** HDR10+ needs new metadata sent every frame; nothing found showing the Pi's driver doing it. The driver is open source, so it may be addable. | Low |
| Dolby Vision | Possible by hiding the metadata in the pixels (TV-led "tunneling"); a user reports PGenerator doing it. Legal question applies. Not needed on Samsung. | Medium |
| Game modes | Pi on the console's port, game mode switched on by hand. | Medium |

**Known limits:**
- **HDMI only:** calibrates the input it's plugged into. For a TV's built-in apps, use the TV's "apply to all inputs" option (Samsung: Apply Picture Settings → All Sources) and check a few readings, or a native player (below).
- **No 4:2:0 output on Pi 4/5,** and 4K60 10-bit full color exceeds the Pi's HDMI bandwidth. Patterns run at **4K 24/30 Hz**, which is fine for calibration.
- **It doesn't include the Apple TV's own processing.** The Pi measures the Samsung input cleanly. A later check with the tvOS player confirms the real Apple TV path matches.
- **Samsung may tie settings to the connected device,** not only the port. Phase 0 checks that settings made with the Pi are still applied when the Apple TV is plugged back in.
- **Extra hardware:** Pi 4 or 5, power supply, micro-HDMI to HDMI cable, plus our Pi system image to maintain.

## Second path: thin native players

Small apps on a playback device. The player only plays a clip on command and reports the display mode; everything else stays in the controller. Patterns are short video clips with the right HDR signalling.

| Player | Runs on | HDR formats | Why |
|---|---|---|---|
| **tvOS** (next after the Pi) | Apple TV 4K | HDR10, HLG, Dolby Vision; HDR10+ on the 2022 model and later | Covers **HDR10+** if the Pi can't (D11), and **verifies the real Apple TV path**. Needs a Mac to build (O10). Apple TV must have "Match Dynamic Range" on; the app checks. Open question: does the Apple TV pass each clip's HDR10 metadata through unchanged? |
| **Google TV** | Google TV sets and boxes | All four, depending on the device | Google TV owners; a box can also feed any HDMI input. Can request game mode over HDMI (ALLM). |
| **Tizen** | Samsung TVs | HDR10, HDR10+, HLG (no Dolby Vision on Samsung) | Samsung's built-in apps, if "apply to all inputs" isn't good enough. Tools run on Windows; Developer Mode for testing on my own TV. |

## Last resort: manual

Export numbered pattern files for a USB stick or media server; the user presses "next" on the remote and the app reads automatically when the meter sees the pattern change and settle. Files get unique embedded titles (lesson from [background.md](background.md)), and the app warns about media server transcoding.

## Dropped or on hold

- **Laptop over HDMI:** not needed now that the Pi covers HDMI inputs and game modes. Windows HDR output is also driver-dependent.
- **Chromecast and AirPlay casting:** dropped unless phase 0 proves they handle HDR correctly (D8). Screen mirroring is never used. Cast Connect (which only opens our own Google TV player) may stay as a way to start that player.
- **Pushing clips to the TV's built-in player (DLNA):** on hold; same HDR rule.
- **Media servers like Plex:** manual mode only; any transcode ruins readings.

## Game modes

Game modes can only be measured from the console's HDMI input with the TV in game mode. Consoles can't run our pattern app, so: plug the Pi (or a Google TV box, which can request game mode itself) into the console's port, measure peak brightness and clipping with HGIG on and off, then tell the user what to enter in the console's own HDR calibration (PS5, Xbox, Windows HDR Calibration).
