package app

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"tc/internal/api"
	"tc/internal/cells"
	"tc/internal/store"
	"tc/internal/sysx"
	"tc/internal/term"
)

var helpText = buildHelp()

func (a *App) pasteClipboard() {
	if s := strings.ReplaceAll(sysx.PasteText(), "\r\n", "\n"); s != "" {
		a.insert([]rune(s))
	}
}

func wordCells(plain string, col int) (int, int) {
	rs := []rune(plain)
	if col >= cells.Width(plain) {
		return 0, 0
	}
	pos, w := 0, 0
	for i, r := range rs {
		c := cells.Rune(r)
		if col < w+c || i == len(rs)-1 {
			pos = i
			break
		}
		w += c
	}
	if len(rs) == 0 || !isWordRune(rs[pos]) {
		return 0, 0
	}
	lo, hi := pos, pos+1
	for lo > 0 && isWordRune(rs[lo-1]) {
		lo--
	}
	for hi < len(rs) && isWordRune(rs[hi]) {
		hi++
	}
	return cells.Width(string(rs[:lo])), cells.Width(string(rs[:hi]))
}

func (a *App) selText() string {
	r1, c1, r2, c2, ok := a.selRange()
	if !ok {
		return ""
	}
	var parts []string
	for i := r1; i <= r2 && i < len(a.msgs); i++ {
		p := a.msgs[i].plain
		from, to := 0, 1<<20
		if i == r1 {
			from = c1
		}
		if i == r2 {
			to = c2
		}
		parts = append(parts, strings.TrimRight(sliceCells(p, from, to), " "))
	}
	return strings.Join(parts, "\n")
}

func (a *App) copySelection() bool {
	s := a.inputSelText()
	fromInput := s != ""
	if !fromInput {
		s = a.selText()
	}
	if s == "" {
		return false
	}
	if a.copyText(s) {
		a.setFlash(fmt.Sprintf("Copied %d characters", len([]rune(s))), 3)
	} else {
		a.setFlash("Could not reach the clipboard", 4)
	}
	if !fromInput {
		a.sel.on = false
	}
	return true
}

var reLink = regexp.MustCompile(`https?://[^\s<>)\]]+`)

func linkAt(plain string, col int) string {
	for _, m := range reLink.FindAllStringIndex(plain, -1) {
		s := cells.Width(plain[:m[0]])
		e := s + cells.Width(plain[m[0]:m[1]])
		if col >= s && col < e {
			return plain[m[0]:m[1]]
		}
	}
	return ""
}

func (a *App) mouse(ev term.Event) {
	if ev.Button != 0 || ev.Wheel != 0 {
		a.confirm = nil
	}
	if ev.Wheel != 0 {
		a.scrollBy(ev.Wheel * 3)
		return
	}
	if ev.Button == 2 && !ev.Move {
		a.pasteClipboard()
		return
	}
	double := false
	if ev.Button == 1 && !ev.Move {
		now := time.Now()
		double = ev.Double || (now.Sub(a.lastClick.at) < 450*time.Millisecond && a.lastClick.x == ev.X && a.lastClick.y == ev.Y)
		a.lastClick.at, a.lastClick.x, a.lastClick.y = now, ev.X, ev.Y
		if double {
			a.lastClick.at = time.Time{}
		}
	}
	if ev.Button == 1 && !ev.Move && !a.sel.drag && ev.Y >= a.H-a.inputHeight() && a.pick == nil {
		a.clickInput(ev.X, ev.Y, double)
		return
	}
	bodyH := a.H - a.inputHeight() - 2
	inPane := ev.X >= a.paneX && ev.Y >= 1 && ev.Y <= bodyH
	idx := a.visStart + (ev.Y - 1) - a.visPad
	col := max(0, ev.X-a.paneX)
	switch {
	case ev.Button == 1 && !ev.Move:
		if ev.X < a.sideWidth() {
			if a.prompt != nil {
				return
			}
			i := a.sideTop + ev.Y - 1
			if i >= 0 && i < len(a.side) && a.side[i].ch != nil {
				a.over, a.pick = nil, nil
				a.open(a.side[i].ch)
			}
			return
		}
		if double && inPane && idx >= 0 && idx < len(a.msgs) {
			lo, hi := wordCells(a.msgs[idx].plain, col)
			if hi > lo {
				a.isel.on = false
				a.sel.on, a.sel.drag = true, false
				a.sel.ar, a.sel.ac, a.sel.fr, a.sel.fc = idx, lo, idx, hi
				return
			}
		}
		if inPane && idx >= 0 && idx < len(a.msgs) {
			a.isel.on = false
			a.sel.on, a.sel.drag = true, true
			a.sel.ar, a.sel.ac, a.sel.fr, a.sel.fc = idx, col, idx, col
		}
	case ev.Button == 1 && ev.Move:
		if a.sel.drag {
			a.sel.fr = max(0, min(len(a.msgs)-1, idx))
			a.sel.fc = col
			if ev.Y < 1 {
				a.scrollBy(1)
			} else if ev.Y > bodyH {
				a.scrollBy(-1)
			}
		}
	case ev.Button == -1:
		if !a.sel.drag {
			return
		}
		a.sel.drag = false
		if _, _, _, _, ok := a.selRange(); ok {
			return
		}
		a.sel.on = false
		if idx >= 0 && idx < len(a.msgs) {
			if u := linkAt(a.msgs[idx].plain, col); u != "" {
				sysx.OpenURL(u)
				return
			}
		}
	}
}

func (a *App) visiblePosts() []*api.Post {
	var out []*api.Post
	ch := a.shown()
	if ch == nil {
		return out
	}
	for _, p := range ch.Posts {
		if p.DeleteAt == 0 && !strings.HasPrefix(p.Type, "system_") {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) moveSel(d int) {
	ps := a.visiblePosts()
	if len(ps) == 0 {
		return
	}
	i := len(ps) - 1
	if a.selPost != nil {
		for j, p := range ps {
			if p.ID == a.selPost.ID {
				i = max(0, min(len(ps)-1, j+d))
			}
		}
	}
	a.selPost = ps[i]
	a.reveal(a.selPost)
}

func (a *App) reveal(p *api.Post) {
	bodyH := max(1, a.H-a.inputHeight()-2)
	msgs := a.build(a.shown(), max(1, a.W-a.sideWidth()-1))
	first, last := -1, -1
	for i, l := range msgs {
		if l.post == p {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return
	}
	top := len(msgs) - a.scroll - bodyH
	if first < top {
		a.scroll = len(msgs) - first - bodyH
	} else if last >= top+bodyH {
		a.scroll = len(msgs) - last - 1
	}
	a.scroll = max(0, a.scroll)
}

func (a *App) selKey(ev term.Event) bool {
	if a.confirm != nil {
		c := a.confirm
		a.confirm = nil
		if ev.Rune == 'y' {
			c.fn()
		}
		return true
	}
	if a.selPost == nil || a.over != nil || len(a.input) > 0 || a.prompt != nil || ev.Ctrl && ev.VK != term.VKUp && ev.VK != term.VKDown {
		return false
	}
	p := a.selPost
	switch {
	case ev.VK == term.VKEsc:
		if a.backPick != nil {
			a.leaveContext()
		} else {
			a.selPost = nil
		}
	case ev.Rune == 't':
		a.openThread(p)
	case ev.Rune == 'l':
		a.permalink(p)
	case ev.Rune == 'f':
		a.toggleSaved(p)
	case ev.Rune == 'u' && a.thr == nil:
		a.markUnreadHere(p)
	case ev.Rune == '+' || ev.Rune == '=':
		a.emojiReact(p)
	case ev.Rune == 'w':
		a.whoReacted(p)
	case ev.Rune == 'o':
		a.showLinks(p)
	case ev.Rune == 's':
		a.saveFiles(p)
	case ev.VK == term.VKUp:
		a.moveSel(-1)
	case ev.VK == term.VKDown:
		a.moveSel(1)
	case ev.Rune == 'r':
		a.replyID = p.RootID
		if a.replyID == "" {
			a.replyID = p.ID
		}
		a.selPost = nil
	case ev.Rune == 'e' && p.UserID == a.Me.ID:
		a.editID, a.input = p.ID, []rune(p.Message)
		a.pos = len(a.input)
		a.selPost = nil
	case ev.Rune == 'd' && p.UserID == a.Me.ID:
		cl := a.Cl
		a.confirm = &struct {
			text string
			fn   func()
		}{"Delete " + a.name(p.UserID) + "'s message in " + a.shown().Display + "? Press y to delete, anything else cancels", func() {
			go func() {
				if err := cl.Delete(p.ID); err != nil {
					a.post(func() { a.setFlash("Not deleted: "+err.Error(), 6) })
				}
			}()
			a.selPost = nil
		}}
	case ev.Rune == 'c':
		if a.copyText(p.Body()) {
			a.setFlash("Message copied", 3)
		}
	case ev.Rune == 'p':
		cl := a.Cl
		on := !p.Pinned
		go func() {
			if err := cl.Pin(p.ID, on); err != nil {
				a.post(func() { a.setFlash("Could not change pin: "+err.Error(), 6) })
			}
		}()
		p.Pinned = on
		a.setFlash(map[bool]string{true: "Pinned", false: "Unpinned"}[on], 3)
	default:
		return false
	}
	return true
}

func (a *App) showPosts(title string, l *api.PostList) {
	ps := l.Ordered()
	var ids []string
	for _, p := range ps {
		ids = append(ids, p.UserID)
	}
	a.fetchNames(ids, func() {
		pk := &picker{title: title + " (Enter opens it in context, Esc closes)"}
		var items []pickItem
		for i := len(ps) - 1; i >= 0; i-- {
			p := ps[i]
			where := ""
			if ch := a.byID[p.ChannelID]; ch != nil {
				where = ch.Display + "  "
			}
			first, _, _ := strings.Cut(strings.TrimSpace(p.Body()), "\n")
			items = append(items, pickItem{
				label:  where + a.name(p.UserID) + "  " + time.UnixMilli(p.CreateAt).Format("Jan 2 15:04"),
				detail: first,
				fn:     func() { a.openAt(p, pk) },
			})
		}
		pk.source = func(string) []pickItem { return items }
		a.showPicker(pk)
		a.dirty = true
	})
}

func (a *App) runSearch(terms string) {
	cl, team := a.Cl, a.Team.ID
	a.setFlash("Searching...", 10)
	go func() {
		l, err := cl.Search(team, terms)
		a.post(func() {
			a.setFlash("", 0)
			if err != nil {
				a.setFlash("Search failed: "+err.Error(), 6)
				return
			}
			a.showPosts("Search: "+terms, l)
		})
	}()
}

func (a *App) runPins() {
	if a.Cur == nil {
		return
	}
	cl, ch := a.Cl, a.Cur
	go func() {
		l, err := cl.PinnedPosts(ch.ID)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not load pins: "+err.Error(), 6)
				return
			}
			a.showPosts("Pinned in "+ch.Display, l)
		})
	}()
}

func (a *App) setTheme(name string) {
	if name == "" {
		var n []string
		for _, t := range themes {
			n = append(n, t.Name)
		}
		a.setFlash("Themes: "+strings.Join(n, ", "), 8)
		return
	}
	for _, t := range themes {
		if t.Name == name {
			a.theme = t
			a.cache.ch = nil
			a.frame.Reset()
			a.set.Theme = name
			_ = store.SaveSettings(a.set)
			return
		}
	}
	a.setFlash("No such theme: "+name, 5)
}

func (a *App) loadOther() {
	if a.Cl == nil || time.Since(a.otherAt) < 2*time.Second {
		return
	}
	a.otherAt = time.Now()
	cl := a.Cl
	go func() {
		us, err := cl.TeamUnreads()
		a.post(func() {
			if err != nil {
				return
			}
			a.other = map[string]*api.TeamUnread{}
			for i := range us {
				if us[i].TeamID != a.Team.ID && (us[i].MsgCount > 0 || us[i].MentionCount > 0) {
					a.other[us[i].TeamID] = &us[i]
				}
			}
			a.dirty = true
		})
	}()
}

func (a *App) otherBadge() string {
	var n, m int64
	for _, u := range a.other {
		n += u.MsgCount
		m += u.MentionCount
	}
	switch {
	case m > 0:
		return fmt.Sprintf("+%d!", n)
	case n > 0:
		return fmt.Sprintf("+%d", n)
	}
	return ""
}

func (a *App) unreadTotal() int {
	n := 0
	for _, ch := range a.Chans {
		if ch.Mentions > 0 || (ch.Unread > 0 && !ch.Muted) {
			n++
		}
	}
	for _, u := range a.other {
		if u.MsgCount > 0 || u.MentionCount > 0 {
			n++
		}
	}
	return n
}

func (a *App) refreshTitle() {
	t := cells.Line(a.Team.DisplayName)
	if a.Cur != nil {
		t += " - " + a.Cur.Display
	}
	if n := a.unreadTotal(); n > 0 {
		t = fmt.Sprintf("(%d) %s", n, t)
	}
	if n := a.unreadTotal(); n != a.badge {
		a.badge = n
		sysx.Badge(n)
	}
	t = cells.Clean(t)
	if t != a.title {
		a.title = t
		a.con.SetTitle(t)
	}
}

func (a *App) showMembers() {
	if a.Cur == nil {
		return
	}
	cl, ch := a.Cl, a.Cur
	go func() {
		ms, err := cl.ChannelMembers(ch.ID)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not load members: "+err.Error(), 6)
				return
			}
			var ids []string
			for _, m := range ms {
				ids = append(ids, m.UserID)
			}
			a.fetchNames(ids, func() {
				var n []string
				for _, id := range ids {
					n = append(n, a.name(id))
				}
				sort.Strings(n)
				head := fmt.Sprintf("Members of %s (%d)", ch.Display, len(n))
				if len(n) >= 200 {
					head += ", first 200 only"
				}
				a.openOver([]string{head, "", strings.Join(n, ", ")})
			})
		})
	}()
}

func (a *App) topic(text string) {
	if a.Cur == nil {
		return
	}
	if text == "" {
		parts := []string{"Topic of " + a.Cur.Display, ""}
		if a.Cur.Header != "" {
			parts = append(parts, "Header: "+a.Cur.Header)
		}
		if a.Cur.Purpose != "" {
			parts = append(parts, "Purpose: "+a.Cur.Purpose)
		}
		if len(parts) == 2 {
			parts = append(parts, "No topic is set. Use /topic text to set one.")
		}
		a.openOver(parts)
		return
	}
	cl, ch := a.Cl, a.Cur
	go func() {
		err := cl.SetHeader(ch.ID, text)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not set the topic: "+err.Error(), 6)
				return
			}
			ch.Header = text
			a.setFlash("Topic set", 3)
		})
	}()
}

func (a *App) toggleMute() {
	if a.Cur == nil {
		return
	}
	cl, ch, me := a.Cl, a.Cur, a.Me.ID
	on := !ch.Muted
	go func() {
		err := cl.Mute(ch.ID, me, on)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not change mute: "+err.Error(), 6)
				return
			}
			ch.Muted = on
			a.setFlash(map[bool]string{true: "Muted " + ch.Display, false: "Unmuted " + ch.Display}[on], 3)
		})
	}()
}

func (a *App) joinChannel(name string) {
	name = strings.TrimPrefix(name, "~")
	if name == "" {
		a.setFlash("Usage: /join channel-name", 5)
		return
	}
	cl, team, me := a.Cl, a.Team.ID, a.Me.ID
	go func() {
		ch, err := cl.ChannelByName(team, name)
		if err == nil {
			err = cl.Join(ch.ID, me)
		}
		a.post(func() {
			if err != nil {
				a.setFlash("Could not join: "+err.Error(), 6)
				return
			}
			a.loadChannels(false)
			a.post(func() { a.setFlash("Joined "+name, 3) })
		})
	}()
}

func (a *App) leaveChannel() {
	if a.Cur == nil {
		return
	}
	cl, ch, me := a.Cl, a.Cur, a.Me.ID
	go func() {
		err := cl.Leave(ch.ID, me)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not leave: "+err.Error(), 6)
				return
			}
			a.Cur = nil
			a.loadChannels(false)
		})
	}()
}

func (a *App) externalEdit() {
	if a.editorBusy || a.prompt != nil || a.loggedOut.Load() || a.Cur == nil {
		return
	}
	f, err := os.CreateTemp("", "tc-*.txt")
	if err != nil {
		a.setFlash("Could not create a temporary file", 5)
		return
	}
	name := f.Name()
	a.track(name)
	orig := string(a.input)
	_, werr := f.WriteString(orig)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		if os.Remove(name) == nil {
			a.untrack(name)
		}
		a.setFlash("Could not prepare the editor file", 5)
		return
	}
	a.editorBusy = true
	editor, run := a.set.Editor, a.runEditor
	ch, me := a.Cur, a.Me.ID
	d0 := draft{edit: a.editID, reply: a.replyID, key: a.composerKey()}
	go func() {
		err := run(editor, name)
		b, rerr := os.ReadFile(name)
		derr := os.Remove(name)
		if derr == nil || os.IsNotExist(derr) {
			a.untrack(name)
			derr = nil
		}
		a.post(func() {
			a.editorBusy = false
			a.dirty = true
			if err != nil {
				a.setFlash("Could not start the editor: "+cells.Line(err.Error()), 6)
				return
			}
			if rerr != nil {
				a.setFlash("Could not read the editor result; your message is unchanged", 6)
				return
			}
			if derr != nil {
				a.setFlash("The temporary editor file could not be removed", 6)
			}
			text := []rune(cells.Clean(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")))
			same := a.Me.ID == me && a.prompt == nil && d0.key == a.composerKey() && string(a.input) == orig && a.editID == d0.edit && a.replyID == d0.reply
			if same {
				a.input = text
				a.pos = len(a.input)
				return
			}
			d := draft{text: text, pos: len(text), edit: d0.edit, reply: d0.reply, key: d0.key}
			a.restore(ch, d, false, "editor result")
			a.setFlash("You changed the message while the editor was open, so its text was kept apart. See the draft marker in the sidebar or /recover.", 10)
		})
	}()
}

func (a *App) setOption(arg string) {
	f := strings.Fields(arg)
	if len(f) < 2 {
		a.setFlash("Options: /set editor program, /set side 18-60, /set password on|off", 8)
		return
	}
	switch f[0] {
	case "password":
		on := f[1] == "on"
		if f[1] != "on" && f[1] != "off" {
			a.setFlash("Usage: /set password on|off", 5)
			return
		}
		a.sessMu.Lock()
		if a.Sess != nil {
			a.Sess.Volatile = !on
			if !on {
				a.Sess.Password = ""
			}
		}
		a.sessMu.Unlock()
		err := a.saveSess()
		s, _ := a.sessCopy()
		switch {
		case err == nil && !on:
			a.setFlash("The password is no longer saved or kept. You will be asked for it again after the session expires", 8)
		case err == nil && s.Password == "":
			a.setFlash("The password will be saved (encrypted) the next time you sign in", 8)
		case err == nil:
			a.setFlash("The password is saved (encrypted) so the client can sign in again", 8)
		case !on && store.Discard() == nil:
			a.setFlash("Could not update the saved login, so it was removed instead. You will sign in again next time", 10)
		default:
			a.setFlash("Could not update the saved login ("+cells.Line(err.Error())+"). A saved password may still be on disk: delete the session file in your app data folder", 12)
		}
		return
	case "editor":
		a.set.Editor = strings.TrimSpace(strings.TrimPrefix(arg, "editor"))
	case "side":
		n := 0
		fmt.Sscan(f[1], &n)
		if n < 18 || n > 60 {
			a.setFlash("Side width must be 18 to 60", 5)
			return
		}
		a.set.SideMax = n
	default:
		a.setFlash("Unknown option: "+f[0], 5)
		return
	}
	_ = store.SaveSettings(a.set)
	a.setFlash("Saved", 2)
}

func (a *App) toggleFavorite() {
	ch := a.Cur
	if ch == nil || len(a.cats) == 0 {
		return
	}
	want := !a.favorite(ch)
	cats := make([]api.Category, len(a.cats))
	copy(cats, a.cats)
	var changed []api.Category
	targetType := "channels"
	if ch.Type == "D" || ch.Type == "G" {
		targetType = "direct_messages"
	}
	for i := range cats {
		ids := make([]string, 0, len(cats[i].ChannelIDs)+1)
		had := false
		for _, id := range cats[i].ChannelIDs {
			if id == ch.ID {
				had = true
				continue
			}
			ids = append(ids, id)
		}
		add := (want && cats[i].Type == "favorites") || (!want && cats[i].Type == targetType)
		if add {
			ids = append(ids, ch.ID)
		}
		if had != add {
			cats[i].ChannelIDs = ids
			changed = append(changed, cats[i])
		}
	}
	if len(changed) == 0 {
		a.setFlash("Nothing to change", 3)
		return
	}
	cl, team, me := a.Cl, a.Team.ID, a.Me.ID
	a.cats = cats
	a.sortSide()
	go func() {
		err := cl.UpdateCategories(me, team, changed)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not change favorites: "+err.Error(), 6)
				a.loadChannels(false)
				return
			}
			a.setFlash(map[bool]string{true: "Added to favorites", false: "Removed from favorites"}[want], 3)
		})
	}()
}

func hd(s string) string { return "\x01" + s }

func ent(key, desc string) string { return "\x02" + key + "\x03" + desc }

func buildHelp() []string {
	return []string{
		hd("Keys"),
		ent("Enter", "send the message"),
		ent("Shift+Enter", "new line in the message"),
		ent("Esc", "clear the input, cancel an edit or reply, close this list"),
		ent("Up", "edit your last message (when the input is empty)"),
		ent("Ctrl+Up / Ctrl+Down", "select a message, then a key below"),
		ent("  r  e  d", "reply, edit, delete"),
		ent("  c  l  p  f", "copy text, copy link, pin, save for later"),
		ent("  t", "open the thread (Esc returns)"),
		ent("  +  w", "react with an emoji, show who reacted"),
		ent("  o  s", "list links to open, save attached files"),
		ent("  u", "mark unread from this message"),
		ent("Ctrl+G", "go to a channel or conversation by name"),
		ent("Alt+A", "next unread (mentions and DMs first), then back"),
		ent("Alt+S", "swap with the previous conversation"),
		ent("Alt+U", "scroll to the first unread message"),
		ent("Ctrl+End", "back to the latest messages"),
		ent("Alt+Up / Alt+Down", "previous or next channel (also Ctrl+P / Ctrl+N)"),
		ent("Tab / Shift+Tab", "complete @name, ~channel, :emoji: or /command"),
		ent("Alt+E", "emoji picker, inserts into the message"),
		ent("Ctrl+Left / Right", "move by word; Ctrl+Backspace or Ctrl+W deletes a word"),
		ent("Up / Down in text", "move between lines; after a / command they browse commands"),
		ent("PgUp / PgDn, wheel", "scroll; older messages load at the top"),
		ent("Drag, then Ctrl+C", "highlight text and copy it"),
		ent("Click a link", "open it in the browser"),
		ent("Click in the message", "move the text cursor there; double-click selects a word (type over it, Ctrl+X cuts, Ctrl+C copies)"),
		ent("Double-click text above", "select a word to copy"),
		ent("Ctrl+A", "select everything in the message box"),
		ent("Right-click, Ctrl+V", "paste"),
		ent("Ctrl+E", "write the message in an external editor"),
		ent("Ctrl+C twice", "quit (once if text is highlighted, it copies instead)"),
		ent("F1", "show or hide this list"),
		"",
		hd("Commands"),
		ent("/dm name", "open a direct message"),
		ent("/team [name]", "list your teams or switch to one"),
		ent("/join name", "join a channel; /leave leaves the current one"),
		ent("/fav", "add or remove this channel from favorites"),
		ent("/mute", "mute or unmute this channel"),
		ent("/members", "who is in this channel"),
		ent("/topic [text]", "show or set the channel topic"),
		ent("/pins", "pinned messages in this channel"),
		ent("/mentions", "messages that mention you"),
		ent("/search terms", "search the whole team"),
		ent("/saved", "messages you saved for later"),
		ent("/attach path", "attach a file to the next message; /detach [n] removes"),
		ent("/typing [off]", "send typing notices (on by default); /typing off stops"),
		ent("/theme [name]", "dark, light, mono or green"),
		ent("/set option value", "editor program, side 18-60, password on|off (save or forget the password)"),
		ent("/login", "sign in again (asks for your password)"),
		ent("/logout", "forget the saved login and quit"),
		ent("/quit", "leave"),
	}
}

func (a *App) openOver(lines []string) {
	a.over = lines
	a.scroll = 1 << 20
	a.dirty = true
}
