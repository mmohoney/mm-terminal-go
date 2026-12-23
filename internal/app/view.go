package app

import (
	"fmt"
	"strings"
	"time"

	"tc/internal/api"
	"tc/internal/cells"
)

type mline struct {
	s     string
	w     int
	post  *api.Post
	plain string
}

func (a *App) sideWidth() int {
	if a.W < 50 || (a.thr != nil && a.W < 100) {
		return 0
	}
	return min(a.set.SideMax, max(18, a.W/4))
}

func (a *App) inputLines() []string {
	l, _ := a.inputLayout()
	return l
}

func (a *App) inputLayout() ([]string, []int) {
	w := max(1, a.W-2)
	text := string(a.input)
	if a.prompt != nil && a.prompt.secret {
		text = strings.Repeat("*", len(a.input))
	}
	var out []string
	var starts []int
	off := 0
	for _, para := range strings.Split(text, "\n") {
		for {
			head, rest := cells.Split(para, w)
			out = append(out, head)
			starts = append(starts, off)
			off += len([]rune(head))
			if rest == "" {
				break
			}
			para = rest
		}
		off++
	}
	return out, starts
}

func (a *App) inputHeight() int {
	if a.prompt != nil {
		return 1
	}
	return min(5, max(1, len(a.inputLines())), max(1, a.H-4))
}

func (a *App) cursorPos(lines []string) (int, int) {
	text := a.input
	if a.prompt != nil && a.prompt.secret {
		text = []rune(strings.Repeat("*", len(a.input)))
	}
	before := string(text[:min(a.pos, len(text))])
	w := max(1, a.W-2)
	row, col := 0, 0
	for _, para := range strings.Split(before, "\n")[:len(strings.Split(before, "\n"))-1] {
		for {
			_, rest := cells.Split(para, w)
			row++
			if rest == "" {
				break
			}
			para = rest
		}
	}
	last := strings.Split(before, "\n")
	cur := last[len(last)-1]
	for {
		head, rest := cells.Split(cur, w)
		if rest == "" {
			col = cells.Width(head)
			break
		}
		row++
		cur = rest
	}
	return row, col
}

func (a *App) build(ch *Chan, w int) []mline {
	if a.cache.ch == ch && a.cache.ver == ch.Ver && a.cache.w == w && a.cache.mark == ch.MarkAt {
		return a.cache.out
	}
	t := a.theme
	var out []mline
	var prev *api.Post
	var day string
	marked := ch.MarkAt == 0
	for _, p := range ch.Posts {
		if p.DeleteAt != 0 {
			continue
		}
		d := time.UnixMilli(p.CreateAt).Format("Mon Jan 2 2006")
		if d != day {
			s, cw := ruleLine(d, w, t.Rule)
			out = append(out, mline{s, cw, nil, ""})
			day = d
			prev = nil
		}
		if !marked && p.CreateAt > ch.MarkAt && p.UserID != a.Me.ID {
			s, cw := ruleLine("new messages", w, t.Mention)
			out = append(out, mline{s, cw, nil, ""})
			marked = true
			prev = nil
		}
		name := a.name(p.UserID)
		system := p.Type != "" && strings.HasPrefix(p.Type, "system_")
		if system {
			msg := cells.Clean(p.Message)
			for _, l := range cells.Wrap(msg, w-2, w-2) {
				out = append(out, mline{sgr("  "+l, t.Dim), 2 + cells.Width(l), p, "  " + l})
			}
			prev = nil
			continue
		}
		if prev == nil || prev.UserID != p.UserID || p.CreateAt-prev.CreateAt > 5*60*1000 || p.RootID != prev.RootID {
			h := sgr(name, "1;"+nameColor(name)) + " " + sgr(hhmm(p.CreateAt), t.Dim)
			hw := cells.Width(name) + 1 + 5
			if p.EditAt != 0 {
				h += sgr(" (edited)", t.Dim)
				hw += 9
			}
			if p.RootID != "" {
				h += sgr(" ↪ reply", t.Dim)
				hw += 8
			}
			out = append(out, mline{h, hw, p, name + " " + hhmm(p.CreateAt)})
		}
		body := cells.Clean(p.Body())
		if body != "" {
			for _, l := range cells.Wrap(body, w-2, w-2) {
				out = append(out, mline{"  " + a.format(l), 2 + cells.Width(l), p, "  " + l})
			}
		}
		if len(p.Metadata.Files) > 0 {
			for _, f := range p.Metadata.Files {
				l := "[file] " + cells.Clean(f.Name) + " (" + humanSize(f.Size) + ")"
				for _, sub := range cells.Wrap(l, w-2, w-2) {
					out = append(out, mline{"  " + sgr(sub, t.Dim), 2 + cells.Width(sub), p, "  " + sub})
				}
			}
		} else if n := len(p.FileIDs); n > 0 {
			l := fmt.Sprintf("[%d file(s) attached]", n)
			out = append(out, mline{"  " + sgr(l, t.Dim), 2 + cells.Width(l), p, "  " + l})
		}
		if gs := a.reactGroups(p); len(gs) > 0 {
			var plain, styled []string
			for _, g := range gs {
				txt := fmt.Sprintf(":%s: %d", cells.Line(g.name), g.n)
				if g.mine {
					plain = append(plain, "["+txt+"]")
					styled = append(styled, sgr("["+txt+"]", "1;"+t.Accent))
				} else {
					plain = append(plain, txt)
					styled = append(styled, sgr(txt, t.Dim))
				}
			}
			line := "  " + strings.Join(plain, "  ")
			out = append(out, mline{"  " + strings.Join(styled, "  "), cells.Width(line), p, line})
		}
		prev = p
	}
	a.cache.ch, a.cache.ver, a.cache.w, a.cache.mark, a.cache.out = ch, ch.Ver, w, ch.MarkAt, out
	return out
}

func (a *App) tinyView() ([]string, int, int, bool) {
	rows := make([]string, max(1, a.H))
	text := string(a.input)
	label := ""
	if a.prompt != nil {
		label = a.prompt.label
		if a.prompt.secret {
			text = strings.Repeat("*", len(a.input))
		}
	}
	last := cells.Clean(strings.ReplaceAll(label+text, "\n", " "))
	if len(rows) > 1 {
		rows[0] = cells.Fit(cells.Clean(a.flash), a.W, false)
	}
	line := last
	for cells.Width(line) > max(1, a.W-1) {
		_, line = cells.Split(line, 1)
	}
	rows[len(rows)-1] = line
	return rows, min(cells.Width(line), max(0, a.W-1)), len(rows) - 1, true
}

func (a *App) View() ([]string, int, int, bool) {
	W, H := a.W, a.H
	if H < 5 || W < 8 {
		return a.tinyView()
	}
	t := a.theme
	rows := make([]string, H)
	ih := a.inputHeight()
	bodyH := max(1, H-ih-2)
	sw := a.sideWidth()

	title := " " + cells.Line(a.Team.DisplayName)
	if b := a.otherBadge(); b != "" {
		title += " " + b
	}
	if a.Cur != nil {
		title += "  |  " + a.Cur.Display
		if a.thr != nil {
			title += "  |  thread"
		}
	}
	if n := len(a.staged); n > 0 {
		title += fmt.Sprintf("  [%d file(s) to send here]", n)
	}
	if n := len(a.failed); n > 0 {
		title += fmt.Sprintf("  [%d unsent: /recover /retry /discard]", n)
	}
	rows[0] = sgr(cells.Fit(title, W, true), t.HeaderBG)

	var msgs []mline
	mw := W - sw
	if sw > 0 {
		mw--
	}
	mw = max(1, mw)
	switch {
	case a.pick != nil:
		msgs = a.pickLines(mw)
	case a.over != nil:
		msgs = a.overLines(mw)
	case a.Cur != nil && a.prompt == nil:
		msgs = a.build(a.shown(), mw)
	}
	maxScroll := max(0, len(msgs)-bodyH)
	if a.scroll > maxScroll {
		a.scroll = maxScroll
	}
	end := len(msgs) - a.scroll
	start := max(0, end-bodyH)
	vis := msgs[start:end]
	pad := bodyH - len(vis)
	if a.over != nil || a.pick != nil {
		pad = 0
	}
	a.visStart, a.visPad, a.paneX, a.paneW = start, pad, 0, mw
	if sw > 0 {
		a.paneX = sw + 1
	}
	a.msgs = msgs

	if a.Cur != nil {
		for i := range a.side {
			if a.side[i].ch == a.Cur {
				if i < a.sideTop {
					a.sideTop = i
				}
				if i >= a.sideTop+bodyH {
					a.sideTop = i - bodyH + 1
				}
			}
		}
	}
	a.sideTop = max(0, min(a.sideTop, max(0, len(a.side)-bodyH)))

	for r := 0; r < bodyH; r++ {
		var left string
		if sw > 0 {
			left = a.sideCell(a.sideTop+r, sw) + sgr("│", t.Rule)
		}
		var right string
		if r >= pad && r-pad < len(vis) {
			right = a.paintLine(start+r-pad, vis[r-pad], mw)
		}
		rows[1+r] = left + right
	}

	status := a.flash
	if a.confirm != nil {
		status = a.confirm.text
	}
	if status == "" && a.prompt == nil {
		status = "Enter send  Ctrl+G go to  Ctrl+Up select message  Alt+E emoji  F1 help"
		typing := a.typingNames()
		switch {
		case a.confirm != nil:
			status = a.confirm.text
		case a.compStatus() != "":
			status = a.compStatus()
		case a.editID != "":
			status = "Editing: Enter saves, Esc cancels"
		case a.thr != nil:
			status = "Thread: Enter replies, Esc returns to the channel"
		case a.replyID != "":
			status = "Replying: Enter sends, Esc cancels"
		case a.selPost != nil:
			status = "Selected: r reply  t thread  + react  e edit  d delete  c copy  o links  s save file  f later  u unread  Esc done"
		case a.pick != nil:
			status = "Up/Down choose  Enter select  Esc closes"
		case a.over != nil:
			status = "Esc closes"
		case typing != "":
			status = typing
		case len(a.staged) > 0:
			status = a.stagedLine()
		case a.Cur != nil && a.Cur.Window:
			status = "Viewing earlier messages: Ctrl+End returns to the latest"
		}
		if typing != "" && a.confirm == nil && a.pick == nil && a.over == nil && status != typing {
			status = typing + "  " + status
		}
	}
	if a.scroll > 0 {
		status += fmt.Sprintf("  (scrolled up %d)", a.scroll)
		if a.Cur != nil && a.Cur.Unread > 0 {
			status += fmt.Sprintf("  %d new below, PgDn to read", a.Cur.Unread)
		}
	}
	if a.offline {
		status += "  [reconnecting]"
	}
	if !a.hasFocus() {
		status += "  [window not focused]"
	}
	rows[1+bodyH] = sgr(cells.Fit(" "+status, W, true), t.Dim)

	var cx, cy int
	if a.prompt != nil {
		text := string(a.input)
		if a.prompt.secret {
			text = strings.Repeat("*", len(a.input))
		}
		line := a.prompt.label + text
		rows[H-1] = cells.Fit(line, W, false)
		cx = min(W-1, cells.Width(a.prompt.label)+cells.Width(text[:min(len(text), a.pos)]))
		cy = H - 1
		for i := 1; i < H-1; i++ {
			if rows[i] == "" {
				rows[i] = ""
			}
		}
		return rows, cx, cy, true
	}
	lines, starts := a.inputLayout()
	lo, hi, hasSel := a.selBounds()
	crow, ccol := a.cursorPos(lines)
	first := max(0, crow-ih+1)
	for i := 0; i < ih; i++ {
		idx := first + i
		pre := sgr("> ", t.Accent)
		if idx > 0 {
			pre = "  "
		}
		s := ""
		if idx < len(lines) {
			s = lines[idx]
			if hasSel {
				rs := []rune(s)
				from, to := max(lo, starts[idx])-starts[idx], min(hi, starts[idx]+len(rs))-starts[idx]
				if from < to {
					s = string(rs[:from]) + sgr(string(rs[from:to]), "7") + string(rs[to:])
				}
			}
		}
		rows[H-ih+i] = pre + s
	}
	return rows, 2 + ccol, H - ih + (crow - first), true
}

func (a *App) sideCell(i, w int) string {
	if i < 0 || i >= len(a.side) {
		return strings.Repeat(" ", w)
	}
	t := a.theme
	r := a.side[i]
	if r.head {
		return sgr(cells.Fit(" "+cells.Line(r.text), w, true), t.Dim)
	}
	ch := r.ch
	prefix := "  "
	switch ch.Type {
	case "O":
		prefix = "# "
	case "P":
		prefix = "+ "
	case "D":
		prefix = "@ "
	case "G":
		prefix = "& "
	}
	badge := ""
	bw := 0
	if ch.Mentions > 0 {
		badge = fmt.Sprintf(" !%d", ch.Mentions)
		bw = len(badge)
	} else if ch.Unread > 0 {
		badge = fmt.Sprintf(" %d", ch.Unread)
		bw = len(badge)
	}
	if _, ok := a.drafts[ch.ID]; ok && ch != a.Cur {
		prefix = prefix[:1] + "*"
	}
	label := cells.Fit(" "+prefix+ch.Display, w-bw, true)
	code := ""
	switch {
	case ch == a.Cur:
		code = t.SelBG + ";1"
	case ch.Muted:
		code = t.Dim
	case ch.Unread > 0 || ch.Mentions > 0:
		code = "1"
	}
	s := sgr(label, code)
	if badge != "" {
		bc := t.Accent
		if ch.Mentions > 0 {
			bc = "1;" + t.Mention
		}
		if ch == a.Cur {
			bc += ";" + t.SelBG
		}
		s += sgr(badge, bc)
	}
	return s
}

func (a *App) draw() {
	if !a.dirty {
		return
	}
	a.dirty = false
	a.refreshTitle()
	rows, cx, cy, cur := a.View()
	a.con.Write(a.frame.Diff(rows, a.W, a.H, cx, cy, cur))
}

func (a *App) overLines(w int) []mline {
	t := a.theme
	var out []mline
	for _, l := range a.over {
		switch {
		case strings.HasPrefix(l, "\x01"):
			text := " " + l[1:]
			out = append(out, mline{sgr(cells.Fit(text, w, true), t.HeaderBG+";1"), w, nil, text})
		case strings.HasPrefix(l, "\x02"):
			key, desc, _ := strings.Cut(l[1:], "\x03")
			const kw = 24
			lines := cells.Wrap(desc, max(1, w-4-kw), max(1, w-4-kw))
			for i, sub := range lines {
				k := strings.Repeat(" ", kw)
				pk := k
				if i == 0 {
					pk = cells.Fit(key, kw-1, true) + " "
					k = sgr(pk, "1;"+t.Accent)
				}
				out = append(out, mline{"    " + k + sub, 4 + kw + cells.Width(sub), nil, "    " + pk + sub})
			}
		default:
			for _, sub := range cells.Wrap(cells.Clean(l), w, w) {
				out = append(out, mline{a.format(sub), cells.Width(sub), nil, sub})
			}
		}
	}
	return out
}

func sliceCells(s string, from, to int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		c := cells.Rune(r)
		if col >= from && col < to {
			b.WriteRune(r)
		}
		col += c
	}
	return b.String()
}

func (a *App) selRange() (int, int, int, int, bool) {
	if !a.sel.on {
		return 0, 0, 0, 0, false
	}
	r1, c1, r2, c2 := a.sel.ar, a.sel.ac, a.sel.fr, a.sel.fc
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, c1, r2, c2 = r2, c2, r1, c1
	}
	return r1, c1, r2, c2, !(r1 == r2 && c1 == c2)
}

func (a *App) paintLine(idx int, l mline, w int) string {
	t := a.theme
	if r1, c1, r2, c2, ok := a.selRange(); ok && idx >= r1 && idx <= r2 {
		from, to := 0, 1<<20
		if idx == r1 {
			from = c1
		}
		if idx == r2 {
			to = c2
		}
		n := cells.Width(l.plain)
		to = min(to, max(n, from))
		return sliceCells(l.plain, 0, from) + sgr(sliceCells(l.plain, from, to)+" ", "7") + sliceCells(l.plain, to, 1<<20)
	}
	if a.selPost != nil && l.post == a.selPost {
		return sgr(cells.Fit(l.plain, w, true), t.SelBG)
	}
	return l.s
}
