# One video for a whole check, and the control finder

Tested with simulated TVs and meters, and in the demo in Chromium. First tried on a real TV, a Hisense 55U8H with a Spyder5 (2027-01-01): the meter read, but the video wasn't found. The user had played the finder by mistake, and stopped the second try after less than two minutes, so that showed nothing. The next try, in SDR with test build 14, showed why it can't work with those files: **the TV played the video about 2.5 times too fast**, one frame for each of its 60 per second instead of the 24 that the file asks for. Patterns were up for 6 seconds instead of 16. The readings are in `internal/follow/testdata/hisense-sdr.txt`.

So the videos now have 60 frames per second, which is right either way, and a silent sound track, because players usually keep time by the sound. That the missing sound is the reason is a guess. **Not tried on the TV yet.** The files with one pattern stay at 24 and without sound, as their speed doesn't matter. The simulated "Spyder" takes as long as a real Spyder5 did in two calibrations of an AORUS FV43U in HDR (2027-01-01, ArgyllCMS 3.5.0, one start of spotread per reading): 4.2 seconds from about 14 nits up, 10 at 2.3 nits, 18 at 1 nit, and 21 below that.

With those times the normal videos suit a Spyder5: in the simulation it misses 1 or 2 patterns in every 40, or 1 in 20 with 5% gray steps, and the app asks for those one by one. With the videos for a slow meter it misses none, but they take nearly twice as long.

## The videos

`easycal patterns` and Setup make two more files per format. They are in the same folder as the others. One sorts first and the other last.

| File | What is in it | Length |
|---|---|---|
| `00 All patterns HDR10 (18 patterns, 16 s each).mp4` | Every pattern of the before and after check | about 8 minutes (11 with 5% gray steps, 6 without colors) |
| `99 Control finder HDR10 (19 patterns, 16 s each).mp4` | White, and the grays from 10% to 95% in steps of 5% | about 8 minutes |

- TVs cut long names off, so the number and what is in a file come first. Until test build 13, both videos started with "00 - HDR10", and on a Hisense 55U8H they looked the same. Files with the old names still work: the app says what they are called.
- Each pattern is up for 16 seconds, and dark grays (20% and under) for 30, because meters are slowest in the dark. "Slow meter" in Setup, or `-hold 30`, makes it 30 and 56 seconds.
- They start with 10 seconds of black, and the first four patterns come again at the end.
- Dark and light patterns take turns, so that each change is a big one.

## Following a video

The app can't see when the user presses play, and there are no sync marks. `internal/follow` keeps reading and looks for the starting times at which the readings so far fit the patterns. It usually knows after five patterns.

- **A reading only counts if it fitted in one pattern's time,** for every starting time that is still possible. The simulated tests check that no reading of two mixed patterns gets through.
- **If the readings fit another of the app's videos,** it says which one seems to be playing, and waits for the right one.
- **While it looks,** the page shows the newest reading. If the video isn't found or is stopped, the readings are kept in `video/<date>-not-read.json` in the sessions folder.
- **If the readings fit the video at 2 or 2.5 times its speed,** or at half or 0.4 of it, the app says so. With the Hisense's readings that takes 87 seconds.
- **Patterns that were missed are asked for one by one,** from their own files.
- **A meter that is too slow for the video is told so** after the first light patterns: two readings have to fit in a pattern's time.
- A paused video, another video, or none gives an error and no readings. One case can get through with a meter as slow as the Spyder5: playing the video with 5% gray steps when the one with 10% steps is asked for. In 4 of 80 simulated tries the app took it for the right one, with some wrong readings. So check the file name.
- The user can always play the files one by one instead. The files of older versions have no such videos.

## The control finder

A TV's 10- or 20-point white balance names its steps in percent, but that needn't be the pattern with the same percentage, least of all in HDR. Fine-tuning used to take the names for granted. Now it first offers a test (`internal/guide/finder.go`):

1. Play the control finder video.
2. Lower Red 20%, Blue 40%, Red 60% and Blue 80% by 10.
3. Play it again. The app compares red and blue with green, which wasn't touched, and sees which grays changed.
4. Put the four back.

From then on, each gray is tuned with the control that changes it most. Controls in between are worked out from the four, and those past the lightest one continue in the same way, which is less certain. Grays that no control is near are left out. If the result isn't clear, the app says so and goes by the names.

Whether the Hisense 55U8H needs this isn't known.
