package hdr

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// runID is how Begin names a calibration, and so its file. The folder has
// other files too: undo.json and refused readings.
var runID = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}$`)

// Past returns the saved calibrations that have results, in no special order.
// The scores are the saved ones, so they are what the page showed at the time.
func (r *Runner) Past() []State {
	if r.dir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(r.dir, "*.json"))
	var out []State
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		if !runID.MatchString(id) {
			continue
		}
		st, err := r.PastRun(id)
		if err != nil {
			if !os.IsNotExist(err) {
				log.Printf("skipping a saved calibration: %v", err)
			}
			continue
		}
		out = append(out, st)
	}
	return out
}

// PastRun returns one of them, without its readings. One that is still going
// on, or ended before the monitor was measured, doesn't exist as far as this
// is concerned.
func (r *Runner) PastRun(id string) (State, error) {
	if r.dir == "" || !runID.MatchString(id) {
		return State{}, fs.ErrNotExist
	}
	r.mu.Lock()
	open := r.st.ID == id && (r.busy || r.st.Phase != Done)
	r.mu.Unlock()
	if open {
		return State{}, fs.ErrNotExist
	}
	path := filepath.Join(r.dir, id+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("%s: %w", path, err)
	}
	if st.BeforeScore == nil || len(st.BeforeResult) == 0 {
		return State{}, fs.ErrNotExist
	}
	if st.AfterScore == nil { // stopped before it was checked
		st.Phase = Review
	}
	st.ID, st.SDR = id, r.sdr
	st.Before, st.After, st.Guide = nil, nil, st.Guide.WithoutReadings()
	return st, nil
}

// Started is when a calibration began, by the clock of this computer.
func (st State) Started() time.Time {
	t, _ := time.ParseInLocation("20060102-150405", st.ID, time.Local)
	return t
}

// InUse returns the names of the app's corrections that are on now. One that
// was replaced by hand in Windows isn't. For a monitor that isn't connected,
// it is the one that comes back with it.
func (r *Runner) InUse() map[string]bool {
	r.mu.Lock()
	on := map[string]undo{}
	for key, u := range r.undos {
		if u.Current != "" {
			on[key] = u
		}
	}
	r.mu.Unlock()
	out := map[string]bool{}
	if len(on) == 0 {
		return out
	}
	displays, err := r.sys.Displays()
	if err != nil {
		log.Printf("looking up the color profiles in use: %v", err)
	}
	for _, d := range displays {
		// Neutral: only off while the app measures.
		if u, ok := on[d.Key]; ok && d.Profile != u.Current && (u.Neutral == "" || d.Profile != u.Neutral) {
			delete(on, d.Key)
		}
	}
	for _, u := range on {
		out[u.Current] = true
	}
	return out
}
