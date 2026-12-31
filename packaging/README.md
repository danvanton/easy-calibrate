# Ready-made downloads

The scripts here make downloads that need nothing else installed. CI runs them for every pull request (Mac: on release tags, or with the `test-mac` label), then unpacks each one on a clean machine and runs `smoke-test.sh` on it.

| Script | What it does |
|---|---|
| `versions.env` | Pinned versions and checksums of the outside programs. |
| `get-argyll.sh` | Gets ArgyllCMS's `spotread`, `oeminst` and Windows USB driver. Official builds for Windows and Mac, built from the official source for Linux. |
| `build-argyll.sh` | The Linux build, with the X11 libraries linked in so it starts on a Pi without a desktop. |
| `build-ffmpeg.sh` | Builds an ffmpeg that can only make and check the pattern files (about 15 MB instead of over 100). |
| `package.sh` | Puts the app, tools, licenses and directions together, plus the matching source download. |
| `smoke-test.sh` | Runs an unpacked download with nothing else on the PATH. |

## Licenses

Easy Calibrate itself is AGPL, version 3 or later ([LICENSE](../LICENSE)). ArgyllCMS is AGPL, and ffmpeg with x265 is GPL. The app runs them as separate programs. Each download carries all the license texts, and an `easy-calibrate-sources-…` file with the exact source of the app and the programs is made next to it. **Always publish the two together.** This is a plain reading of the licenses, not legal advice.

Never add Datacolor's or any other maker's calibration data. Setup has a button that copies it from the user's own Datacolor software.

## Making a release

1. Write the notes in `docs/releases/`, named after the tag, such as `v0.1.0.md`, and merge them to main. Give that pull request the `test-mac` label before its last push, because the Mac tests don't run on main.
2. Push the tag. CI builds everything and makes a **draft** release with those notes, marked as a pre-release. Only people with write access see the draft, but the tag itself is public.
3. Check the draft, then publish it on GitHub.

The downloads aren't signed. Without signing, Windows shows a SmartScreen warning and macOS needs Open Anyway in System Settings. Signing for Mac needs a paid Apple developer account. For Windows, [SignPath Foundation](https://signpath.org/terms) signs qualifying open source projects for free, and [Azure Artifact Signing](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options) costs about $10 a month.

`EasyCalibrate.exe` says who made it, its version and where its source is: see `files/windows.rc`.

## If an antivirus program flags a download

Windows Defender called v0.2.0 `Trojan:Win32/Bearfoos.A!ml` on 2026-12-31. The `!ml` means a machine learning guess, not a match with a known virus. Don't assume it's a false alarm, though. Check first:

1. Compare the flagged file's SHA-256 with the one in the release.
2. Rebuild the `.exe` from the tag on another computer. Use the Go version that `go version -m EasyCalibrate.exe` shows, and the build steps in `package.sh`. The result should be identical, byte for byte. Whether git saw changed files (`vcs.modified` in the same output) has to match too. For v0.2.0 it says `true`, because of the `tools` folder CI puts in the checkout.
3. Compare ArgyllCMS's files with the official download pinned in `versions.env`.

Then report it to [Microsoft](https://www.microsoft.com/en-us/wdsi/filesubmission) as a software developer. Don't pack, disguise or shuffle the program to get past a scanner, and don't tell people to turn theirs off.

## Not checked yet

- The meter driver button and a real meter on Windows.
- Opening the Mac app after downloading it with a browser, which is when macOS checks it.
- A real Raspberry Pi (CI uses another 64-bit ARM Linux machine).
