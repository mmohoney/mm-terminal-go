package term

const (
	KeyEv = iota + 1
	MouseEv
	ResizeEv
	FocusEv
)

const (
	VKBack  = 8
	VKTab   = 9
	VKEnter = 13
	VKEsc   = 27
	VKPgUp  = 33
	VKPgDn  = 34
	VKEnd   = 35
	VKHome  = 36
	VKLeft  = 37
	VKUp    = 38
	VKRight = 39
	VKDown  = 40
	VKDel   = 46
	VKF1    = 112
)

type Event struct {
	Kind   int
	Rune   rune
	VK     int
	Ctrl   bool
	Alt    bool
	Shift  bool
	X, Y   int
	Button int
	Wheel  int
	Move   bool
	Focus  bool
	Double bool
	W, H   int
}

func (e Event) IsRune() bool { return e.Kind == KeyEv && e.Rune != 0 && !e.Ctrl && !e.Alt }
