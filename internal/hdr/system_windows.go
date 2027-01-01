package hdr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Supported says whether this computer can use an HDR color profile.
const Supported = true

type windows struct{}

// NewSystem is this computer's displays and color profiles.
func NewSystem() System { return windows{} }

var (
	mscms = syscall.NewLazyDLL("mscms.dll")

	procInstallColorProfile   = mscms.NewProc("InstallColorProfileW")
	procUninstallColorProfile = mscms.NewProc("UninstallColorProfileW")
	procGetColorDirectory     = mscms.NewProc("GetColorDirectoryW")
	procAddDisplayAssociation = mscms.NewProc("ColorProfileAddDisplayAssociation")
	procRemoveDisplayAssoc    = mscms.NewProc("ColorProfileRemoveDisplayAssociation")
	procSetDisplayDefault     = mscms.NewProc("ColorProfileSetDisplayDefaultAssociation")
	procGetDisplayDefault     = mscms.NewProc("ColorProfileGetDisplayDefault")
	procLocalFree             = kernel32.NewProc("LocalFree")
	procGetDisplayConfigSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig    = user32.NewProc("QueryDisplayConfig")
	procDisplayConfigGetInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
	procDisplayConfigSetInfo  = user32.NewProc("DisplayConfigSetDeviceInfo")
)

const (
	scopeCurrentUser = 1 // needs no administrator rights
	typeICC          = 0
	subtypeHDR       = 8 // CPST_EXTENDED_DISPLAY_COLOR_MODE
)

// luid names a graphics card. As an argument it is one 64-bit value.
type luid struct{ low, high uint32 }

func (l luid) arg() uintptr { return uintptr(uint64(l.low) | uint64(l.high)<<32) }

// path is a connection from a graphics card to a monitor (DISPLAYCONFIG_PATH_INFO).
type path struct {
	sourceAdapter luid
	source, _, _  uint32
	targetAdapter luid
	target        uint32
	_             [9]uint32
	_             uint32
}

type infoHeader struct {
	kind, size uint32
	adapter    luid
	id         uint32
}

func activePaths() ([]path, error) {
	const onlyActive = 2
	for range 5 { // the sizes can change in between
		var n, m uint32
		if r, _, _ := procGetDisplayConfigSizes.Call(onlyActive, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&m))); r != 0 {
			return nil, syscall.Errno(r)
		}
		paths, modes := make([]path, n+1), make([][8]uint64, m+1)
		r, _, _ := procQueryDisplayConfig.Call(onlyActive, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&m)), uintptr(unsafe.Pointer(&modes[0])), 0)
		if r == 0 {
			return paths[:n], nil
		}
		if syscall.Errno(r) != syscall.ERROR_INSUFFICIENT_BUFFER {
			return nil, syscall.Errno(r)
		}
	}
	return nil, errors.New("the displays keep changing")
}

// connected is a monitor with the numbers Windows uses for it until the next
// restart.
type connected struct {
	Display
	path
	device string // \\.\DISPLAY1
}

func list() ([]connected, error) {
	paths, err := activePaths()
	if err != nil {
		return nil, fmt.Errorf("finding the monitors: %w", err)
	}
	type output struct {
		outputDesc
		name string
	}
	var outputs []output
	if err := eachOutput(func(_, _ *object, d *outputDesc) bool {
		outputs = append(outputs, output{*d, syscall.UTF16ToString(d.device[:])})
		return true
	}); err != nil {
		return nil, fmt.Errorf("finding the monitors: %w", err)
	}
	var out []connected
	for _, p := range paths {
		src := struct {
			infoHeader
			name [32]uint16
		}{infoHeader: infoHeader{kind: 1, adapter: p.sourceAdapter, id: p.source}}
		src.size = uint32(unsafe.Sizeof(src))
		dst := struct {
			infoHeader
			flags, technology uint32
			maker, product    uint16
			connector         uint32
			name              [64]uint16
			path              [128]uint16
		}{infoHeader: infoHeader{kind: 2, adapter: p.targetAdapter, id: p.target}}
		dst.size = uint32(unsafe.Sizeof(dst))
		if r, _, _ := procDisplayConfigGetInfo.Call(uintptr(unsafe.Pointer(&src))); r != 0 {
			continue
		}
		if r, _, _ := procDisplayConfigGetInfo.Call(uintptr(unsafe.Pointer(&dst))); r != 0 {
			continue
		}
		c := connected{path: p, device: syscall.UTF16ToString(src.name[:])}
		c.Key, c.Name = syscall.UTF16ToString(dst.path[:]), syscall.UTF16ToString(dst.name[:])
		if c.Name == "" {
			c.Name = "Built-in screen"
		}
		for _, o := range outputs {
			if o.name != c.device {
				continue
			}
			c.HDR, c.Bits = o.colorSpace == colorSpaceHDR10, int(o.bits)
			c.Min, c.Peak, c.Full = float64(o.min), float64(o.peak), float64(o.full)
			for i, xy := range o.primaries {
				c.Primaries[i] = [2]float64{float64(xy[0]), float64(xy[1])}
			}
		}
		c.Profile = c.defaultProfile()
		out = append(out, c)
	}
	return out, nil
}

func find(key string) (connected, error) {
	all, err := list()
	if err != nil {
		return connected{}, err
	}
	for _, c := range all {
		if c.Key == key {
			return c, nil
		}
	}
	return connected{}, errors.New("the monitor is no longer connected")
}

// defaultProfile is the file name of the profile Windows uses in HDR.
func (c connected) defaultProfile() string {
	if procGetDisplayDefault.Find() != nil {
		return ""
	}
	var name *[260]uint16
	r, _, _ := procGetDisplayDefault.Call(scopeCurrentUser, c.sourceAdapter.arg(), uintptr(c.source), typeICC, subtypeHDR, uintptr(unsafe.Pointer(&name)))
	if check(r) != nil || name == nil {
		return ""
	}
	defer func() { _, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(name))) }()
	var s []uint16
	for i := 0; i < len(name) && name[i] != 0; i++ { // the text may end before the array does
		s = append(s, name[i])
	}
	return syscall.UTF16ToString(s)
}

func (windows) Displays() ([]Display, error) {
	all, err := list()
	out := make([]Display, len(all))
	for i, c := range all {
		out[i] = c.Display
	}
	return out, err
}

func (windows) Open(key string) (Screen, error) {
	c, err := find(key)
	if err != nil {
		return nil, err
	}
	return openScreen(c.device)
}

func profilePath(name string) (string, error) {
	if name == "" || filepath.Base(name) != name {
		return "", errors.New("unexpected color profile name")
	}
	var dir [260]uint16
	size := uint32(unsafe.Sizeof(dir))
	if r, _, err := procGetColorDirectory.Call(0, uintptr(unsafe.Pointer(&dir)), uintptr(unsafe.Pointer(&size))); r == 0 {
		return "", fmt.Errorf("finding the color profiles: %w", err)
	}
	return filepath.Join(syscall.UTF16ToString(dir[:]), name), nil
}

func (windows) ReadProfile(name string) ([]byte, error) {
	p, err := profilePath(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (windows) Install(key, name string, data []byte) error {
	c, err := find(key)
	if err != nil {
		return err
	}
	if err := procAddDisplayAssociation.Find(); err != nil {
		return errors.New("this version of Windows has no HDR color profiles. It takes Windows 11")
	}
	// Windows copies the file to its own folder, under the same name.
	dir, err := os.MkdirTemp("", "easy-calibrate")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return err
	}
	if r, _, err := procInstallColorProfile.Call(0, uintptr(unsafe.Pointer(wide(file)))); r == 0 {
		return fmt.Errorf("adding the color profile to Windows: %w", err)
	}
	const makeDefault, forHDR = 1, 1
	r, _, _ := procAddDisplayAssociation.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), c.sourceAdapter.arg(), uintptr(c.source), makeDefault, forHDR)
	if err := check(r); err != nil {
		return fmt.Errorf("using the color profile: %w", err)
	}
	return nil
}

func (windows) SetDefault(key, name string) error {
	c, err := find(key)
	if err != nil {
		return err
	}
	r, _, _ := procSetDisplayDefault.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), typeICC, subtypeHDR, c.sourceAdapter.arg(), uintptr(c.source))
	if err := check(r); err != nil {
		return fmt.Errorf("switching to the color profile %s: %w", name, err)
	}
	return nil
}

func (windows) Remove(key, name string) error {
	if !strings.HasPrefix(name, profilePrefix) {
		return errors.New("only Easy Calibrate's own color profiles are removed")
	}
	c, err := find(key)
	if err != nil {
		return err
	}
	r, _, _ := procRemoveDisplayAssoc.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), c.sourceAdapter.arg(), uintptr(c.source), 1)
	err = check(r)
	const deleteFile = 1
	_, _, _ = procUninstallColorProfile.Call(0, uintptr(unsafe.Pointer(wide(name))), deleteFile)
	if err != nil {
		return fmt.Errorf("removing the color profile %s: %w", name, err)
	}
	return nil
}

func (windows) Reload(key string) error {
	c, err := find(key)
	if err != nil {
		return err
	}
	set := func(on uint32) error {
		v := struct {
			infoHeader
			on uint32
		}{infoHeader{kind: 10, adapter: c.targetAdapter, id: c.target}, on}
		v.size = uint32(unsafe.Sizeof(v))
		if r, _, _ := procDisplayConfigSetInfo.Call(uintptr(unsafe.Pointer(&v))); r != 0 {
			return syscall.Errno(r)
		}
		return nil
	}
	if err := set(0); err != nil {
		return fmt.Errorf("switching HDR off for a moment: %w", err)
	}
	time.Sleep(3 * time.Second)
	for range 5 {
		if err = set(1); err == nil {
			for range 20 {
				if d, e := find(key); e == nil && d.HDR {
					return nil
				}
				time.Sleep(500 * time.Millisecond)
			}
		}
		time.Sleep(time.Second)
	}
	return errors.New("HDR didn't come back on. Turn it on with Windows key + Alt + B")
}
