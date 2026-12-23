package app

import (
	"strings"

	"tc/internal/cells"
	"tc/internal/term"
)

type pickItem struct {
	label, detail string
	fn            func()
}

type picker struct {
	title  string
	source func(q string) []pickItem
	typed  bool
	q      []rune
	items  []pickItem
	idx    int
}

func (a *App) showPicker(p *picker) {
	if a.prompt != nil {
		return
	}
	p.items = p.source(string(p.q))
	p.idx = min(p.idx, max(0, len(p.items)-1))
	a.pick = p
	a.over = nil
	a.selPost = nil
	a.dirty = true
}

func listPicker(title string, items []pickItem) *picker {
	return &picker{title: title, source: func(string) []pickItem { return items }}
}

func (a *App) pickKey(ev term.Event) {
	p := a.pick
	move := func(d int) {
		if len(p.items) > 0 {
			p.idx = max(0, min(len(p.items)-1, p.idx+d))
		}
	}
	switch {
	case ev.VK == term.VKEsc:
		a.pick = nil
	case ev.VK == term.VKEnter:
		if p.idx >= 0 && p.idx < len(p.items) {
			it := p.items[p.idx]
			a.pick = nil
			if it.fn != nil {
				it.fn()
			}
		}
	case ev.VK == term.VKUp || ev.Ctrl && ev.Rune == 'p':
		move(-1)
	case ev.VK == term.VKDown || ev.Ctrl && ev.Rune == 'n':
		move(1)
	case ev.VK == term.VKPgUp:
		move(-10)
	case ev.VK == term.VKPgDn:
		move(10)
	case ev.VK == term.VKHome:
		p.idx = 0
	case ev.VK == term.VKEnd:
		move(len(p.items))
	case ev.VK == term.VKBack:
		if p.typed && len(p.q) > 0 {
			p.q = p.q[:len(p.q)-1]
			p.items, p.idx = p.source(string(p.q)), 0
		}
	case ev.IsRune() && p.typed:
		p.q = append(p.q, ev.Rune)
		p.items, p.idx = p.source(string(p.q)), 0
	}
	a.dirty = true
}

func (a *App) pickLines(w int) []mline {
	p := a.pick
	t := a.theme
	var out []mline
	head := " " + cells.Clean(p.title)
	out = append(out, mline{sgr(cells.Fit(head, w, true), t.HeaderBG+";1"), w, nil, head})
	if p.typed {
		q := " > " + cells.Clean(string(p.q)) + "_"
		out = append(out, mline{sgr(cells.Fit(q, w, true), "1;"+t.Accent), w, nil, q})
	}
	rows := max(1, a.H-a.inputHeight()-2-len(out))
	start := max(0, min(p.idx-rows/2, len(p.items)-rows))
	if len(p.items) == 0 {
		s := " Nothing found."
		out = append(out, mline{sgr(s, t.Dim), cells.Width(s), nil, s})
	}
	for i := start; i < len(p.items) && i < start+rows; i++ {
		it := p.items[i]
		s := " " + cells.Clean(strings.ReplaceAll(it.label, "\n", " "))
		if it.detail != "" {
			s += "  " + cells.Clean(strings.ReplaceAll(it.detail, "\n", " "))
		}
		s = cells.Fit(s, w, true)
		code := ""
		if i == p.idx {
			code = t.SelBG + ";1"
		}
		out = append(out, mline{sgr(s, code), w, nil, s})
	}
	return out
}
