# One video for a whole check, and the control finder

Tested with simulated TVs and meters, and in the demo in Chromium. Not tried yet with a real TV or meter. How fast the simulated "Spyder" reads (about 4 seconds on light patterns, up to 10 near black) is a guess.

## The videos

`easycal patterns` and Setup make two more files per format. They are in the same folder as the others and sort first.

| File | What is in it | Length |
|---|---|---|
| `00 - HDR10 all patterns (18 patterns, 16 s each).mp4` | Every pattern of the before and after check | about 8 minutes (11 with 5% gray steps, 6 without colors) |
| `00 - HDR10 control finder (19 patterns, 16 s each).mp4` | White, and the grays from 10% to 95% in steps of 5% | about 8 minutes |

- Each pattern is up for 16 seconds, and dark grays (20% and under) for 30, because meters are slowest in the dark. "Slow meter" in Setup, or `-hold 30`, makes it 30 and 56 seconds.
- They start with 10 seconds of black, and the first four patterns come again at the end.
- Dark and light patterns take turns, so that each change is a big one.

## Following a video

The app can't see when the user presses play, and there are no sync marks. `internal/follow` keeps reading and looks for the starting times at which the readings so far fit the patterns. It usually knows after five patterns.

- **A reading only counts if it fitted in one pattern's time,** for every starting time that is still possible. The simulated tests check that no reading of two mixed patterns gets through.
- **Patterns that were missed are asked for one by one,** from their own files.
- **A meter that is too slow for the video is told so** after the first light patterns: two readings have to fit in a pattern's time.
- A paused video, another video, or none gives an error and no readings.
- The user can always play the files one by one instead. The files of older versions have no such videos.

## The control finder

A TV's 10- or 20-point white balance names its steps in percent, but that needn't be the pattern with the same percentage, least of all in HDR. Fine-tuning used to take the names for granted. Now it first offers a test (`internal/guide/finder.go`):

1. Play the control finder video.
2. Lower Red 20%, Blue 40%, Red 60% and Blue 80% by 10.
3. Play it again. The app compares red and blue with green, which wasn't touched, and sees which grays changed.
4. Put the four back.

From then on, each gray is tuned with the control that changes it most. Controls in between are worked out from the four, and those past the lightest one continue in the same way, which is less certain. Grays that no control is near are left out. If the result isn't clear, the app says so and goes by the names.

Whether the Hisense 55U8H needs this isn't known.
