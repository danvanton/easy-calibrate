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

// Supported says whether this computer can use these color profiles.
const Supported = true

type windows struct{ sdr bool }

// NewSystem is this computer's displays and color profiles, for HDR or SDR.
func NewSystem(sdr bool) System { return windows{sdr} }

// subtype is which of a display's two default profiles this is about.
func (w windows) subtype() uintptr {
	if w.sdr {
		return subtypeSDR
	}
	return subtypeHDR
}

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
	subtypeSDR       = 7 // CPST_STANDARD_DISPLAY_COLOR_MODE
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
	canHDR bool
}

func (w windows) list() ([]connected, error) {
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
		switch dst.technology {
		case 6, 11, 13, 0x80000000: // LVDS, embedded DisplayPort or UDI, internal
			c.BuiltIn = true
		}
		if c.Name == "" || c.BuiltIn { // the panel's part number, if anything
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
		// DISPLAYCONFIG_GET_ADVANCED_COLOR_INFO: on means HDR, or that Windows
		// manages the colors in SDR.
		color := struct {
			infoHeader
			flags, encoding, bits uint32
		}{infoHeader: infoHeader{kind: 9, adapter: p.targetAdapter, id: p.target}}
		color.size = uint32(unsafe.Sizeof(color))
		if r, _, _ := procDisplayConfigGetInfo.Call(uintptr(unsafe.Pointer(&color))); r == 0 {
			const supported, on = 1, 2
			c.canHDR = color.flags&supported != 0
			c.Auto = color.flags&on != 0 && !c.HDR
		}
		c.Profile = c.defaultProfile(w.subtype())
		out = append(out, c)
	}
	return out, nil
}

func (w windows) find(key string) (connected, error) {
	all, err := w.list()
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

// defaultProfile is the file name of the profile Windows uses.
func (c connected) defaultProfile(subtype uintptr) string {
	if procGetDisplayDefault.Find() != nil {
		return ""
	}
	var name *[260]uint16
	r, _, _ := procGetDisplayDefault.Call(scopeCurrentUser, c.sourceAdapter.arg(), uintptr(c.source), typeICC, subtype, uintptr(unsafe.Pointer(&name)))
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

func (w windows) Displays() ([]Display, error) {
	if procAddDisplayAssociation.Find() != nil { // Windows 10
		return nil, ErrUnsupported
	}
	all, err := w.list()
	out := make([]Display, len(all))
	for i, c := range all {
		out[i] = c.Display
	}
	return out, err
}

func (w windows) Open(key string) (Screen, error) {
	c, err := w.find(key)
	if err != nil {
		return nil, err
	}
	return openScreen(c.device, w.sdr)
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

func (w windows) Install(key, name string, data []byte) error {
	c, err := w.find(key)
	if err != nil {
		return err
	}
	if err := procAddDisplayAssociation.Find(); err != nil {
		return errors.New("this version of Windows can't use these color profiles. It takes Windows 11")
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
	const makeDefault = 1
	forHDR := uintptr(1)
	if w.sdr {
		forHDR = 0
	}
	r, _, _ := procAddDisplayAssociation.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), c.sourceAdapter.arg(), uintptr(c.source), makeDefault, forHDR)
	if err := check(r); err != nil {
		return fmt.Errorf("using the color profile: %w", err)
	}
	return nil
}

func (w windows) SetDefault(key, name string) error {
	c, err := w.find(key)
	if err != nil {
		return err
	}
	r, _, _ := procSetDisplayDefault.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), typeICC, w.subtype(), c.sourceAdapter.arg(), uintptr(c.source))
	if err := check(r); err != nil {
		return fmt.Errorf("switching to the color profile %s: %w", name, err)
	}
	return nil
}

func (w windows) Remove(key, name string) error {
	if !strings.HasPrefix(name, appPrefix) {
		return errors.New("only Easy Calibrate's own color profiles are removed")
	}
	c, err := w.find(key)
	if err != nil {
		return err
	}
	forHDR := uintptr(1)
	if w.sdr {
		forHDR = 0
	}
	r, _, _ := procRemoveDisplayAssoc.Call(scopeCurrentUser, uintptr(unsafe.Pointer(wide(name))), c.sourceAdapter.arg(), uintptr(c.source), forHDR)
	err = check(r)
	const deleteFile = 1
	_, _, _ = procUninstallColorProfile.Call(0, uintptr(unsafe.Pointer(wide(name))), deleteFile)
	if err != nil {
		// Fine if it was already gone, because someone removed it in Settings.
		if p, e := profilePath(name); e == nil {
			if _, e = os.Stat(p); errors.Is(e, os.ErrNotExist) && c.defaultProfile(w.subtype()) != name {
				return nil
			}
		}
		return fmt.Errorf("removing the color profile %s: %w", name, err)
	}
	return nil
}

func (w windows) Reload(key string) error {
	c, err := w.find(key)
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
	is := func(hdr bool) bool {
		for range 20 {
			if d, e := w.find(key); e == nil && d.HDR == hdr {
				return true
			}
			time.Sleep(500 * time.Millisecond)
		}
		return false
	}
	// The other mode and back.
	before, after := uint32(0), uint32(1)
	if w.sdr {
		if !c.canHDR {
			return errNoReload
		}
		before, after = 1, 0
	}
	if err := set(before); err != nil {
		return fmt.Errorf("switching HDR for a moment: %w", err)
	}
	time.Sleep(3 * time.Second)
	for range 5 {
		if set(after) == nil && is(after == 1) {
			return nil
		}
		time.Sleep(time.Second)
	}
	if w.sdr {
		return errors.New("HDR didn't go off again. Turn it off with Windows key + Alt + B")
	}
	return errors.New("HDR didn't come back on. Turn it on with Windows key + Alt + B")
}
