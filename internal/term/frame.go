package term

import (
	"fmt"
	"strings"
)

type Frame struct {
	prev []string
	W, H int
}

func (f *Frame) Reset() { f.prev = nil }

func (f *Frame) Diff(rows []string, w, h int, cx, cy int, showCursor bool) string {
	if w != f.W || h != f.H || len(f.prev) != len(rows) {
		f.prev = make([]string, len(rows))
		f.W, f.H = w, h
	}
	var b strings.Builder
	b.WriteString("\x1b[?25l")
	for i, r := range rows {
		if r == f.prev[i] {
			continue
		}
		f.prev[i] = r
		fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[0m\x1b[K", i+1, r)
	}
	if showCursor {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", cy+1, cx+1)
	}
	return b.String()
}
