# Easy Calibrate

Calibrate your TV with the meter you already own, one step at a time.

Easy Calibrate makes the test patterns, reads your meter, and tells you which TV setting to change next, in plain words: "Lower Blue Gain by 2, then press Read." It's for people who want an accurate picture without learning a professional calibration suite.

**Status: early. Tried on one real TV so far, a Hisense 55U8H with a Spyder5.** It covers grayscale (2-point white balance, with optional 10- or 20-point fine-tuning) and colors (the TV's color tuner) for SDR and HDR10, with patterns played from a USB stick in the TV's own media player and a Datacolor Spyder5 read through ArgyllCMS. The first TV it's built around is a Hisense 55U8H. See [milestone 1](docs/milestone-1.md) (grayscale) and [milestone 2](docs/milestone-2.md) (colors), and [milestone 3](docs/milestone-3.md) (brightness and contrast, and what the first real session changed). For the 55U8H it also says where each setting is in the menus; other TVs can be [added](docs/tv-profiles.md).

It can also calibrate a [computer monitor](docs/monitors.md) with HDR off: the app shows the patterns on the monitor itself and reads them one after another, without a USB stick. With HDR on, or to leave the monitor's own controls alone, on Windows 11, it makes a [color profile](docs/monitors-hdr.md) that corrects the monitor, games included. Both are new. They have been tried on one real monitor so far.

## Try it

Get the early preview from the [Releases page](https://github.com/danvanton/easy-calibrate/releases). Pick the file that starts with `easy-calibrate-v` and ends with:

| Ending | For |
|---|---|
| `windows-amd64.zip` | Windows 10 and 11 |
| `darwin-arm64.zip` | Mac with Apple silicon (M1 or later) |
| `darwin-amd64.zip` | Mac with an Intel processor |
| `linux-amd64.tar.gz` | Linux on a PC |
| `linux-arm64.tar.gz` | Raspberry Pi with a 64-bit system |

Unpack it and follow `READ ME FIRST.txt`. ArgyllCMS (reads the meter) and ffmpeg (makes the pattern files) are inside, so there is nothing else to install. (Their source code is in the matching `easy-calibrate-sources-…` file, which you can ignore.) On Windows, the app also sets up the driver a Spyder needs.

The downloads aren't signed yet, so Windows and macOS warn before opening them the first time.

If you try it on a real TV, please [say how it went](https://github.com/danvanton/easy-calibrate/issues), whether it worked or not.

No meter yet? Pick **None, show me a demo** in Setup to walk through a simulated TV.

### Build it yourself

You need [Go](https://go.dev/dl/) 1.24 or newer. A copy you build yourself uses the [ArgyllCMS](https://www.argyllcms.com/) and [ffmpeg](https://ffmpeg.org/) (with libx265) installed on your computer. [packaging](packaging/README.md) has the scripts that make the ready-made downloads.

```sh
go build ./cmd/easycal
./easycal            # opens the app in your browser
./easycal -lan       # also reachable from a phone on your home network
```

Other commands:

```sh
./easycal patterns -format hdr10 -out "EasyCalibrate patterns"   # just make the USB files
./easycal read -n 3                                               # check the meter reads
```

## How a session goes

1. Tell the app which TV and signal you are calibrating.
2. Make the pattern files and copy them to a USB stick formatted as FAT32 or NTFS. Many TVs can't read exFAT.
3. Go through the [guided setup](docs/guided-setup.md): picture mode, Backlight, Color Temperature and Gamma, one thing per screen. The app measures the choices and tells you which to keep. If the TV is set up already, turn this off and enter its settings yourself.
4. Follow the steps: play the file it names, press Read, change the setting it suggests, and press the one button that confirms the change and reads again. Contrast, Gamma (SDR only) and Brightness come first, then the white balance, then the colors.
5. It stops when the error is under the target (delta E 2000 under 3 by default), or when more tweaking isn't worth it, then shows a before and after report.

Measuring everything, before and after, takes [one video](docs/one-video.md) of 6 to 11 minutes that the app follows by itself, or a file per pattern if you prefer. Before 10- or 20-point fine-tuning, the app can also find out which gray each of those controls really changes.

The TV won't go as far as the app asks? Press **The TV stops before …** and enter where it stops. That only notes the limit: the app then says what to set, and waits until you have. It keeps to the limit from then on, also in the next session for that TV, and uses the other settings instead.

Pressed Read while the TV was still on the wrong pattern? Press **Redo** below the step, next to the last reading, and read again. It works at every step and undoes anything the app concluded from that reading. In the before and final measurements, you can also redo any single step from the log. The app asks when a reading looks like the previous pattern was still playing.

While you measure, graphs show the red, green and blue balance and the brightness of every gray step against the target. While you adjust, they show the last few readings, and whether the last change helped.

When you're done, save the settings as a profile. It keeps every value with the before and after results, so you can look them up, print them, correct them by hand, or start the next calibration from them. Profiles are in a `profiles` folder inside the sessions folder.

**Past results**, at the top of the page, has the results of every calibration done on that computer, to look up or compare later. For a monitor corrected in HDR, that includes the peak brightness to enter in games.

Everything is saved after every step, so you can stop and resume. The next time, the app asks whether to continue or to start something new.

## Repository layout

```
cmd/easycal         the app (controller, web server, command line)
internal/colorsci   color math
internal/meter      meter drivers: ArgyllCMS spotread, simulated meter
internal/patterns   pattern files for USB
internal/follow     reading a video with many patterns while it plays
internal/guide      step-by-step guidance and the stop rule
internal/hdr        correcting a monitor with a Windows color profile: patterns, math, profile
internal/tvs        where settings are in the menus of each TV and monitor
internal/session    session records
internal/server     HTTP API and report
internal/tools      finds the programs that come with the downloads
web/static          the browser UI
packaging           makes the ready-made downloads
docs/               milestone notes and the original design docs
```

## Design

The original design notes are in [docs/design](docs/design/README.md), with a list of what has been decided since.

## Third-party tools

Easy Calibrate runs ArgyllCMS (AGPL) and ffmpeg/x265 (GPL) as separate programs. Their code is not included in this repository or linked into Easy Calibrate. The ready-made downloads include the programs with their licenses, and their exact source is offered next to each download. Vendor calibration data, such as Datacolor's Spyder files, is never shipped; you extract it from the installer you already own.

Easy Calibrate isn't affiliated with or endorsed by any TV or meter maker. Brand names only say what it works with.

## License

Copyright (C) 2026 danvanton

Easy Calibrate is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. It comes with no warranty. The full text is in [LICENSE](LICENSE).

In short: use it, change it and share it. If you share a changed version, or let other people use one over a network, you have to offer them its source code under the same license.
