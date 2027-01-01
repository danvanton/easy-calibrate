package hdr

import (
	"runtime"
	"testing"
	"unsafe"
)

// readBack copies what is about to be shown and returns single pixels of it.
func readBack(t *testing.T, p *painter, w, h int32) func(x, y int32) [3]int {
	t.Helper()
	var back, copied *object
	if err := p.swap.call(swapGetBuffer, 0, uintptr(unsafe.Pointer(&iidTexture2D)), uintptr(unsafe.Pointer(&back))); err != nil {
		t.Fatal(err)
	}
	defer back.release()
	desc := [11]uint32{uint32(w), uint32(h), 1, 1, formatRGB10A2, 1, 0, 3 /* staging */, 0, 0x20000 /* read */, 0}
	if err := p.device.call(deviceCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&copied))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(copied.release)
	_ = p.context.call(contextCopyResource, uintptr(unsafe.Pointer(copied)), uintptr(unsafe.Pointer(back)))
	var m struct {
		data       unsafe.Pointer
		row, depth uint32
	}
	if err := p.context.call(contextMap, uintptr(unsafe.Pointer(copied)), 0, 1, 0, uintptr(unsafe.Pointer(&m))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.context.call(contextUnmap, uintptr(unsafe.Pointer(copied)), 0) })
	return func(x, y int32) [3]int {
		v := *(*uint32)(unsafe.Add(m.data, int(y)*int(m.row)+4*int(x)))
		return [3]int{int(v & 1023), int(v >> 10 & 1023), int(v >> 20 & 1023)}
	}
}

// The window draws exactly the signal values it was given. Whether the monitor
// shows them right takes a meter.
func TestPatternPixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	physicalPixels()
	factory, err := newFactory()
	if err != nil {
		t.Fatal(err)
	}
	defer factory.release()
	const w, h = 800, 600
	win, err := openWindow(factory, nil, rect{0, 0, w, h})
	if err != nil {
		t.Fatal(err)
	}
	defer win.close()
	pumpMessages()
	for _, p := range append(Plan(), sdrPlan()...) {
		fills := layout(w, h, p, 0.5)
		if err := win.paint.show(fills); err != nil {
			t.Fatal(err)
		}
		win.paint.draw(fills)
		at := readBack(t, win.paint, w, h)
		if got := at(w/2, h/2); got != p.RGB {
			t.Errorf("%s: drew %v, want %v", p.Name, got, p.RGB)
		}
		if p.Window == 1 {
			if got := at(1, 1); got != p.RGB {
				t.Errorf("%s doesn't fill the screen: %v", p.Name, got)
			}
			continue
		}
		if got := at(w/2, 60); got != [3]int{} {
			t.Errorf("%s: %v beside the patch", p.Name, got)
		}
		if got := at(10, h-1); got != gray(25).RGB {
			t.Errorf("%s: progress line is %v", p.Name, got)
		}
	}
}

func TestDisplays(t *testing.T) {
	ds, err := NewSystem(false).Displays()
	if err != nil {
		t.Skip("no displays here:", err)
	}
	for _, d := range ds {
		t.Logf("%+v", d)
		if d.Key == "" || d.Name == "" {
			t.Errorf("no name: %+v", d)
		}
		if d.HDR {
			continue
		}
		s, err := NewSystem(false).Open(d.Key)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Place(); err == nil {
			t.Error("showed HDR patterns with HDR off")
		}
		s.Close()
	}
}
