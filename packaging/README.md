# Ready-made downloads

The scripts here make downloads that need nothing else installed. CI runs them for every pull request (Mac: on main and tags, or with the `test-mac` label), then unpacks each one on a clean machine and runs `smoke-test.sh` on it.

| Script | What it does |
|---|---|
| `versions.env` | Pinned versions and checksums of the outside programs. |
| `get-argyll.sh` | Gets ArgyllCMS's `spotread`, `oeminst` and Windows USB driver. Official builds for Windows and Mac, built from the official source for Linux. |
| `build-argyll.sh` | The Linux build, with the X11 libraries linked in so it starts on a Pi without a desktop. |
| `build-ffmpeg.sh` | Builds an ffmpeg that can only make and check the pattern files (about 15 MB instead of over 100). |
| `package.sh` | Puts the app, tools, licenses and directions together, plus the matching source download. |
| `smoke-test.sh` | Runs an unpacked download with nothing else on the PATH. |

## Licenses

ArgyllCMS is AGPL, and ffmpeg with x265 is GPL. The app runs them as separate programs. Because the downloads include them, each one carries the license texts, and an `easy-calibrate-sources-…` file with the exact source and these scripts is made next to it. **Always publish the two together.** This is a plain reading of the licenses, not legal advice.

Never add Datacolor's or any other maker's calibration data. Setup has a button that copies it from the user's own Datacolor software.

## Making a release

Push a tag such as `v0.1.0`. CI builds everything and makes a **draft** release, which only people with write access see. Check it, then publish it on GitHub.

Before the first public release:

- Choose a license for Easy Calibrate itself and add it to the downloads.
- Decide on signing. Without it, Windows shows a SmartScreen warning and macOS needs Open Anyway in System Settings. Signing needs a paid Apple developer account and a Windows certificate.

## Not checked yet

- The meter driver button and a real meter on Windows.
- Opening the Mac app after downloading it with a browser, which is when macOS checks it.
- A real Raspberry Pi (CI uses another 64-bit ARM Linux machine).
