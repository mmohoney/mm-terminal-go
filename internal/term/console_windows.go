package term

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	k32      = syscall.NewLazyDLL("kernel32.dll")
	getMode  = k32.NewProc("GetConsoleMode")
	setMode  = k32.NewProc("SetConsoleMode")
	readIn   = k32.NewProc("ReadConsoleInputW")
	bufInfo  = k32.NewProc("GetConsoleScreenBufferInfo")
	setOutCP = k32.NewProc("SetConsoleOutputCP")
	setTitle = k32.NewProc("SetConsoleTitleW")
)

type inputRecord struct {
	Type  uint16
	_     uint16
	Event [16]byte
}

type Console struct {
	in, out  syscall.Handle
	inMode   uint32
	outMode  uint32
	Events   chan Event
	lastBtn  uint32
	lastDown int64
}

func Open() (*Console, error) {
	in, err := syscall.GetStdHandle(syscall.STD_INPUT_HANDLE)
	if err != nil {
		return nil, err
	}
	out, err := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE)
	if err != nil {
		return nil, err
	}
	c := &Console{in: in, out: out, Events: make(chan Event, 256)}
	if r, _, e := getMode.Call(uintptr(in), uintptr(unsafe.Pointer(&c.inMode))); r == 0 {
		return nil, e
	}
	if r, _, e := getMode.Call(uintptr(out), uintptr(unsafe.Pointer(&c.outMode))); r == 0 {
		return nil, e
	}
	setMode.Call(uintptr(in), uintptr(0x8|0x10|0x80))
	setMode.Call(uintptr(out), uintptr(0x1|0x4))
	setOutCP.Call(65001)
	os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[?1004h")
	go c.pump()
	return c, nil
}

func (c *Console) Close() {
	os.Stdout.WriteString("\x1b[?1004l\x1b[0m\x1b[?25h\x1b[?1049l")
	setMode.Call(uintptr(c.in), uintptr(c.inMode))
	setMode.Call(uintptr(c.out), uintptr(c.outMode))
}

func (c *Console) SetTitle(t string) {
	p, _ := syscall.UTF16PtrFromString(t)
	setTitle.Call(uintptr(unsafe.Pointer(p)))
}

func (c *Console) Size() (int, int) {
	var info [11]uint16
	r, _, _ := bufInfo.Call(uintptr(c.out), uintptr(unsafe.Pointer(&info[0])))
	if r == 0 {
		return 80, 24
	}
	left, top, right, bottom := int16(info[5]), int16(info[6]), int16(info[7]), int16(info[8])
	return int(right-left) + 1, int(bottom-top) + 1
}

func (c *Console) Write(s string) { os.Stdout.WriteString(s) }

func (c *Console) pump() {
	var rec [32]inputRecord
	var n uint32
	var high rune
	for {
		r, _, _ := readIn.Call(uintptr(c.in), uintptr(unsafe.Pointer(&rec[0])), 32, uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			close(c.Events)
			return
		}
		for i := uint32(0); i < n; i++ {
			e := rec[i]
			switch e.Type {
			case 1:
				if ev, ok := keyEvent(e.Event[:], &high); ok {
					c.Events <- ev
				}
			case 2:
				if ev, ok := c.mouseEvent(e.Event[:]); ok {
					c.Events <- ev
				}
			case 0x10:
				c.Events <- Event{Kind: FocusEv, Focus: e.Event[0] != 0}
			case 4:
				w, h := c.Size()
				c.Events <- Event{Kind: ResizeEv, W: w, H: h}
			}
		}
	}
}

func u16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func u32(b []byte) uint32 { return uint32(u16(b)) | uint32(u16(b[2:]))<<16 }

func keyEvent(b []byte, high *rune) (Event, bool) {
	if u32(b) == 0 {
		return Event{}, false
	}
	vk := int(u16(b[6:]))
	ch := rune(u16(b[10:]))
	st := u32(b[12:])
	ev := Event{Kind: KeyEv, VK: vk, Alt: st&0x3 != 0, Ctrl: st&0xC != 0, Shift: st&0x10 != 0}
	switch vk {
	case VKBack, VKTab, VKEnter, VKEsc, VKPgUp, VKPgDn, VKEnd, VKHome, VKLeft, VKUp, VKRight, VKDown, VKDel:
		return ev, true
	}
	if vk >= VKF1 && vk <= VKF1+11 {
		return ev, true
	}
	if ch >= 0xD800 && ch < 0xDC00 {
		*high = ch
		return Event{}, false
	}
	if ch >= 0xDC00 && ch < 0xE000 && *high != 0 {
		ch = 0x10000 + (*high-0xD800)<<10 + (ch - 0xDC00)
		*high = 0
	}
	if ch >= 1 && ch <= 26 && ev.Ctrl {
		ev.Rune = 'a' + ch - 1
		return ev, true
	}
	if ch >= 32 {
		ev.Rune = ch
		if ev.Ctrl && ev.Alt {
			ev.Ctrl, ev.Alt = false, false
		}
		return ev, true
	}
	if ev.Ctrl && vk >= 'A' && vk <= 'Z' {
		ev.Rune = rune(vk) + 32
		return ev, true
	}
	return Event{}, false
}

func (c *Console) mouseEvent(b []byte) (Event, bool) {
	x, y := int(int16(u16(b))), int(int16(u16(b[2:])))
	btn := u32(b[4:])
	flags := u32(b[12:])
	ev := Event{Kind: MouseEv, X: x, Y: y, Ctrl: u32(b[8:])&0xC != 0, Shift: u32(b[8:])&0x10 != 0}
	switch {
	case flags&4 != 0:
		if int32(btn) > 0 {
			ev.Wheel = 1
		} else {
			ev.Wheel = -1
		}
		return ev, true
	case flags&1 != 0:
		ev.Move = true
		ev.Button = int(btn & 7)
		return ev, true
	}
	if flags&2 != 0 {
		ev.Double = true
	}
	pressed := btn &^ c.lastBtn
	released := c.lastBtn &^ btn
	c.lastBtn = btn
	switch {
	case pressed&1 != 0:
		ev.Button = 1
	case pressed&2 != 0:
		ev.Button = 2
	case pressed&4 != 0:
		ev.Button = 3
	case released != 0:
		ev.Button = -1
	default:
		return Event{}, false
	}
	return ev, true
}
