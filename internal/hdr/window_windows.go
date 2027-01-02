package hdr

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx              = user32.NewProc("RegisterClassExW")
	procCreateWindowEx               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                = user32.NewProc("DestroyWindow")
	procDefWindowProc                = user32.NewProc("DefWindowProcW")
	procPeekMessage                  = user32.NewProc("PeekMessageW")
	procTranslateMessage             = user32.NewProc("TranslateMessage")
	procDispatchMessage              = user32.NewProc("DispatchMessageW")
	procSetForegroundWindow          = user32.NewProc("SetForegroundWindow")
	procSetCursor                    = user32.NewProc("SetCursor")
	procWindowFromPoint              = user32.NewProc("WindowFromPoint")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
	procSetThreadExecutionState      = kernel32.NewProc("SetThreadExecutionState")
	procGetModuleHandle              = kernel32.NewProc("GetModuleHandleW")
)

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil { // has a zero byte; nothing here does
		return new(uint16)
	}
	return p
}

// The full-screen pattern window that is up, and whether it was clicked. Only
// one calibration runs at a time.
var (
	patternWindow  atomic.Uintptr
	patternStopped atomic.Bool
)

func windowProc(hwnd, msg, w, l uintptr) uintptr {
	const wmClose, wmKeyDown, wmSetCursor, wmLeftDown, wmRightDown, escape = 0x10, 0x100, 0x20, 0x201, 0x204, 0x1b
	switch {
	case msg == wmSetCursor:
		if hwnd == patternWindow.Load() { // no mouse pointer on the patterns
			_, _, _ = procSetCursor.Call(0)
			return 1
		}
	case msg == wmClose, msg == wmLeftDown, msg == wmRightDown, msg == wmKeyDown && w == escape:
		if hwnd == patternWindow.Load() {
			patternStopped.Store(true)
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, w, l)
	return r
}

var windowClass = func() func() (uintptr, error) {
	var atom uintptr
	return func() (uintptr, error) { // only called on the window's thread
		if atom != 0 {
			return atom, nil
		}
		instance, _, _ := procGetModuleHandle.Call(0)
		c := struct {
			size, style        uint32
			proc               uintptr
			extra1, extra2     int32
			instance, icon     uintptr
			cursor, background uintptr
			menu, name         *uint16
			smallIcon          uintptr
		}{proc: syscall.NewCallback(windowProc), instance: instance, name: wide("EasyCalibratePatterns")}
		c.size = uint32(unsafe.Sizeof(c))
		r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&c)))
		if r == 0 {
			return 0, fmt.Errorf("making the pattern window: %w", err)
		}
		atom = r
		return atom, nil
	}
}()

type window struct {
	hwnd  uintptr
	area  rect
	paint *painter
}

// openWindow makes a window without a frame, on top of everything else. Call
// it on the thread that handles the window's messages.
func openWindow(factory, adapter *object, area rect) (*window, error) {
	class, err := windowClass()
	if err != nil {
		return nil, err
	}
	const topmost, toolWindow, popup, visible = 0x8, 0x80, 0x80000000, 0x10000000
	hwnd, _, err := procCreateWindowEx.Call(topmost|toolWindow, class, uintptr(unsafe.Pointer(wide("Easy Calibrate patterns"))), popup|visible,
		uintptr(area.left), uintptr(area.top), uintptr(area.right-area.left), uintptr(area.bottom-area.top), 0, 0, 0, 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("making the pattern window: %w", err)
	}
	w := &window{hwnd: hwnd, area: area}
	if w.paint, err = newPainter(factory, adapter, hwnd, area.right-area.left, area.bottom-area.top); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *window) close() {
	if w == nil {
		return
	}
	if w.paint != nil {
		w.paint.close()
	}
	patternWindow.CompareAndSwap(w.hwnd, 0)
	_, _, _ = procDestroyWindow.Call(w.hwnd)
}

func pumpMessages() {
	var msg struct {
		hwnd   uintptr
		id     uint32
		w, l   uintptr
		time   uint32
		x, y   int32
		unused uint32
	}
	for {
		const remove = 1
		r, _, _ := procPeekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, remove)
		if r == 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// screen runs the pattern window on a thread of its own, as Windows wants.
type screen struct {
	do   chan func() // runs on the window's thread
	quit chan struct{}
	gone chan struct{}
	stop sync.Once
}

// physicalPixels has Windows use real pixels for this thread, whatever the
// scaling in Settings.
func physicalPixels() {
	const perMonitorV2 = ^uintptr(3) // -4
	if procSetThreadDpiAwarenessContext.Find() == nil {
		_, _, _ = procSetThreadDpiAwarenessContext.Call(perMonitorV2)
	}
}

// openScreen starts the pattern window's thread for a screen, by its Windows
// name (such as \\.\DISPLAY1).
func openScreen(device string, sdr bool) (Screen, error) {
	s := &screen{do: make(chan func()), quit: make(chan struct{}), gone: make(chan struct{})}
	go func() {
		runtime.LockOSThread() // never unlocked: the thread ends with the goroutine
		defer close(s.gone)
		physicalPixels()
		const continuous, system, display = 0x80000000, 1, 2
		_, _, _ = procSetThreadExecutionState.Call(continuous | system | display) // no sleep or screen saver
		for {
			pumpMessages()
			select {
			case f := <-s.do:
				f()
			case <-s.quit:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	p := &pattern{s: s, device: device, sdr: sdr}
	return p, nil
}

func (s *screen) run(f func() error) error {
	done := make(chan error, 1)
	select {
	case s.do <- func() { done <- f() }:
		return <-done
	case <-s.gone:
		return errors.New("the pattern window is closed")
	}
}

// pattern is the Screen that the calibration uses.
type pattern struct {
	s      *screen
	device string
	sdr    bool
	win    *window
	full   bool
}

// open replaces the window by a full-screen one, or by a square in the middle.
// Call it on the window's thread.
func (p *pattern) open(full bool) error {
	p.win.close()
	p.win = nil
	err := errors.New("the monitor is no longer connected")
	e := eachOutput(func(factory, adapter *object, d *outputDesc) bool {
		if syscall.UTF16ToString(d.device[:]) != p.device {
			return true
		}
		if hdr := d.colorSpace == colorSpaceHDR10; hdr == p.sdr {
			err = errors.New("HDR was switched on or off meanwhile. Switch it back with Windows key + Alt + B")
			return false
		}
		area := d.area
		if !full {
			w, h := area.right-area.left, area.bottom-area.top
			side := h * 24 / 100
			area.left, area.top = area.left+(w-side)/2, area.top+(h-side)/2
			area.right, area.bottom = area.left+side, area.top+side
		}
		if p.win, err = openWindow(factory, adapter, area); err != nil {
			return false
		}
		// In SDR the colors are plain sRGB signals, which is the default.
		if !p.sdr {
			err = p.win.paint.hdr10()
		}
		if err != nil {
			p.win.close()
			p.win = nil
			return false
		}
		p.full = full
		if full {
			patternStopped.Store(false)
			patternWindow.Store(p.win.hwnd)
			_, _, _ = procSetForegroundWindow.Call(p.win.hwnd) // so that Esc works; a click always does
		}
		return false
	})
	if e != nil {
		return e
	}
	return err
}

func (p *pattern) Place() error {
	return p.s.run(func() error {
		if err := p.open(false); err != nil {
			return err
		}
		side := p.win.area.right - p.win.area.left
		square := func(level float64) error {
			return p.win.paint.show([]fill{{rect{0, 0, side, side}, gray(level).RGB}})
		}
		// Left standing, it is dimmed, to spare OLED screens.
		up := p.win
		time.AfterFunc(squareDims, func() {
			_ = p.s.run(func() error {
				if p.win != up {
					return nil
				}
				return square(20)
			})
		})
		return square(55)
	})
}

// squareDims is how long the square to put the meter on stays bright.
const squareDims = 5 * time.Minute

func (p *pattern) Show(patch Patch, progress float64) error {
	return p.s.run(func() error {
		if p.win == nil || !p.full {
			if err := p.open(true); err != nil {
				return err
			}
		}
		w, h := p.win.area.right-p.win.area.left, p.win.area.bottom-p.win.area.top
		return p.win.paint.show(layout(w, h, patch, progress))
	})
}

// layout is the patch in the middle and the progress line at the bottom.
func layout(w, h int32, patch Patch, progress float64) []fill {
	k := math.Sqrt(patch.Window)
	pw, ph := int32(math.Round(float64(w)*k)), int32(math.Round(float64(h)*k))
	x, y := (w-pw)/2, (h-ph)/2
	out := []fill{{rect{x, y, x + pw, y + ph}, patch.RGB}}
	if bar := int32(float64(w) * progress); patch.Window < 1 && bar > 0 {
		out = append(out, fill{rect{0, h - max(h/270, 2), bar, h}, gray(25).RGB})
	}
	return out
}

func (p *pattern) Check() error {
	return p.s.run(func() error {
		pumpMessages()
		if patternStopped.Load() {
			return ErrStopped
		}
		if p.win == nil {
			return errors.New("the pattern window is closed")
		}
		a := p.win.area
		x, y := uint32((a.left+a.right)/2), uint32((a.top+a.bottom)/2)
		at, _, _ := procWindowFromPoint.Call(uintptr(uint64(x) | uint64(y)<<32))
		if at != p.win.hwnd {
			return errors.New("another window is over the patterns. Close or move it")
		}
		return nil
	})
}

func (p *pattern) Close() {
	_ = p.s.run(func() error { p.win.close(); p.win = nil; return nil })
	p.s.stop.Do(func() { close(p.s.quit) })
	<-p.s.gone
}
