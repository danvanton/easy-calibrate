package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danvanton/easy-calibrate/internal/guide"
	"github.com/danvanton/easy-calibrate/internal/patterns"
	"github.com/danvanton/easy-calibrate/internal/session"
)

// Profile is a named set of TV settings to refer back to, with the results
// they measured. It is a copy, so that the user can correct it by hand without
// changing the session's record.
type Profile struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	SessionID string    `json:"sessionId,omitempty"` // empty for one entered by hand
	// Setup holds the settings as they are now, and the options to start a
	// new session with.
	Setup   session.Setup `json:"setup"`
	Notes   string        `json:"notes"`
	Results *Results      `json:"results,omitempty"`
}

// Results is what the session measured, and the settings it measured last.
type Results struct {
	Date     time.Time          `json:"date"`
	Settings map[string]string  `json:"settings"`
	Controls map[string]float64 `json:"controls"`
	Report   Report             `json:"report"`
}

// values is everything on the TV: text settings, then control values.
type values struct {
	settings map[string]string
	controls map[string]float64
}

// tidy combines the settings noted in Setup with the values logged since. A
// logged "Brightness 47" is newer than the "Brightness: 50" from Setup.
func tidy(settings map[string]string, controls map[string]float64) values {
	v := values{settings: map[string]string{}, controls: maps.Clone(controls)}
	for k, x := range settings {
		if strings.TrimSpace(x) != "" {
			v.settings[k] = x
		}
	}
	for c, x := range controls {
		for k := range settings {
			if strings.EqualFold(strings.TrimSpace(k), c) {
				v.settings[k] = num(x)
				delete(v.controls, c)
			}
		}
	}
	return v
}

// newProfile copies a session's settings and results.
func newProfile(s *session.Session) *Profile {
	p := &Profile{SessionID: s.ID, Setup: s.Setup}
	now := tidy(s.Setup.Settings, s.Controls)
	p.Setup.Settings, p.Setup.Controls = now.settings, now.controls
	if rep := BuildReport(s); rep.Before != nil || rep.After != nil {
		// Values logged after the final sweep haven't been measured.
		measured := now
		if s.End != nil {
			measured = tidy(s.End.Settings, s.End.Controls)
		}
		rep.Adjustments = nil // the session keeps the history
		p.Results = &Results{Date: s.Readings[len(s.Readings)-1].Time, Settings: measured.settings, Controls: measured.controls, Report: rep}
	}
	return p
}

func (p *Profile) check() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("give the profile a name")
	}
	if _, err := patterns.ParseFormat(string(p.Setup.Format)); err != nil {
		return err
	}
	return nil
}

// profileStore keeps one file per profile.
type profileStore struct{ dir string }

var profileID = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}(-[0-9]+)?$`)

func (st profileStore) path(id string) (string, error) {
	if !profileID.MatchString(id) {
		return "", fs.ErrNotExist
	}
	return filepath.Join(st.dir, id+".json"), nil
}

func (st profileStore) load(id string) (*Profile, error) {
	path, err := st.path(id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Profile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p.ID = id
	return &p, nil
}

// list returns every profile, newest first.
func (st profileStore) list() []*Profile {
	files, _ := filepath.Glob(filepath.Join(st.dir, "*.json"))
	out := []*Profile{}
	for _, f := range files {
		p, err := st.load(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil {
			log.Printf("skipping profile: %v", err)
			continue
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b *Profile) int { return b.Created.Compare(a.Created) })
	return out
}

func (st profileStore) save(p *Profile) error {
	p.Updated = time.Now()
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return err
	}
	if p.ID == "" {
		p.Created = p.Updated
		base := p.Created.Format("20060102-150405")
		p.ID = base
		for n := 2; ; n++ {
			if _, err := os.Stat(filepath.Join(st.dir, p.ID+".json")); errors.Is(err, fs.ErrNotExist) {
				break
			}
			p.ID = fmt.Sprintf("%s-%d", base, n)
		}
	}
	path, err := st.path(p.ID)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (s *Server) profiles() profileStore {
	return profileStore{filepath.Join(s.cfg.SessionDir, "profiles")}
}

// profileSessionLocked is the session a new profile is made from: the open
// one, or else the last one if it was finished.
func (s *Server) profileSessionLocked() *session.Session {
	if s.sess != nil {
		return s.sess
	}
	if last, err := session.Latest(s.cfg.SessionDir); err == nil && last != nil && last.Phase == guide.PhaseDone {
		return last
	}
	return nil
}

func profileFail(w http.ResponseWriter, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		fail(w, http.StatusNotFound, errors.New("that profile no longer exists"))
		return
	}
	fail(w, http.StatusInternalServerError, err)
}

func (s *Server) handleProfiles(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := struct {
		Profiles []*Profile `json:"profiles"`
		// The session that can be saved, for the button's label.
		Session *session.Setup `json:"session,omitempty"`
		ID      string         `json:"sessionId,omitempty"`
		Open    bool           `json:"open"` // it is still going
	}{Profiles: s.profiles().list(), Open: s.sess != nil}
	if from := s.profileSessionLocked(); from != nil {
		resp.Session, resp.ID = &from.Setup, from.ID
	}
	writeJSON(w, resp)
}

// profileEdit is what can be typed in for a profile. Results come from the
// session only.
type profileEdit struct {
	Name        string             `json:"name"`
	TV          string             `json:"tv"`
	Input       string             `json:"input"`
	PictureMode string             `json:"pictureMode"`
	Format      patterns.Format    `json:"format"` // only when entered by hand
	Preset      string             `json:"preset"`
	Settings    map[string]string  `json:"settings"`
	Controls    map[string]float64 `json:"controls"`
	Notes       string             `json:"notes"`
}

func (e profileEdit) apply(p *Profile) {
	p.Name, p.Notes = e.Name, e.Notes
	su := &p.Setup
	su.TV, su.Input, su.PictureMode, su.Preset = e.TV, e.Input, e.PictureMode, e.Preset
	now := tidy(e.Settings, e.Controls)
	su.Settings, su.Controls = now.settings, now.controls
	if p.Results == nil {
		su.Format = e.Format
	}
}

// handleNewProfile saves the session as a profile, or one entered by hand.
func (s *Server) handleNewProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string       `json:"sessionId"`
		Name      string       `json:"name"`
		Profile   *profileEdit `json:"profile"`
	}
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &Profile{Name: req.Name}
	if req.Profile != nil {
		// The same options Setup starts out with.
		p.Setup.Color, p.Setup.BeforeSweep = true, true
		p.Setup.Normalize()
		req.Profile.apply(p)
	} else {
		from := s.profileSessionLocked()
		if from == nil || from.ID != req.SessionID {
			fail(w, http.StatusConflict, errors.New("that session is no longer open"))
			return
		}
		p = newProfile(from)
		p.Name = req.Name
	}
	s.saveProfile(w, p)
}

func (s *Server) saveProfile(w http.ResponseWriter, p *Profile) {
	if err := p.check(); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.profiles().save(p); err != nil {
		profileFail(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) handleEditProfile(w http.ResponseWriter, r *http.Request) {
	var req profileEdit
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.profiles().load(r.PathValue("id"))
	if err != nil {
		profileFail(w, err)
		return
	}
	req.apply(p)
	s.saveProfile(w, p)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.profiles().path(r.PathValue("id"))
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil {
		profileFail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
