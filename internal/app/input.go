package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"tc/internal/api"
	"tc/internal/cells"
	"tc/internal/store"
	"tc/internal/sysx"
	"tc/internal/term"
)

func (a *App) handle(ev term.Event) {
	a.dirty = true
	defer a.ackIfVisible()
	switch ev.Kind {
	case term.FocusEv:
		a.focusSeen, a.focusState = true, ev.Focus
	case term.ResizeEv:
		a.W, a.H = ev.W, ev.H
		a.frame.Reset()
	case term.KeyEv:
		a.key(ev)
	case term.MouseEv:
		a.mouse(ev)
	}
}

func (a *App) insert(rs []rune) {
	a.delSel()
	rs = []rune(strings.ReplaceAll(cells.Clean(string(rs)), "\t", "    "))
	a.input = append(a.input[:a.pos], append(append([]rune{}, rs...), a.input[a.pos:]...)...)
	a.pos += len(rs)
	a.histIx = -1
}

func (a *App) interrupt() {
	if time.Since(a.quitAt) < 3*time.Second {
		a.quit()
		return
	}
	a.quitAt = time.Now()
	a.setFlash("Press Ctrl+C again to quit", 3)
}

func (a *App) leaveContext() {
	p := a.backPick
	a.backPick = nil
	a.selPost = nil
	if p != nil {
		a.showPicker(p)
	}
}

func (a *App) shortcut(ev term.Event) bool {
	if a.prompt != nil {
		return false
	}
	switch {
	case ev.Ctrl && ev.Rune == 'g':
		a.openSwitcher()
	case ev.Alt && strings.EqualFold(string(ev.Rune), "a"):
		a.nextActivity()
	case ev.Alt && strings.EqualFold(string(ev.Rune), "s"):
		a.swapPrevious()
	case ev.Alt && strings.EqualFold(string(ev.Rune), "u"):
		a.jumpFirstUnread()
	case ev.Alt && strings.EqualFold(string(ev.Rune), "e"):
		a.emojiInsert()
	case ev.Ctrl && ev.VK == term.VKEnd:
		a.jumpLatest()
	default:
		return false
	}
	return true
}

func (a *App) key(ev term.Event) {
	if a.exitOnKey {
		if !a.busy() || a.graceOver {
			a.quit()
		}
		return
	}
	if ev.Ctrl && ev.Rune == 'c' {
		if !a.copySelection() {
			a.interrupt()
		}
		return
	}
	if a.pick != nil && a.prompt == nil {
		a.pickKey(ev)
		return
	}
	a.sel.on = false
	if a.prompt == nil && a.selKey(ev) {
		return
	}
	if ev.VK == term.VKF1 {
		if a.over != nil {
			a.over = nil
		} else {
			a.openOver(helpText)
		}
		return
	}
	if a.shortcut(ev) {
		return
	}
	if a.prompt == nil && ev.Ctrl && (ev.VK == term.VKUp || ev.VK == term.VKDown) {
		if a.over != nil {
			return
		}
		if ev.VK == term.VKUp {
			a.moveSel(-1)
		} else {
			a.moveSel(1)
		}
		return
	}
	if ev.Kind == term.KeyEv && !(ev.Ctrl && ev.Rune == 'c') {
		a.quitAt = time.Time{}
	}
	switch ev.VK {
	case term.VKLeft, term.VKRight, term.VKHome, term.VKEnd, term.VKUp, term.VKDown, term.VKPgUp, term.VKPgDn:
		a.isel.on = false
	}
	switch {
	case ev.VK == term.VKEnter:
		if ev.Shift && a.prompt == nil {
			a.insert([]rune{'\n'})
			return
		}
		a.submit()
	case ev.VK == term.VKTab:
		if ev.Shift {
			a.complete(-1)
		} else {
			a.complete(1)
		}
	case ev.VK == term.VKBack && a.delSel():
	case ev.VK == term.VKDel && a.delSel():
	case ev.Ctrl && ev.Rune == 'a' && a.prompt == nil:
		if len(a.input) > 0 {
			a.isel = inputSel{on: true, a: 0, b: len(a.input), text: string(a.input)}
			a.pos = len(a.input)
		}
	case ev.Ctrl && ev.Rune == 'x' && a.prompt == nil:
		a.cutSel()
	case ev.VK == term.VKBack:
		if ev.Ctrl {
			a.deleteRange(a.wordLeft(a.pos), a.pos)
		} else if a.pos > 0 {
			a.input = append(a.input[:a.pos-1], a.input[a.pos:]...)
			a.pos--
			a.histIx = -1
		}
	case ev.Ctrl && ev.Rune == 'w':
		a.deleteRange(a.wordLeft(a.pos), a.pos)
	case ev.VK == term.VKDel:
		if ev.Ctrl {
			a.deleteRange(a.pos, a.wordRight(a.pos))
		} else if a.pos < len(a.input) {
			a.input = append(a.input[:a.pos], a.input[a.pos+1:]...)
		}
	case ev.VK == term.VKLeft:
		a.isel.on = false
		if ev.Ctrl || ev.Alt {
			a.pos = a.wordLeft(a.pos)
		} else {
			a.pos = max(0, a.pos-1)
		}
	case ev.VK == term.VKRight:
		a.isel.on = false
		if ev.Ctrl || ev.Alt {
			a.pos = a.wordRight(a.pos)
		} else {
			a.pos = min(len(a.input), a.pos+1)
		}
	case ev.VK == term.VKHome:
		s, _ := a.lineBounds(a.pos)
		a.pos = s
	case ev.VK == term.VKEnd:
		_, e := a.lineBounds(a.pos)
		a.pos = e
	case ev.VK == term.VKEsc:
		switch {
		case a.prompt != nil && a.prompt.esc != nil:
			a.prompt.esc()
		case a.uploading && a.upCancel != nil:
			a.upCancel()
		case a.over != nil:
			a.over = nil
		case a.thr != nil && len(a.input) == 0 && a.editID == "":
			a.closeThread()
		case a.replyID != "" && a.thr == nil:
			a.replyID = ""
		case a.editID != "":
			a.editID = ""
			a.input, a.pos = nil, 0
		case a.prompt == nil && len(a.input) > 0:
			a.input, a.pos = nil, 0
		case a.backPick != nil && a.prompt == nil:
			a.leaveContext()
		}
	case ev.VK == term.VKUp:
		switch {
		case ev.Alt:
			a.step(-1)
		case a.prompt != nil:
		case a.histIx >= 0 || a.commandMode():
			a.histMove(-1)
		case len(a.input) > 0:
			a.moveVert(-1)
		case a.editID == "":
			a.editLast()
		}
	case ev.VK == term.VKDown:
		switch {
		case ev.Alt:
			a.step(1)
		case a.prompt != nil:
		case a.histIx >= 0:
			a.histMove(1)
		default:
			a.moveVert(1)
		}
	case ev.VK == term.VKPgUp:
		a.scrollBy(a.H / 2)
	case ev.VK == term.VKPgDn:
		a.scrollBy(-a.H / 2)
	case ev.Ctrl && ev.Rune == 'v':
		if s := strings.ReplaceAll(sysx.PasteText(), "\r\n", "\n"); s != "" {
			a.insert([]rune(s))
		}
	case ev.Ctrl && ev.Rune == 'e':
		if a.prompt == nil {
			a.externalEdit()
		}
	case ev.Ctrl && ev.Rune == 'n':
		a.step(1)
	case ev.Ctrl && ev.Rune == 'p':
		a.step(-1)
	case ev.IsRune():
		a.insert([]rune{ev.Rune})
		a.sendTyping()
	}
}

func (a *App) step(d int) {
	if len(a.Chans) == 0 || a.prompt != nil {
		return
	}
	var order []*Chan
	for _, r := range a.side {
		if r.ch != nil {
			order = append(order, r.ch)
		}
	}
	for i, ch := range order {
		if ch == a.Cur {
			a.open(order[(i+d+len(order))%len(order)])
			return
		}
	}
}

func (a *App) scrollBy(n int) {
	a.scroll = max(0, a.scroll+n)
	if a.scroll == 0 {
		a.ackIfVisible()
	}
	if ch := a.shown(); ch != nil && a.scroll >= len(a.build(ch, max(1, a.W-a.sideWidth()-1)))-a.H/2 && a.thr == nil {
		a.loadOlder(a.Cur)
	}
}

func (a *App) editLast() {
	ch := a.shown()
	if ch == nil {
		return
	}
	for i := len(ch.Posts) - 1; i >= 0; i-- {
		p := ch.Posts[i]
		if p.UserID == a.Me.ID && p.DeleteAt == 0 && !strings.HasPrefix(p.Type, "system_") {
			a.editID = p.ID
			a.input = []rune(p.Message)
			a.pos = len(a.input)
			return
		}
	}
}

func (a *App) submit() {
	text := string(a.input)
	if a.prompt != nil {
		p := a.prompt
		a.prompt = nil
		a.input, a.pos = nil, 0
		p.fn(text)
		return
	}
	if a.loggedOut.Load() {
		return
	}
	if a.uploading {
		a.setFlash("Still uploading. Esc cancels.", 3)
		return
	}
	if strings.TrimSpace(text) == "" && (len(a.staged) == 0 || a.editID != "") {
		return
	}
	if strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "//") {
		a.input, a.pos = nil, 0
		c := strings.TrimSpace(text)
		a.pushHistory(c)
		a.command(c)
		return
	}
	text = strings.TrimPrefix(text, "/")
	if a.Cur == nil {
		return
	}
	ch := a.Cur
	d := draft{text: []rune(text), pos: len([]rune(text)), edit: a.editID, reply: a.replyID, files: a.staged, key: a.composerKey()}
	a.input, a.pos = nil, 0
	a.editID, a.replyID = "", ""
	a.staged = nil
	if a.thr != nil {
		a.replyID = a.thr.root
	}
	a.dispatch(ch, d)
}

func (a *App) dispatch(ch *Chan, d draft) {
	if len(d.files) > 0 && d.edit == "" {
		a.upload(ch, d)
		return
	}
	cl := a.Cl
	text := string(d.text)
	go func() {
		var err error
		var p *api.Post
		if d.edit != "" {
			err = cl.Edit(d.edit, text)
		} else {
			p, err = cl.Send(ch.ID, text, d.reply)
		}
		a.post(func() { a.finish(ch, d, p, err, true) })
	}()
}

func (a *App) finish(ch *Chan, d draft, p *api.Post, err error, maybeSent bool) {
	if err == nil {
		if p != nil {
			a.onPosted(p)
		}
		return
	}
	var ae *api.Error
	definite := errors.As(err, &ae) || d.edit != "" || !maybeSent
	if errors.Is(err, context.Canceled) {
		a.setFlash("Cancelled", 4)
	} else {
		a.setFlash("Not sent: "+cells.Clean(err.Error()), 8)
	}
	a.restore(ch, d, !definite, err.Error())
}

func (a *App) restore(ch *Chan, d draft, uncertain bool, why string) {
	if d.key == "" {
		d.key = ch.ID
	}
	if !uncertain && a.prompt == nil {
		if d.key == a.composerKey() && a.composerEmpty() {
			a.input, a.pos, a.editID, a.staged = d.text, d.pos, d.edit, d.files
			if d.reply != "" {
				a.replyID = d.reply
			}
			return
		}
		if _, held := a.drafts[d.key]; !held && d.key != a.composerKey() {
			a.drafts[d.key] = d
			return
		}
	}
	a.failed = append(a.failed, failedSend{d: d, chID: ch.ID, why: why, uncertain: uncertain})
	if uncertain {
		a.setFlash("Not confirmed: the message may have been delivered. Check the channel, then /retry, /recover or /discard", 12)
	} else {
		a.setFlash("Kept apart from what you are typing: /recover, /retry or /discard", 10)
	}
}

func (a *App) failedHead() (failedSend, bool) {
	if len(a.failed) == 0 {
		a.setFlash("Nothing is waiting", 3)
		return failedSend{}, false
	}
	return a.failed[0], true
}

func (a *App) recoverFailed() {
	f, ok := a.failedHead()
	if !ok {
		return
	}
	ch := a.byID[f.chID]
	if ch == nil {
		a.setFlash("That conversation is no longer available", 5)
		return
	}
	if ch != a.Cur {
		a.open(ch)
	}
	if !a.composerEmpty() || a.thr != nil {
		a.setFlash("Send or clear the current message first, then /recover", 6)
		return
	}
	a.input, a.pos, a.editID, a.staged = f.d.text, f.d.pos, f.d.edit, f.d.files
	a.replyID = f.d.reply
	a.failed = a.failed[1:]
}

func (a *App) retryFailed() {
	f, ok := a.failedHead()
	if !ok {
		return
	}
	ch := a.byID[f.chID]
	if ch == nil {
		a.setFlash("That conversation is no longer available", 5)
		return
	}
	a.failed = a.failed[1:]
	a.dispatch(ch, f.d)
}

func (a *App) discardFailed() {
	if _, ok := a.failedHead(); ok {
		a.failed = a.failed[1:]
		a.setFlash("Discarded", 3)
	}
}

func (a *App) command(c string) {
	if a.loggedOut.Load() {
		return
	}
	f := strings.Fields(c)
	arg := strings.TrimSpace(strings.TrimPrefix(c, f[0]))
	switch strings.ToLower(f[0]) {
	case "/quit", "/exit", "/q":
		a.quit()
	case "/login":
		a.askPassword(true)
	case "/logout":
		a.logout()
	case "/dm":
		a.openDM(strings.TrimPrefix(arg, "@"))
	case "/team":
		a.switchTeam(arg)
	case "/help":
		a.openOver(helpText)
	case "/mentions":
		a.runSearch("@" + a.Me.Username)
	case "/search":
		if arg == "" {
			a.setFlash("Usage: /search terms", 5)
		} else {
			a.runSearch(arg)
		}
	case "/members":
		a.showMembers()
	case "/topic":
		a.topic(arg)
	case "/mute":
		a.toggleMute()
	case "/join":
		a.joinChannel(arg)
	case "/leave":
		a.leaveChannel()
	case "/set":
		a.setOption(arg)
	case "/recover":
		a.recoverFailed()
	case "/retry":
		a.retryFailed()
	case "/discard":
		a.discardFailed()
	case "/saved":
		a.runSaved()
	case "/attach":
		a.attach(arg)
	case "/detach":
		a.detach(arg)
	case "/typing":
		a.set.Typing = !strings.EqualFold(arg, "off")
		_ = store.SaveSettings(a.set)
		a.setFlash(map[bool]string{true: "Typing notices are on", false: "Typing notices are off"}[a.set.Typing], 4)
	case "/fav", "/favorite":
		a.toggleFavorite()
	case "/pins":
		a.runPins()
	case "/theme":
		a.setTheme(strings.ToLower(arg))
	default:
		a.setFlash("Unknown command: "+f[0], 5)
	}
}

func (a *App) logout() {
	if a.loggedOut.Load() {
		return
	}
	cl := a.Cl
	a.loggedOut.Store(true)
	a.loginGen++
	if cl != nil {
		cl.DisableRenew()
	}
	if a.prompt != nil {
		a.input, a.pos = nil, 0
	}
	a.prompt, a.pick, a.over, a.confirm = nil, nil, nil, nil
	if err := store.Forget(); err != nil {
		a.holdForKey("Could not remove the saved login (" + cells.Line(err.Error()) + "). Delete the session file in your app data folder yourself. Press any key to exit.")
		if cl != nil {
			go func() { _ = cl.Logout() }()
		}
		return
	}
	if cl == nil {
		a.quitWhenIdle()
		return
	}
	a.setFlash("Signing out...", 8)
	go func() {
		err := cl.Logout()
		a.post(func() {
			if err != nil {
				a.holdForKey("Signed out here, but the server did not confirm that the session ended (" + cells.Line(err.Error()) + "). Revoke it under Security in your account settings. Press any key to exit.")
				return
			}
			a.quitWhenIdle()
		})
	}()
}

func (a *App) openDM(name string) {
	if name == "" {
		a.setFlash("Usage: /dm username", 5)
		return
	}
	cl, me, gen := a.Cl, a.Me.ID, a.navGen
	go func() {
		u, err := cl.UserByName(name)
		var id string
		if err == nil {
			d, e := cl.Direct(me, u.ID)
			err = e
			if e == nil {
				id = d.ID
			}
		}
		a.post(func() {
			if err != nil {
				a.setFlash("Could not open that conversation: "+cells.Clean(err.Error()), 6)
				return
			}
			jump := func() {
				c := a.byID[id]
				if c == nil {
					return
				}
				if a.navGen == gen {
					a.open(c)
				} else {
					a.setFlash("Conversation with "+cells.Clean(name)+" is ready: /dm "+cells.Clean(name)+" to open it", 8)
				}
			}
			if a.byID[id] != nil {
				jump()
				return
			}
			a.after = append(a.after, jump)
			a.loadChannels(false)
		})
	}()
}

func (a *App) switchTeam(name string) {
	if name == "" {
		var names []string
		for _, t := range a.Teams {
			names = append(names, t.Name)
		}
		a.setFlash("Teams: "+strings.Join(names, ", "), 10)
		return
	}
	for _, t := range a.Teams {
		if strings.EqualFold(t.Name, name) || strings.EqualFold(t.DisplayName, name) {
			a.Team = t
			a.thr = nil
			a.teamGen++
			a.navGen++
			a.sessMu.Lock()
			a.Sess.Team = t.ID
			a.sessMu.Unlock()
			a.saveSess()
			a.Cur = nil
			a.byID = map[string]*Chan{}
			a.loadChannels(true)
			return
		}
	}
	a.setFlash("No such team: "+name, 5)
}
