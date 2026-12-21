package term

import "testing"

func keyRec(down uint32, vk uint16, ch uint16, state uint32) []byte {
	b := make([]byte, 16)
	b[0] = byte(down)
	b[6], b[7] = byte(vk), byte(vk>>8)
	b[10], b[11] = byte(ch), byte(ch>>8)
	b[12], b[13] = byte(state), byte(state>>8)
	return b
}

func TestKeyDecode(t *testing.T) {
	var high rune
	if ev, ok := keyEvent(keyRec(1, 'A', 'a', 0), &high); !ok || ev.Rune != 'a' || ev.Ctrl {
		t.Errorf("plain letter: %+v %v", ev, ok)
	}
	if ev, ok := keyEvent(keyRec(1, 'C', 3, 0x8), &high); !ok || ev.Rune != 'c' || !ev.Ctrl {
		t.Errorf("ctrl c: %+v %v", ev, ok)
	}
	if ev, ok := keyEvent(keyRec(1, VKEnter, 13, 0x10), &high); !ok || ev.VK != VKEnter || !ev.Shift {
		t.Errorf("shift enter: %+v %v", ev, ok)
	}
	if ev, ok := keyEvent(keyRec(1, VKUp, 0, 0x8), &high); !ok || ev.VK != VKUp || !ev.Ctrl {
		t.Errorf("ctrl up: %+v %v", ev, ok)
	}
	if _, ok := keyEvent(keyRec(0, 'A', 'a', 0), &high); ok {
		t.Error("key up must be ignored")
	}
	if ev, ok := keyEvent(keyRec(1, 0xE7, 0xD83D, 0), &high); ok {
		t.Errorf("high surrogate alone must wait: %+v", ev)
	}
	if ev, ok := keyEvent(keyRec(1, 0xE7, 0xDE00, 0), &high); !ok || ev.Rune != 0x1F600 {
		t.Errorf("surrogate pair: %+v %v", ev, ok)
	}
	if ev, ok := keyEvent(keyRec(1, 'E', 'é', 0x1|0x8), &high); !ok || ev.Rune != 'é' || ev.Ctrl || ev.Alt {
		t.Errorf("altgr: %+v %v", ev, ok)
	}
	if ev, ok := keyEvent(keyRec(1, VKF1, 0, 0), &high); !ok || ev.VK != VKF1 {
		t.Errorf("f1: %+v %v", ev, ok)
	}
}

func mouseRec(x, y int16, btn, state, flags uint32) []byte {
	b := make([]byte, 16)
	b[0], b[1] = byte(x), byte(x>>8)
	b[2], b[3] = byte(y), byte(y>>8)
	for i := 0; i < 4; i++ {
		b[4+i] = byte(btn >> (8 * i))
		b[8+i] = byte(state >> (8 * i))
		b[12+i] = byte(flags >> (8 * i))
	}
	return b
}

func TestMouseDecode(t *testing.T) {
	c := &Console{}
	ev, ok := c.mouseEvent(mouseRec(5, 6, 1, 0, 0))
	if !ok || ev.Button != 1 || ev.X != 5 || ev.Y != 6 {
		t.Errorf("press: %+v", ev)
	}
	ev, ok = c.mouseEvent(mouseRec(7, 6, 1, 0, 1))
	if !ok || !ev.Move || ev.Button != 1 {
		t.Errorf("drag: %+v", ev)
	}
	ev, ok = c.mouseEvent(mouseRec(7, 6, 0, 0, 0))
	if !ok || ev.Button != -1 {
		t.Errorf("release: %+v", ev)
	}
	ev, ok = c.mouseEvent(mouseRec(7, 6, 2, 0, 0))
	if !ok || ev.Button != 2 {
		t.Errorf("right press: %+v", ev)
	}
	ev, ok = c.mouseEvent(mouseRec(7, 6, 0xFF880000, 0, 4))
	if !ok || ev.Wheel != -1 {
		t.Errorf("wheel down: %+v", ev)
	}
	ev, ok = c.mouseEvent(mouseRec(7, 6, 0x00780000, 0, 4))
	if !ok || ev.Wheel != 1 {
		t.Errorf("wheel up: %+v", ev)
	}
}
