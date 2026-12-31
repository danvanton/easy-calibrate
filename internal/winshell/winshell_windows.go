// Package winshell asks the Windows shell to open things.
package winshell

import (
	"fmt"
	"syscall"
	"unsafe"
)

// Error is a ShellExecute failure code (32 or less).
type Error uintptr

// ErrAccessDenied is also what declining the Windows permission prompt gives.
const ErrAccessDenied Error = 5

func (e Error) Error() string { return fmt.Sprintf("Windows error %d", uintptr(e)) }

// Open opens a web address in the default browser, or a file with its program.
func Open(target string) error { return execute("open", target) }

// OpenElevated opens a program after Windows has asked the user for permission.
// A plain exec can't start a program that needs it.
func OpenElevated(path string) error { return execute("runas", path) }

func execute(verb, target string) error {
	v, err := syscall.UTF16PtrFromString(verb)
	if err != nil {
		return err
	}
	t, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	const showNormal = 1
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(t)), 0, 0, showNormal)
	if r > 32 { // ShellExecute's documented success range
		return nil
	}
	return Error(r)
}
