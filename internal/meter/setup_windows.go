package meter

import (
	"fmt"
	"syscall"
	"unsafe"
)

// runElevated opens a program through the Windows shell, which shows the
// permission prompt. A plain exec can't start a program that needs one.
func runElevated(path string) error {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	const showNormal = 1
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, showNormal)
	switch {
	case r > 32: // ShellExecute's documented success range
		return nil
	case r == 5: // SE_ERR_ACCESSDENIED
		return fmt.Errorf("the driver was not installed: Windows permission was not given")
	default:
		return fmt.Errorf("could not open the driver installer (Windows error %d)", r)
	}
}
