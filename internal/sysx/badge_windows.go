package sysx

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	ole32      = syscall.NewLazyDLL("ole32.dll")
	gdi32      = syscall.NewLazyDLL("gdi32.dll")
	coInit     = ole32.NewProc("CoInitializeEx")
	coCreate   = ole32.NewProc("CoCreateInstance")
	rootOwner  = user32.NewProc("GetAncestor")
	makeIcon   = user32.NewProc("CreateIconIndirect")
	killIcon   = user32.NewProc("DestroyIcon")
	dibSection = gdi32.NewProc("CreateDIBSection")
	monoBitmap = gdi32.NewProc("CreateBitmap")
	killObject = gdi32.NewProc("DeleteObject")
	fgWindow   = user32.NewProc("GetForegroundWindow")
	getDC      = user32.NewProc("GetDC")
	releaseDC  = user32.NewProc("ReleaseDC")
)

var badgeCh = make(chan int, 1)
var badgeOn bool

type guid struct {
	a uint32
	b uint16
	c uint16
	d [8]byte
}

var (
	clsidList = guid{0x56FDF344, 0xFD6D, 0x11d0, [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90}}
	iidList3  = guid{0xea1afb91, 0x9e28, 0x4b86, [8]byte{0x90, 0xe9, 0x9e, 0x9f, 0x8a, 0x5e, 0xef, 0xaf}}
)

var glyphs = map[rune][5]uint8{
	'0': {7, 5, 5, 5, 7},
	'1': {2, 6, 2, 2, 7},
	'2': {7, 1, 7, 4, 7},
	'3': {7, 1, 7, 1, 7},
	'4': {5, 5, 7, 1, 1},
	'5': {7, 4, 7, 1, 7},
	'6': {7, 4, 7, 5, 7},
	'7': {7, 1, 1, 1, 1},
	'8': {7, 5, 7, 5, 7},
	'9': {7, 5, 7, 1, 7},
}

func Badge(n int) {
	if !badgeOn {
		badgeOn = true
		go badgeLoop()
	}
	select {
	case <-badgeCh:
	default:
	}
	badgeCh <- n
}

func badgeWindow() uintptr {
	h, _, _ := consoleWnd.Call()
	if h == 0 {
		return 0
	}
	if o, _, _ := rootOwner.Call(h, 3); o != 0 {
		return o
	}
	return h
}

func Focused() bool {
	h := badgeWindow()
	if h == 0 {
		return true
	}
	fg, _, _ := fgWindow.Call()
	return fg == h
}

func badgeLoop() {
	runtime.LockOSThread()
	coInit.Call(0, 2)
	var list uintptr
	for n := range badgeCh {
		wnd := badgeWindow()
		if wnd == 0 {
			continue
		}
		if list == 0 {
			r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsidList)), 0, 1, uintptr(unsafe.Pointer(&iidList3)), uintptr(unsafe.Pointer(&list)))
			if r != 0 {
				list = 0
				continue
			}
			vt := *vtable(list)
			syscall.SyscallN(vt[3], list)
		}
		vt := *vtable(list)
		if n <= 0 {
			syscall.SyscallN(vt[18], list, wnd, 0, 0)
			continue
		}
		icon := badgeIcon(n)
		if icon == 0 {
			continue
		}
		desc, _ := syscall.UTF16PtrFromString("unread")
		syscall.SyscallN(vt[18], list, wnd, icon, uintptr(unsafe.Pointer(desc)))
		killIcon.Call(icon)
	}
}

func badgeIcon(n int) uintptr {
	const size = 32
	n = min(n, 99)
	text := []rune(itoa(n))
	type bmi struct {
		size              uint32
		w, h              int32
		planes, bits      uint16
		comp, img, xp, yp uint32
		used, important   uint32
	}
	hdr := bmi{size: uint32(unsafe.Sizeof(bmi{})), w: size, h: -size, planes: 1, bits: 32}
	dc, _, _ := getDC.Call(0)
	var bits unsafe.Pointer
	color, _, _ := dibSection.Call(dc, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	releaseDC.Call(0, dc)
	if color == 0 || bits == nil {
		return 0
	}
	mask, _, _ := monoBitmap.Call(size, size, 1, 1, 0)
	px := unsafe.Slice((*uint32)(bits), size*size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)-15.5, float64(y)-15.5
			if dx*dx+dy*dy <= 15.5*15.5 {
				px[y*size+x] = 0xFFD42020
			} else {
				px[y*size+x] = 0
			}
		}
	}
	scale := 4
	if len(text) > 1 {
		scale = 3
	}
	tw := len(text)*3*scale + (len(text)-1)*scale
	ox, oy := (size-tw)/2, (size-5*scale)/2
	for i, r := range text {
		g := glyphs[r]
		for row := 0; row < 5; row++ {
			for col := 0; col < 3; col++ {
				if g[row]>>(2-col)&1 == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						px[(oy+row*scale+sy)*size+ox+i*4*scale+col*scale+sx] = 0xFFFFFFFF
					}
				}
			}
		}
	}
	info := struct {
		icon        uint32
		xh, yh      uint32
		mask, color uintptr
	}{icon: 1, mask: mask, color: color}
	h, _, _ := makeIcon.Call(uintptr(unsafe.Pointer(&info)))
	killObject.Call(color)
	killObject.Call(mask)
	return h
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func vtable(obj uintptr) *[32]uintptr {
	return (*[32]uintptr)(ptr(*(*uintptr)(ptr(obj))))
}
