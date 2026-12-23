package app

import (
	"sort"
	"strings"
	"tc/internal/cells"
	"tc/internal/sysx"
	"unicode"

	"tc/internal/emoji"
)

type comp struct {
	start, end int
	cands      []string
	idx        int
	text       string
}

var commandNames = []string{"/attach", "/detach", "/discard", "/dm", "/fav", "/help", "/join", "/leave", "/logout", "/members", "/mentions", "/mute", "/pins", "/quit", "/recover", "/retry", "/saved", "/search", "/set", "/team", "/theme", "/topic", "/typing"}

func (a *App) applyComp() {
	c := a.comp
	cand := c.cands[c.idx]
	rs := []rune(cand)
	out := append(append(append([]rune{}, a.input[:c.start]...), rs...), a.input[c.end:]...)
	a.input = out
	c.end = c.start + len(rs)
	a.pos = c.end
	c.text = string(a.input)
}

func (a *App) complete(dir int) {
	if a.prompt != nil {
		return
	}
	if c := a.comp; c != nil && c.text == string(a.input) && len(c.cands) > 0 {
		c.idx = (c.idx + dir + len(c.cands)) % len(c.cands)
		a.applyComp()
		return
	}
	start := a.pos
	for start > 0 && !unicode.IsSpace(a.input[start-1]) {
		start--
	}
	word := string(a.input[start:a.pos])
	if word == "" {
		return
	}
	var cands []string
	lw := strings.ToLower(word)
	switch word[0] {
	case '@':
		pre := lw[1:]
		seen := map[string]bool{}
		for _, n := range append(sortedNames(a.Names), "all", "channel", "here") {
			if strings.HasPrefix(strings.ToLower(n), pre) && !seen[n] {
				seen[n] = true
				cands = append(cands, "@"+n)
			}
		}
	case '~':
		for _, ch := range a.Chans {
			if (ch.Type == "O" || ch.Type == "P") && strings.HasPrefix(strings.ToLower(ch.Name), lw[1:]) {
				cands = append(cands, "~"+ch.Name)
			}
		}
		sort.Strings(cands)
	case ':':
		if len(word) >= 3 {
			for _, it := range emoji.Search(word[1:]) {
				cands = append(cands, ":"+it.Name+":")
				if len(cands) >= 30 {
					break
				}
			}
		}
	case '/':
		if start == 0 {
			for _, n := range commandNames {
				if strings.HasPrefix(n, lw) {
					cands = append(cands, n)
				}
			}
		}
	}
	a.comp = &comp{start: start, end: a.pos, cands: cands}
	if len(cands) == 0 {
		if word[0] == '@' && len(word) > 1 && a.Cur != nil && a.Cl != nil {
			a.remoteUsers(word, a.comp)
			return
		}
		a.setFlash("Nothing to complete", 2)
		return
	}
	if dir < 0 {
		a.comp.idx = len(cands) - 1
	}
	a.applyComp()
}

func (a *App) remoteUsers(word string, c *comp) {
	cl, team, ch := a.Cl, a.Team.ID, a.Cur.ID
	want := string(a.input)
	go func() {
		us, err := cl.Autocomplete(team, ch, word[1:])
		a.post(func() {
			if err != nil || string(a.input) != want || a.comp != c {
				return
			}
			for _, u := range us {
				c.cands = append(c.cands, "@"+u.Username)
			}
			if len(c.cands) == 0 {
				a.setFlash("Nothing to complete", 2)
				return
			}
			a.applyComp()
			a.dirty = true
		})
	}()
}

func (a *App) compStatus() string {
	c := a.comp
	if c == nil || c.text != string(a.input) || len(c.cands) == 0 {
		return ""
	}
	var parts []string
	for i, s := range c.cands {
		if i == c.idx {
			s = "[" + s + "]"
		}
		parts = append(parts, s)
	}
	return "Tab: " + strings.Join(parts, " ")
}

func isSpace(r rune) bool { return unicode.IsSpace(r) }

func (a *App) wordLeft(p int) int {
	for p > 0 && isSpace(a.input[p-1]) {
		p--
	}
	for p > 0 && !isSpace(a.input[p-1]) {
		p--
	}
	return p
}

func (a *App) wordRight(p int) int {
	for p < len(a.input) && isSpace(a.input[p]) {
		p++
	}
	for p < len(a.input) && !isSpace(a.input[p]) {
		p++
	}
	return p
}

func (a *App) deleteRange(from, to int) {
	if from >= to {
		return
	}
	a.input = append(a.input[:from], a.input[to:]...)
	a.pos = from
	a.histIx = -1
}

func (a *App) lineBounds(p int) (int, int) {
	s := p
	for s > 0 && a.input[s-1] != '\n' {
		s--
	}
	e := p
	for e < len(a.input) && a.input[e] != '\n' {
		e++
	}
	return s, e
}

func (a *App) moveVert(d int) bool {
	s, e := a.lineBounds(a.pos)
	col := a.pos - s
	if d < 0 {
		if s == 0 {
			return false
		}
		ps, pe := a.lineBounds(s - 1)
		a.pos = ps + min(col, pe-ps)
		return true
	}
	if e >= len(a.input) {
		return false
	}
	ns, ne := a.lineBounds(e + 1)
	a.pos = ns + min(col, ne-ns)
	return true
}

func (a *App) commandMode() bool {
	return len(a.input) > 0 && a.input[0] == '/' && !strings.ContainsRune(string(a.input), '\n')
}

func (a *App) pushHistory(c string) {
	if n := len(a.hist); n == 0 || a.hist[n-1] != c {
		a.hist = append(a.hist, c)
	}
	a.histIx = -1
}

func (a *App) histMove(d int) {
	if len(a.hist) == 0 {
		return
	}
	if a.histIx == -1 {
		if d > 0 {
			return
		}
		a.histDraft = string(a.input)
		a.histIx = len(a.hist)
	}
	a.histIx += d
	switch {
	case a.histIx < 0:
		a.histIx = 0
	case a.histIx >= len(a.hist):
		a.histIx = -1
		a.input = []rune(a.histDraft)
		a.pos = len(a.input)
		return
	}
	a.input = []rune(a.hist[a.histIx])
	a.pos = len(a.input)
}

type inputSel struct {
	on   bool
	a, b int
	text string
}

func (a *App) selBounds() (int, int, bool) {
	s := a.isel
	if !s.on || s.text != string(a.input) {
		return 0, 0, false
	}
	lo, hi := max(0, min(s.a, s.b)), min(len(a.input), max(s.a, s.b))
	return lo, hi, lo < hi
}

func (a *App) inputSelText() string {
	if lo, hi, ok := a.selBounds(); ok {
		return string(a.input[lo:hi])
	}
	return ""
}

func (a *App) delSel() bool {
	lo, hi, ok := a.selBounds()
	a.isel.on = false
	if !ok {
		return false
	}
	a.input = append(append([]rune{}, a.input[:lo]...), a.input[hi:]...)
	a.pos = lo
	return true
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\''
}

func (a *App) wordBounds(p int) (int, int) {
	n := len(a.input)
	if n == 0 {
		return 0, 0
	}
	p = min(max(p, 0), n-1)
	class := func(r rune) int {
		switch {
		case isWordRune(r):
			return 1
		case unicode.IsSpace(r):
			return 0
		}
		return 2
	}
	c := class(a.input[p])
	lo, hi := p, p+1
	for lo > 0 && class(a.input[lo-1]) == c {
		lo--
	}
	for hi < n && class(a.input[hi]) == c {
		hi++
	}
	return lo, hi
}

func runeAtCol(s string, col int) int {
	w, i := 0, 0
	for _, r := range s {
		c := cells.Rune(r)
		if col < w+c {
			return i
		}
		w += c
		i++
	}
	return i
}

func (a *App) posAt(line, col int) int {
	w := max(1, a.W-2)
	text := string(a.input)
	if a.prompt != nil && a.prompt.secret {
		text = strings.Repeat("*", len(a.input))
	}
	off, li := 0, 0
	for _, para := range strings.Split(text, "\n") {
		s := para
		for {
			head, rest := cells.Split(s, w)
			if li == line {
				return min(len(a.input), off+runeAtCol(head, max(0, col)))
			}
			off += len([]rune(head))
			li++
			if rest == "" {
				break
			}
			s = rest
		}
		off++
	}
	return len(a.input)
}

func (a *App) clickInput(x, y int, double bool) {
	ih := a.inputHeight()
	row := y - (a.H - ih)
	a.sel.on = false
	a.isel.on = false
	if a.prompt != nil {
		text := string(a.input)
		if a.prompt.secret {
			text = strings.Repeat("*", len(a.input))
		}
		a.pos = min(len(a.input), runeAtCol(text, x-cells.Width(a.prompt.label)))
		return
	}
	crow, _ := a.cursorPos(a.inputLines())
	first := max(0, crow-ih+1)
	a.pos = a.posAt(first+row, x-2)
	if double && len(a.input) > 0 {
		at := a.posAt(first+row, x-2)
		if at >= len(a.input) {
			at = len(a.input) - 1
		}
		lo, hi := a.wordBounds(at)
		a.isel = inputSel{on: true, a: lo, b: hi, text: string(a.input)}
		a.pos = hi
	}
}

func (a *App) cutSel() {
	if s := a.inputSelText(); s != "" {
		sysx.CopyText(s)
		a.delSel()
	}
}
