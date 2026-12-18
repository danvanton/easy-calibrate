# Calibrator App (working name)

A user-friendly, all-in-one TV calibration app, meant to be published. It includes everything needed: the test patterns, the meter software (ArgyllCMS) and the video tools. The user brings a TV, a laptop and whatever calibration meter they already own. The app shows patterns on the TV, reads the meter, and tells them which TV setting to change next.

It covers **SDR, HDR10, HLG, HDR10+, Dolby Vision and game modes**, each through the input and picture mode it's actually used in.

Status: **concept**. Nothing is built yet. These files record what the app should be and the decisions made so far.

## The problem

Calibrating a TV at home today means stitching tools together by hand:

1. Find and download a pattern pack, unpack it, and work out which files and which metadata version to use.
2. Get the files onto the TV unchanged, for example through a media server, and make sure nothing transcodes them (a transcode changes the HDR signal and the levels, and the readings are wrong).
3. Fix up the media library so the patterns are named and ordered usefully.
4. Play each pattern with the remote, then click "read" in separate measurement software, about 50 times per pass.
5. Turn the readings into TV settings yourself, change them, and measure again.
6. Repeat for every picture mode and input, with different tools for some formats.

See [background.md](background.md) for how this went the first time, and what it taught us.

## The idea

- **Everything included.** Patterns are made by the app; ArgyllCMS and the video tools come with it or download on first run. Nothing to hunt for.
- **The laptop decides what to show.** The app runs a measurement plan (grayscale, primaries and secondaries, saturation sweeps, peak brightness and so on).
- **The TV shows it,** by whichever path matches the content being calibrated: first a Raspberry Pi "calibration box" on the TV's HDMI input that draws the patterns itself, later thin player apps on Apple TV, Google TV and Samsung, and a manual fallback ([delivery.md](delivery.md)). In time the Pi can hold the whole app, with the meter plugged into it and a phone as the screen.
- **The meter reads it.** Any common calibrator: a Spyder, an i1Display, a spectrometer, whatever the user has ([meters.md](meters.md)).
- **The app moves on by itself,** then shows results and plain-language guidance: "lower 70 % red gain by about 2, then re-read just those steps."

A session: answer the setup wizard, put the meter on the screen, press Start, come back to results and next steps.

## What sets it apart

- **All in one.** Patterns, meter software, measurement and guidance in one app.
- **Works with the meter you already have.**
- **Every format and mode** in one place, SDR to Dolby Vision and game modes ([formats.md](formats.md)).
- **Calibrates the path you actually watch,** because TVs keep separate settings per input and picture mode.
- **Guided fixes, not just charts,** in plain language. Built for people who aren't calibration experts.

## Who it's for

People who want to calibrate their own TV and are willing to buy or borrow a meter, but don't want to learn a professional calibration suite. Published for anyone to use ([publishing.md](publishing.md)).

## Files

| File | What's in it |
|---|---|
| [architecture.md](architecture.md) | The parts (controller, TV player, meter, bundled tools) and how they talk |
| [delivery.md](delivery.md) | How patterns reach the TV: delivery paths, per-input settings, game modes |
| [formats.md](formats.md) | SDR, HDR10, HLG, HDR10+, Dolby Vision and game modes: how each is done and how hard it is |
| [meters.md](meters.md) | Supporting "any calibrator": the meter layer, what differs between meters, the setup wizard |
| [publishing.md](publishing.md) | User friendliness, bundled tool licenses, trademarks, stores, running it after release |
| [decisions.md](decisions.md) | Decisions made, proposals waiting for a yes, and open questions |
| [roadmap.md](roadmap.md) | Build order, starting with the feasibility tests that could sink the idea |
| [background.md](background.md) | The manual calibration setup that started this, and the lessons from it |
