//go:build !windows

package hdr

type unsupported struct{}

// NewSystem is this computer's displays and color profiles, for HDR or SDR.
func NewSystem(bool) System { return unsupported{} }

// Supported says whether this computer can use these color profiles.
const Supported = false

func (unsupported) Displays() ([]Display, error)         { return nil, ErrUnsupported }
func (unsupported) Open(string) (Screen, error)          { return nil, ErrUnsupported }
func (unsupported) ReadProfile(string) ([]byte, error)   { return nil, ErrUnsupported }
func (unsupported) Install(string, string, []byte) error { return ErrUnsupported }
func (unsupported) SetDefault(string, string) error      { return ErrUnsupported }
func (unsupported) Remove(string, string) error          { return ErrUnsupported }
func (unsupported) Reload(string) error                  { return ErrUnsupported }
