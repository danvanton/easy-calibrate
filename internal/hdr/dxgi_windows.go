package hdr

import (
	"fmt"
	"syscall"
	"unsafe"
)

// The few parts of Direct3D 11 that it takes to fill a rectangle with an exact
// HDR10 color. Called directly, so that no C compiler or library is needed.

var (
	dxgiDLL  = syscall.NewLazyDLL("dxgi.dll")
	d3d11DLL = syscall.NewLazyDLL("d3d11.dll")

	procCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")
	procD3D11CreateDevice  = d3d11DLL.NewProc("D3D11CreateDevice")
)

// hresult is a Windows error code from these interfaces.
type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("Windows error 0x%08X", uint32(h)) }

func check(r uintptr) error {
	if int32(r) < 0 {
		return hresult(r)
	}
	return nil
}

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	iidFactory2   = guid{0x50c83a1c, 0xe072, 0x4c48, [8]byte{0x87, 0xb0, 0x36, 0x30, 0xfa, 0x36, 0xa6, 0xd0}}
	iidOutput6    = guid{0x068346e8, 0xaaec, 0x4b84, [8]byte{0xad, 0xd7, 0x13, 0x7f, 0x51, 0x3f, 0x77, 0xa1}}
	iidSwapChain3 = guid{0x94d99bdb, 0xf1f8, 0x4ab0, [8]byte{0xb2, 0x36, 0x7d, 0xa0, 0x17, 0x0e, 0xda, 0xb1}}
	iidContext1   = guid{0xbb2c6faa, 0xb5fb, 0x4082, [8]byte{0x8e, 0x6b, 0x38, 0x8b, 0x8c, 0xfa, 0x90, 0xe1}}
	iidTexture2D  = guid{0x6f15aaf2, 0xd208, 0x4e89, [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

// Places of the methods used, from the Windows SDK headers.
const (
	unknownQueryInterface = 0
	unknownRelease        = 2

	factoryEnumAdapters1          = 12
	factoryCreateSwapChainForHwnd = 15
	adapterEnumOutputs            = 7
	outputGetDesc1                = 27

	deviceCreateTexture2D        = 5
	deviceCreateRenderTargetView = 9
	contextMap                   = 14
	contextUnmap                 = 15
	contextCopyResource          = 47
	contextClearRenderTargetView = 50
	contextClearView             = 132

	swapPresent                = 8
	swapGetBuffer              = 9
	swapCheckColorSpaceSupport = 37
	swapSetColorSpace1         = 38
)

// object is a COM interface: a pointer to its table of methods.
type object struct{ methods *[140]uintptr }

// call keeps what the arguments point to in place until it returns.
//
//go:uintptrescapes
func (o *object) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return check(r)
}

func (o *object) release() {
	if o != nil {
		_ = o.call(unknownRelease)
	}
}

func (o *object) as(id *guid) (*object, error) {
	var out *object
	err := o.call(unknownQueryInterface, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

type rect struct{ left, top, right, bottom int32 }

// outputDesc is DXGI_OUTPUT_DESC1.
type outputDesc struct {
	device          [32]uint16
	area            rect
	attached        int32
	rotation        uint32
	monitor         uintptr
	bits            uint32
	colorSpace      uint32
	primaries       [4][2]float32
	min, peak, full float32
}

const colorSpaceHDR10 = 12 // DXGI_COLOR_SPACE_RGB_FULL_G2084_NONE_P2020

func newFactory() (*object, error) {
	var f *object
	r, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidFactory2)), uintptr(unsafe.Pointer(&f)))
	return f, check(r)
}

// eachOutput calls f for every screen, with the graphics card it is on, until
// f returns false. A new factory each time, since an old one keeps reporting
// what was true when it was made.
func eachOutput(f func(factory, adapter *object, d *outputDesc) bool) error {
	factory, err := newFactory()
	if err != nil {
		return err
	}
	defer factory.release()
	more := true
	for i := uintptr(0); more; i++ {
		var adapter *object
		if factory.call(factoryEnumAdapters1, i, uintptr(unsafe.Pointer(&adapter))) != nil {
			break // no more
		}
		for j := uintptr(0); more; j++ {
			var out *object
			if adapter.call(adapterEnumOutputs, j, uintptr(unsafe.Pointer(&out))) != nil {
				break
			}
			if out6, err := out.as(&iidOutput6); err == nil {
				var d outputDesc
				if out6.call(outputGetDesc1, uintptr(unsafe.Pointer(&d))) == nil && d.attached != 0 {
					more = f(factory, adapter, &d)
				}
				out6.release()
			}
			out.release()
		}
		adapter.release()
	}
	return nil
}

// painter fills rectangles in a window with HDR10 colors.
type painter struct {
	device, context, swap, view *object
}

const formatRGB10A2 = 24 // DXGI_FORMAT_R10G10B10A2_UNORM

// newPainter makes one for a window. Without an adapter it draws in software,
// for tests.
func newPainter(factory, adapter *object, hwnd uintptr, width, height int32) (p *painter, err error) {
	p = &painter{}
	defer func() {
		if err != nil {
			p.close()
			p = nil
		}
	}()
	const driverUnknown, driverSoftware, sdkVersion = 0, 5, 7
	driver := uintptr(driverUnknown)
	if adapter == nil {
		driver = driverSoftware
	}
	var context *object
	r, _, _ := procD3D11CreateDevice.Call(uintptr(unsafe.Pointer(adapter)), driver, 0, 0, 0, 0, sdkVersion,
		uintptr(unsafe.Pointer(&p.device)), 0, uintptr(unsafe.Pointer(&context)))
	if err = check(r); err != nil {
		return p, fmt.Errorf("starting Direct3D: %w", err)
	}
	p.context, err = context.as(&iidContext1)
	context.release()
	if err != nil {
		return p, fmt.Errorf("starting Direct3D: %w", err)
	}
	// DXGI_SWAP_CHAIN_DESC1
	desc := [12]uint32{uint32(width), uint32(height), formatRGB10A2, 0, 1, 0, 0x20 /* render target */, 2, /* buffers */
		0 /* stretch */, 4 /* flip, discard */, 3 /* ignore alpha */, 0}
	var swap *object
	if err = factory.call(factoryCreateSwapChainForHwnd, uintptr(unsafe.Pointer(p.device)), hwnd, uintptr(unsafe.Pointer(&desc)), 0, 0, uintptr(unsafe.Pointer(&swap))); err != nil {
		return p, fmt.Errorf("making the pattern window: %w", err)
	}
	p.swap, err = swap.as(&iidSwapChain3)
	swap.release()
	if err != nil {
		return p, fmt.Errorf("making the pattern window: %w", err)
	}
	var buffer *object
	if err = p.swap.call(swapGetBuffer, 0, uintptr(unsafe.Pointer(&iidTexture2D)), uintptr(unsafe.Pointer(&buffer))); err != nil {
		return p, fmt.Errorf("making the pattern window: %w", err)
	}
	err = p.device.call(deviceCreateRenderTargetView, uintptr(unsafe.Pointer(buffer)), 0, uintptr(unsafe.Pointer(&p.view)))
	buffer.release()
	return p, err
}

// hdr10 tells Windows that the colors are HDR10 signal values. Windows then
// passes them on without tone mapping.
func (p *painter) hdr10() error {
	var support uint32
	if err := p.swap.call(swapCheckColorSpaceSupport, colorSpaceHDR10, uintptr(unsafe.Pointer(&support))); err != nil {
		return err
	}
	if support&1 == 0 {
		return fmt.Errorf("the graphics card can't show HDR10 in a window")
	}
	return p.swap.call(swapSetColorSpace1, colorSpaceHDR10)
}

// fill is a rectangle and its color in 10-bit signal values.
type fill struct {
	area rect
	rgb  [3]int
}

func (p *painter) draw(fills []fill) {
	color := func(rgb [3]int) [4]float32 {
		return [4]float32{float32(rgb[0]) / maxCode, float32(rgb[1]) / maxCode, float32(rgb[2]) / maxCode, 1}
	}
	black := color([3]int{})
	_ = p.context.call(contextClearRenderTargetView, uintptr(unsafe.Pointer(p.view)), uintptr(unsafe.Pointer(&black)))
	for i := range fills {
		c := color(fills[i].rgb)
		_ = p.context.call(contextClearView, uintptr(unsafe.Pointer(p.view)), uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&fills[i].area)), 1)
	}
}

// show draws and waits until the picture is on its way to the screen. Twice,
// so that both buffers have it.
func (p *painter) show(fills []fill) error {
	for range 2 {
		p.draw(fills)
		if err := p.swap.call(swapPresent, 1, 0); err != nil {
			return fmt.Errorf("showing the pattern: %w", err)
		}
	}
	return nil
}

func (p *painter) close() {
	p.view.release()
	p.swap.release()
	p.context.release()
	p.device.release()
}
