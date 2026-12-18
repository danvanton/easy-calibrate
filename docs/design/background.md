# Background: the manual setup that started this

In December 2026 I set up HDR10 calibration of a Hisense 55U8H (Google TV, mini-LED, can't switch off tone mapping) with HCFR on a laptop and an old Datacolor Spyder5. The patterns were played on the TV through the Plex app. Getting there took a lot of steps that the app should make disappear.

## What it took

1. **Find the patterns.** The free "Mehanik HDR10 test patterns" pack on Google Drive. The right archive was `00. Calibration/HDR10 calibration patterns 2019-02-08.7z` (99.1 MB), not the larger "[extra MaxCLL-MaxFALL]" one (282.8 MB), and not the folders meant for checking by eye.
2. **Unpack it.** 2,208 files, 6.8 GB, in folders per calibration program (HCFR, Calman, ChromaPure, Misc). Windows' built-in `tar` can open `.7z` on recent Windows 11.
3. **Choose files.** For HCFR: grayscale (5 % and 10 % steps) and primaries/secondaries ("P3 in Rec.2020" and "Rec.709 in Rec.2020"), 48 files in all, keeping the original numbers because they follow the order HCFR asks for patterns in.
4. **Check the metadata.** No tool showed it, so it was read straight from the files' HEVC SEI messages. All the chosen files were already the 1000-nit version: MaxDML 1000, MaxCLL 1000, MaxFALL 400, P3 mastering primaries.
5. **Copy them to the media server unchanged** and verify checksums at every hop.
6. **Create a library and scan it.**
7. **Fix the titles.** Every file has the same embedded MP4 title ("HDR10 Calibration Pattern"), so all 48 showed up with the same name. Each one had to be renamed in Plex and given a sort title so they'd list in order.
8. **Still to do by hand:** confirm the TV plays them as Direct Play at Original quality, then play each one and click "read" in HCFR.

## Lessons the app should build in

- **Pattern files are fragile.** Metadata versions, names, ordering, duplicates and embedded tags all get in the way. Making patterns on demand avoids all of it.
- **A media server is a risk.** Any transcode silently ruins the readings. The TV player should play its own clips, so there's no transcode path at all.
- **Metadata matters and is invisible.** The app should show, for every reading, which metadata the pattern carried.
- **The order of patterns matters** to the measurement software. The app owns the order, so there's nothing to keep straight.
- **The pattern format that works:** HEVC Main 10, 3840x2160, MP4, HDR10 static metadata in SEI. The pattern names use the 10-bit code value, C64 (video black) to C940 (100 % white). The same format and naming are a sensible starting point for generated patterns.
- **Some patterns are duplicates.** In the Mehanik pack, the 0/10/20 … 100 % steps of the 5 % and 10 % grayscale sets, and the black pattern of both color sets, are byte-identical files.
