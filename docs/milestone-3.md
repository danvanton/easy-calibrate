# Milestone 3: brightness and contrast, and better advice

What the first sessions on a real TV (Hisense 55U8H, HDR10, Spyder5) changed. Tested since then only on a simulated TV that has the problems the real one showed (`internal/guide/u8h_test.go`).

## Brightness and contrast

These decide how light every gray is, which white balance can't fix, so they come right after the first measurements. Both can be skipped, or turned off in Setup.

1. **Contrast** is only changed if bright detail is lost: when a channel gives almost as much light (92 % or more) at one bright step as at the next one up. It then goes down 5 at a time. If that doesn't help, it is put back. SDR compares 100 % with the step below; HDR compares two steps well under the TV's peak, because closer to it a TV compresses the picture on purpose. With a before sweep this uses the readings already taken.
2. **Gamma** (SDR only) is checked on the 50 % patch. If that is more than 15 % off, and 30 % is off the way a wrong gamma would make it rather than a wrong Brightness, the app asks for another Gamma choice and measures it. Choices are recorded by name, and the closest one is kept. It comes before Brightness because on the first SDR session (gamma measured about 2.0; which picture mode the TV was in is unconfirmed) the app tried to fix it with Brightness, going from 50 to 47 to 37.
3. **Brightness** is set on the 10 % patch, to within 15 % of the target or as near as whole clicks get. The first change is at most 3 clicks; after that the measured effect is used. In SDR it stays within 5 clicks of where it started: needing more points to another setting.
4. **White again,** if any of them was changed, because everything is scored against it. SDR also reads black.

An SDR white over 300 nits gets a note, once. How bright to go is the user's choice, so it can be dismissed for good and nothing waits for it.

If Setup has no starting value, the app asks what the TV shows when it needs it.

## How changes are suggested

This replaces the rules in [milestone 1](milestone-1.md) for Gain, Offset and fine-tuning.

- Each control is taken to scale its own channel's light by some percent per click. The app predicts the error after each possible change and suggests the best single one.
- Until a control has been tried, a change is at most 5 clicks. Afterwards at most 20.
- The effect is measured against the channels that weren't touched, so a TV that slowly dims doesn't confuse it. Two channels changed together can both be learned from; all three can't. Nothing is learned when some other setting changed at the same time.
- **A change that does nothing** marks the end of that control's range. The app has it put back and brings the other colors down instead. If going back does have an effect, the end is moved to where the change had reached.
- **Uneven controls.** On an AORUS FV43U, Green hardly did anything from 100 to 95 and then worked three times as strongly, so the app went on to 86 and had to come back to 90. Now, between values already tried, the app goes by what was measured there. Past a control's first change, it only goes as far as wouldn't make things worse if the control got as strong as the other colors' or, when none has been tried and this one seems weak, three times as strong. Replaying that session (`internal/guide/uneven_test.go`) takes 7 changes instead of 9. On simulated TVs with even controls it costs about 0.1 change per calibration, and up to 0.5 with 10-point fine-tuning. Hue and Saturation were checked too: their effect was even in that session, so nothing was changed there.
- **Correcting a number** ("I didn't change the TV") fixes the record and isn't learned from.
- **The Gain patch** is the brightest gray that asks for at most 70 % of an HDR TV's measured peak, and no brighter than the one in Setup.
- **Quick** now stops at 70 % of the pass threshold (2.1 of 3.0), because the steps next to the adjusted one are usually a bit worse.
- Fine-tuning leaves a gray alone below 0.4 nits. The Spyder5 didn't seem to see blue changes at 0.3.
- If the last changes made things worse, the best values are set again, also for Gain and Offset.

## Scores

- Sweeps read 100 % first, so the error shown live is the one in the report.
- The report flags dark steps that pass with a strong tint, and says when the grays are too light or dark overall and which settings affect that.
- If the meter-noise readings drift more than 1 % in one direction, the app asks for a longer warm-up and reads again, up to three more times.

## Known limits

- All the thresholds come from one TV and one meter.
- Brightness aims at the 10 % step only. On the U8H in HDR, 20 % stayed 60 % too light at the best setting; the report says so but the app only guides Gamma in SDR.
- The Gamma step has the first SDR session's readings as a test, but hasn't been used on a real TV.
- Offsets are tuned on 20 %, and what that does to the color at 10 % in HDR is below what the meter can judge.
- The Backlight is only asked about in the [guided setup](guided-setup.md). The report gives the measured white and the usual range for SDR.

## The second real session: 20-point fine-tuning

The same Hisense 55U8H in HDR10, file by file with a Spyder5 (2027-01-01). Grays from 10 to 80% went from an average error of 1.6 to 0.9 and colors from 3.3 to 2.0, but 90 and 100% went from 5.4 to 7.2. Red is at its maximum there, so the white balance that suits the grays below can't hold.

Fine-tuning took 25 readings and 23 changes, and was called repetitive, rightly: at 100, 90, 80 and 30% it tried green, red and blue in turn, undid each, and nothing changed by more than the readings drift. Now:

- **Two controls that did nothing, one of them on the way down, end the step.** Raising a color that is at its maximum does nothing either, so that alone isn't proof.
- **If that happened at peak white,** other grays the TV shows at its peak are read once and left alone.
- **A few clicks that change a color by less than 1% did nothing.** That is about twice the drift between readings. Smaller changes teach the app nothing about a control: one click that drifted by 0.35% had made it ask for 20 clicks.
- **A step that is over goes back to its best values without another reading,** and never to a value past where a control did nothing.

With that session's readings and controls that do nothing, it now takes 14 to 18 readings for the same ten grays.

## The third real session: SDR

The same TV in SDR (2027-01-01): grays from 10 to 90% went from an average error of 1.4 to 0.45, colors from 5.9 to 1.5. Fine-tuning ten grays took 14 readings. Two things cost extra readings, and were fixed:

- **A color control that stops doing anything is left where it still did.** Magenta's Brightness did nothing above 4, and the app went on to 5, 7 and 10. It now goes back to 4, which other brightness levels may need too.
- **A reading of the pattern before is noticed after a step went back to its best values.** The first cyan reading was still blue, but was compared only with the last blue reading, which had other values.
- **Colors move each other, so the app offers a touch-up.** Red was set to 1.6, and was at 3.3 in the final measurement, after the other colors were adjusted. A color that ends at 2 or more, and at least 1 worse than when it was set, can be adjusted again from where it is: at most four changes, until it is about as good as before. Then only the six colors are measured again. It is asked once, and "Keep everything as it is" ends the calibration.
- **One button confirms a change and reads,** when the same pattern stays on. It counts down 3 seconds first, for the TV's menu to go away. "Only note the change" leaves the reading for later.

Still open:

- **Red is at its maximum at 100%** (87% of its share, as in HDR10). Lowering all three Gains together would leave room, for about 13% less light.
