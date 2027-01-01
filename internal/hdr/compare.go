package hdr

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

// compareFor is how long a correction stays off to look at the screen without
// it. Then it comes back by itself, in case the page was closed or forgotten.
const compareFor = 5 * time.Minute

// Compare switches the correction that is in use off (before) or on again, to
// see the difference on the screen itself. Off means the profile without any
// correction that the monitor is also measured with, so it is what the "before"
// numbers are about. As that one is on record in undo.json, the correction
// comes back on Close, and after a crash on the next start.
func (r *Runner) Compare(key string, before bool) error {
	r.mu.Lock()
	if !before && r.switching { // left while it was being switched off
		r.mu.Unlock()
		r.Stop()
		r.mu.Lock()
	}
	u, comparing := r.undos[key], r.comparing
	switch {
	case r.busy:
		r.mu.Unlock()
		return errBusy
	case r.st.Phase != Idle && r.st.Phase != Done:
		r.mu.Unlock()
		return errors.New("a calibration is open. Finish or leave it first")
	case u.Current == "":
		r.mu.Unlock()
		return errors.New("there is no correction on this monitor to compare with")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.busy, r.switching, r.cancel, r.done = true, true, cancel, done
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		r.busy, r.switching, r.cancel = false, false, nil
		r.mu.Unlock()
		close(done)
	}()

	if !before {
		return r.compareOn(key)
	}
	if comparing != "" && comparing != key {
		if err := r.endCompare(); err != nil {
			return err
		}
	}
	d, err := r.display(key)
	if err != nil {
		return err
	}
	switch {
	case d.HDR == r.sdr && r.sdr:
		return fmt.Errorf("HDR is on for %s, and this correction is for when it's off. Press Windows key + Alt + B, then try again", d.Name)
	case d.HDR == r.sdr:
		return fmt.Errorf("HDR is off for %s, and this correction is for HDR. Press Windows key + Alt + B, then try again", d.Name)
	case d.Profile != u.Current && (u.Neutral == "" || d.Profile != u.Neutral):
		return errors.New("Windows is using another color profile now, so there is nothing to compare")
	}
	r.mu.Lock()
	r.comparing = key
	r.mu.Unlock()
	if err := r.beginNeutral(ctx, key); err != nil {
		return errors.Join(err, r.endCompare()) // usually it is back already
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.undos[key].Neutral == "" {
		r.comparing = ""
		return errors.New("this correction leaves the picture as it is, so there is nothing to compare")
	}
	r.stopTimer()
	r.compareEnds = time.AfterFunc(r.CompareFor, func() {
		if err := r.Compare(key, false); err != nil && !errors.Is(err, errBusy) {
			log.Printf("switching the correction back on: %v", err)
		}
	})
	return nil
}

// compareOn puts the correction back and makes sure that Windows uses it.
func (r *Runner) compareOn(key string) error {
	r.mu.Lock()
	u := r.undos[key]
	r.mu.Unlock()
	if u.Neutral == "" {
		return nil // it is on
	}
	before, err := r.display(key)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.comparing = key
	r.mu.Unlock()
	if err := r.endCompare(); err != nil {
		return err
	}
	if before.HDR == r.sdr { // the other mode is on, so this can't be seen
		return nil
	}
	b, err := r.sys.ReadProfile(u.Current)
	if err != nil {
		return err
	}
	p, err := ParseProfile(b)
	if err != nil {
		return err
	}
	for end := time.Now().Add(r.LoadWait); ; time.Sleep(r.LoadWait / 12) {
		d, err := r.display(key)
		switch {
		case err != nil:
			return err
		case d.Profile != u.Current:
			return fmt.Errorf("the correction isn't on: Windows is using “%s”, which was picked meanwhile", d.Profile)
		case before.uses(p, d):
			return nil
		}
		if !time.Now().Before(end) {
			return errors.New("the correction is switched back on, but Windows doesn't seem to use it yet. Turn HDR off and on with Windows key + Alt + B, or restart the computer")
		}
	}
}

// endCompare puts the correction back if it is off to compare. Call it with
// r.busy set, before anything else that changes profiles.
func (r *Runner) endCompare() error {
	r.mu.Lock()
	key := r.comparing
	r.mu.Unlock()
	if key == "" {
		return nil
	}
	if err := r.endNeutral(key); err != nil {
		return err
	}
	r.mu.Lock()
	r.comparing = ""
	r.stopTimer()
	r.mu.Unlock()
	return nil
}

// stopTimer is called with r.mu held.
func (r *Runner) stopTimer() {
	if r.compareEnds != nil {
		r.compareEnds.Stop()
		r.compareEnds = nil
	}
}
