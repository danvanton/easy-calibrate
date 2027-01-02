# Menu directions per TV

When the app asks for a menu change on a TV it knows, it also says where that setting is: how to open the menu, the path, and what to pick there. Setup lists where to find the settings it asks about. Any other TV works as before: the app names the setting and you find it.

Each TV is a JSON file in [`internal/tvs/profiles`](../internal/tvs/profiles). To add one, copy an existing file and run `go test ./internal/tvs`.

| Field | Meaning |
|---|---|
| `models` | Model names, matched as whole words in the TV name typed in Setup. List only models with the same menus: the U.S. 55U8H runs Google TV, but the similar-sounding European U8HQ is left out because its menus may differ. |
| `path` | Menu names documented **for this TV**, such as in its manual. |
| `likely` | The names after `path` that come from similar TVs or owners' reports. The app draws them dashed and says they may be worded differently. |
| `pick` | What to do in that menu. `{color}`, `{c}` (its initial), `{part}` and `{level}` are filled in. |
| `note`, `noteLevels` | A tip for that menu, optionally only for a range of gray levels. |
| `monitor`, `rgbMax` | For computer monitors: marks it as one, and the highest value of its Red, Green and Blue. |
| `screen` | What kind of screen it is (`type`, one of the kinds in `internal/meter/screen.go`), who says so (`why`), and which correction files there are for it (`files`, `filesUrl`). See [screen-type.md](screen-type.md). |
| `hdrModes` | A monitor's HDR modes, and what can be changed in each: `extras` (Dark Enhance and the like), `dimming`, `temp`, `brightness`, `contrast`, `rgb`. Used to fill in the guided HDR steps. |
| `sources` | Where the names come from. Required. |

Don't guess: a wrong name is worse than none. Leave out a place you can't source, and the app falls back to its general wording.

Every direction has a "Can't find it?" list, and every adjustment can be skipped, including the 2-point white balance, so a wrong name or a locked menu never blocks the session.

## Hisense U8H (Google TV)

Used once on a real 55U8H: the White Balance menu was where the app said. The rest is not checked yet.

| What | Status |
|---|---|
| Settings › Display & Sound › Picture › Calibration Settings › White Balance, and Color Tuner | In both U8H manuals |
| Calibration Settings › Gamma | In both U8H manuals. The choices in the list aren't recorded yet. |
| The settings listed in Setup | In both U8H manuals |
| Which button opens the menu | The manual shows only an icon, so the app says "the settings button" |
| A 20-point white balance | An owner of a U8H describes using it. Not in the manual. |
| The names "2-point" and "20-point" | From an earlier Hisense (H8G) and owners of the U7K and U7H |
| Gain and Offset, and "B-Gain" style short names | Same sources |
| Whether these menus are locked in some picture modes | Unknown. The H8G had them in both SDR and HDR. |

Screen type: quantum dots, from [TechRadar's review](https://www.techradar.com/reviews/hisense-u8h-65u8h) ("Quantum Dot filter", mini-LED backlight). It was written about the 65-inch; that the 55-inch is the same is a guess.

No source mentions a 10-point menu, so choosing 10-point fine-tuning gives the general wording. The links are in the profile's `sources`.

## AORUS FV43U (computer monitor)

Only what it says in HDR has been checked on a real FV43U.

| What | Status |
|---|---|
| Settings › Picture › Brightness, Contrast, Gamma, Color Temp., Color, Color Space, Low Blue Light, DCR, Advance Contrast, Local Dimming | In Gigabyte's manual |
| Color Temp. › User Define with red, green and blue | In the manual |
| Color having hue and saturation for six colors | In the manual. What it looks like and its range aren't described. |
| Settings › Gaming › Black Equalizer, and Settings › Display › HDR (HDMI only) | In the manual |
| The control button: press, then up for Settings | In the manual. That it's on the bottom edge is from KitGuru's review. |
| Screen type: quantum dots | [Gigabyte's specifications](https://www.gigabyte.com/Monitor/AORUS-FV43U/sp) ("VA, QD Display") and Tom's Hardware (W-LED edge array, quantum dot filter) |
| Red, Green and Blue going up to 100 | Guess, from the values in Tom's Hardware's review (100, 97, 99) |
| Gamma choices 1.8 to 2.6, measuring about 0.2 above their names | KitGuru's review. Tom's Hardware measured about 2.28 at the default setting, which is closer. |
| sRGB picture mode having no color adjustments, and Auto color space not switching | Tom's Hardware's review |
| With HDR on: HDR 1000, HDR_Game and HDR_Movie lock Brightness and Contrast; HDR_Game and HDR_Movie leave Dark, Light and Color Enhance and Local Dimming open | Seen by the owner of one |
| With HDR off and the monitor's controls left alone: Custom 1, Contrast 50, Gamma 2.2, Color Temp. Normal, Color Space Auto | Contrast, Gamma and Color Space are [Tom's Hardware's settings](https://www.tomshardware.com/reviews/gigabyte-aorus-fv43u-review-king-of-the-43-inch-class); Custom 1 and Normal are a guess. The review found the Green mode accurate, but on one owner's monitor it turned the screen very green. Auto gives the full range of colors, which the app then limits to sRGB. The guided way asks for sRGB instead, because it can't do that. |
| With HDR on: use HDR 1000 | [Tom's Hardware](https://www.tomshardware.com/reviews/gigabyte-aorus-fv43u-review-king-of-the-43-inch-class/4) measured it as the most accurate; its local dimming can't be turned off |
| 0 being the neutral value of those three | Guess |
| Whether Color works together with Color Space set to sRGB | Unknown |
| The same names in OSD Sidekick | Guess. Its manual only says most options are similar to the monitor's menu. |

## Where settings stop

`ends` says how far a control goes, by its kind: `"Color Brightness": {"down": -10}` is the color tuner's Brightness, for every color. The other kinds are `Color Hue`, `Color Saturation`, `Gain`, `Offset`, `Multi-point`, `Brightness` and `Contrast`. Only add ends that someone saw on such a TV. The user can also enter them while calibrating ("The TV stops before …"), which changes nothing by itself: setting the control to its end is the next step, with its own button. A recorded value past an end wins over it.
