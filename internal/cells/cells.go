package cells

import (
	"strings"
	"unicode/utf8"
)

func Rune(v rune) int {
	r := int(v)
	if r < 0x20 || (r >= 0x7F && r < 0xA0) {
		return 0
	}
	if (r >= 0x300 && r <= 0x36F) || (r >= 0x200B && r <= 0x200F) || (r >= 0xFE00 && r <= 0xFE0E) || (r >= 0x1F3FB && r <= 0x1F3FF) {
		return 0
	}
	if r == 0xFE0F {
		return 1
	}
	if (r >= 0x1F680 && r <= 0x1F6FF) || (r >= 0x1F7E0 && r <= 0x1F7EB) || (r >= 0x1FA70 && r <= 0x1FAFF) {
		return 2
	}
	switch r {
	case 0x231A, 0x231B, 0x23E9, 0x23EA, 0x23EB, 0x23EC, 0x23F0, 0x23F3, 0x25FD, 0x25FE, 0x2614, 0x2615, 0x267F, 0x2693, 0x26A1, 0x26AA, 0x26AB, 0x26BD, 0x26BE, 0x26C4, 0x26C5, 0x26D4, 0x26EA, 0x26F2, 0x26F3, 0x26F5, 0x26FA, 0x26FD, 0x2705, 0x270A, 0x270B, 0x2728, 0x274C, 0x274E, 0x2753, 0x2754, 0x2755, 0x2757, 0x2795, 0x2796, 0x2797, 0x27B0, 0x27BF, 0x2B1B, 0x2B1C, 0x2B50, 0x2B55:
		return 2
	}
	if (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xA4CF) || (r >= 0xAC00 && r <= 0xD7A3) || (r >= 0xF900 && r <= 0xFAFF) || (r >= 0xFE30 && r <= 0xFE6F) || (r >= 0xFF00 && r <= 0xFF60) || (r >= 0xFFE0 && r <= 0xFFE6) || (r >= 0x1F300 && r <= 0x1F64F) || (r >= 0x1F900 && r <= 0x1F9FF) || (r >= 0x20000 && r <= 0x3FFFD) {
		return 2
	}
	return 1
}

func Width(s string) int {
	n := 0
	for _, r := range s {
		n += Rune(r)
	}
	return n
}

func Split(s string, w int) (string, string) {
	n, i := 0, 0
	for i < len(s) {
		r, sz := utf8.DecodeRuneInString(s[i:])
		c := Rune(r)
		if n+c > w && i > 0 {
			break
		}
		n += c
		i += sz
	}
	return s[:i], s[i:]
}

func Fit(s string, w int, pad bool) string {
	if w <= 0 {
		return ""
	}
	c := Width(s)
	if c <= w {
		if pad {
			return s + strings.Repeat(" ", w-c)
		}
		return s
	}
	if w == 1 {
		return "…"
	}
	head, _ := Split(s, w-1)
	r := head + "…"
	if pad {
		if d := w - Width(r); d > 0 {
			r += strings.Repeat(" ", d)
		}
	}
	return r
}

func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7F && r < 0xA0) {
			return -1
		}
		return r
	}, s)
}

func Line(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return ' '
		}
		if r < 0x20 || (r >= 0x7F && r < 0xA0) {
			return -1
		}
		return r
	}, s)
}

func Wrap(text string, first, rest int) []string {
	var out []string
	width := max(1, first)
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line, lw := "", 0
		for _, word := range strings.Split(para, " ") {
			ww := Width(word)
			if lw > 0 && lw+1+ww <= width {
				line += " " + word
				lw += 1 + ww
				continue
			}
			if lw > 0 {
				out = append(out, line)
				line, lw = "", 0
				width = max(1, rest)
			}
			for ww > width {
				var head string
				head, word = Split(word, width)
				out = append(out, head)
				width = max(1, rest)
				ww = Width(word)
			}
			line, lw = word, ww
		}
		out = append(out, line)
		width = max(1, rest)
	}
	return out
}
