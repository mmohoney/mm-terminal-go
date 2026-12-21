package sysx

import (
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	openClip  = user32.NewProc("OpenClipboard")
	closeClip = user32.NewProc("CloseClipboard")
	emptyClip = user32.NewProc("EmptyClipboard")
	setClip   = user32.NewProc("SetClipboardData")
	getClip   = user32.NewProc("GetClipboardData")
	gAlloc    = kernel32.NewProc("GlobalAlloc")
	gLock     = kernel32.NewProc("GlobalLock")
	gUnlock   = kernel32.NewProc("GlobalUnlock")
)

func openClipboard() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := openClip.Call(0); r != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func CopyText(s string) bool {
	if !openClipboard() {
		return false
	}
	defer closeClip.Call()
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	h, _, _ := gAlloc.Call(0x42, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	p, _, _ := gLock.Call(h)
	if p == 0 {
		return false
	}
	copy(unsafe.Slice((*uint16)(ptr(p)), len(u)), u)
	gUnlock.Call(h)
	emptyClip.Call()
	r, _, _ := setClip.Call(13, h)
	return r != 0
}

func PasteText() string {
	if !openClipboard() {
		return ""
	}
	defer closeClip.Call()
	h, _, _ := getClip.Call(13)
	if h == 0 {
		return ""
	}
	p, _, _ := gLock.Call(h)
	if p == 0 {
		return ""
	}
	defer gUnlock.Call(h)
	var u []uint16
	for i := 0; ; i++ {
		c := *(*uint16)(unsafe.Add(ptr(p), i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func OpenURL(u string) {
	sh := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	verb, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(u)
	sh.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
}

func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

var (
	consoleWnd = kernel32.NewProc("GetConsoleWindow")
)
