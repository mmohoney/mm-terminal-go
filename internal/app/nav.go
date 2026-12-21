package app

import (
	"sort"
	"strings"
	"time"

	"tc/internal/api"
)

type thread struct {
	root   string
	ch     *Chan
	scroll int
	sel    *api.Post
}

func (a *App) shown() *Chan {
	if a.thr != nil {
		return a.thr.ch
	}
	return a.Cur
}

func chanTag(ch *Chan) string {
	switch ch.Type {
	case "O":
		return "# "
	case "P":
		return "+ "
	case "D":
		return "@ "
	case "G":
		return "& "
	}
	return "  "
}

func (a *App) openSwitcher() {
	src := func(q string) []pickItem {
		q = strings.ToLower(strings.TrimSpace(q))
		var hot, rest []pickItem
		for _, r := range a.side {
			ch := r.ch
			if ch == nil || (q != "" && !strings.Contains(strings.ToLower(ch.Display), q)) {
				continue
			}
			it := pickItem{label: chanTag(ch) + ch.Display, fn: func() { a.open(ch) }}
			switch {
			case ch.Mentions > 0:
				it.detail = "!" + itoa(int(ch.Mentions))
				hot = append(hot, it)
			case ch.Unread > 0 && !ch.Muted:
				it.detail = itoa(int(ch.Unread)) + " unread"
				hot = append(hot, it)
			default:
				if ch.Muted {
					it.detail = "muted"
				}
				rest = append(rest, it)
			}
		}
		return append(hot, rest...)
	}
	a.showPicker(&picker{title: "Go to a channel or conversation (type to filter, Enter opens)", source: src, typed: true})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func (a *App) nextActivity() {
	if len(a.Chans) == 0 || a.prompt != nil {
		return
	}
	if a.navFrom == nil {
		a.navFrom = a.Cur
	}
	var hot, warm *Chan
	for _, r := range a.side {
		ch := r.ch
		if ch == nil || ch == a.Cur {
			continue
		}
		if hot == nil && (ch.Mentions > 0 || (ch.Type == "D" || ch.Type == "G") && ch.Unread > 0) {
			hot = ch
		}
		if warm == nil && ch.Unread > 0 && !ch.Muted {
			warm = ch
		}
	}
	target := hot
	if target == nil {
		target = warm
	}
	from := a.navFrom
	a.keepFrom = true
	defer func() { a.keepFrom = false }()
	if target != nil {
		a.open(target)
		return
	}
	a.navFrom = nil
	if from != nil && from != a.Cur && a.byID[from.ID] == from {
		a.open(from)
		a.setFlash("No more unread activity, back where you started", 4)
		return
	}
	a.setFlash("No unread activity", 3)
}

func (a *App) swapPrevious() {
	if a.prompt != nil || a.prev == nil || a.byID[a.prev.ID] != a.prev {
		a.setFlash("No previous conversation", 3)
		return
	}
	a.open(a.prev)
}

func (a *App) bodyHeight() int { return max(1, a.H-a.inputHeight()-2) }

func (a *App) jumpFirstUnread() {
	ch := a.shown()
	if ch == nil {
		return
	}
	if ch.MarkAt == 0 {
		a.setFlash("No unread messages here", 3)
		return
	}
	msgs := a.build(ch, max(1, a.W-a.sideWidth()-1))
	for i, l := range msgs {
		if l.post != nil && l.post.CreateAt > ch.MarkAt && l.post.UserID != a.Me.ID {
			if i > 0 && msgs[i-1].post == nil {
				i--
			}
			a.scroll = max(0, len(msgs)-i-a.bodyHeight())
			return
		}
	}
	a.setFlash("The first unread message is older than what is loaded", 5)
	a.loadOlder(ch)
}

func (a *App) markUnreadHere(p *api.Post) {
	ch := a.Cur
	if ch == nil {
		return
	}
	cl, me := a.Cl, a.Me.ID
	n := 0
	for _, q := range ch.Posts {
		if q.CreateAt >= p.CreateAt && q.DeleteAt == 0 {
			n++
		}
	}
	go func() {
		err := cl.SetUnread(me, p.ID)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not mark unread: "+err.Error(), 6)
				return
			}
			ch.MarkAt = p.CreateAt - 1
			ch.Unread = int64(n)
			ch.Hold = true
			ch.Ver++
			a.setFlash("Marked unread from here; it stays unread when you leave", 5)
		})
	}()
}

func (a *App) jumpLatest() {
	ch := a.Cur
	if ch == nil {
		return
	}
	a.closeThread()
	ch.Window, ch.Hold = false, false
	ch.Loaded = false
	a.scroll = 0
	a.loadPosts(ch)
}

func (a *App) openAt(p *api.Post, back *picker) {
	ch := a.byID[p.ChannelID]
	if ch == nil {
		a.setFlash("That conversation is not in this team", 5)
		return
	}
	cl := a.Cl
	if !ch.Loaded {
		ch.Loaded = true
	}
	ch.Hold = true
	a.keepBack = true
	a.open(ch)
	a.keepBack = false
	a.backPick = back
	ch.Hold = true
	ch.Posts = []*api.Post{p}
	ch.Window = true
	ch.All = false
	ch.Ver++
	go func() {
		before, e1 := cl.Posts(ch.ID, p.ID, 30)
		after, e2 := cl.PostsAfter(ch.ID, p.ID, 30)
		a.post(func() {
			if a.Cur != ch || !ch.Window {
				return
			}
			if e1 != nil || e2 != nil {
				a.setFlash("Could not load the surrounding messages", 6)
				return
			}
			var all []*api.Post
			all = append(all, before.Ordered()...)
			all = append(all, p)
			all = append(all, after.Ordered()...)
			var ids []string
			for _, q := range all {
				ids = append(ids, q.UserID)
			}
			a.fetchNames(ids, func() {
				if a.Cur != ch || !ch.Window {
					return
				}
				ch.Posts = all
				ch.All = len(before.Order) < 30
				ch.Ver++
				a.selPost = p
				a.reveal(p)
				a.dirty = true
			})
		})
	}()
}

func (a *App) openThread(p *api.Post) {
	root := p.RootID
	if root == "" {
		root = p.ID
	}
	ch := a.Cur
	if ch == nil {
		return
	}
	cl := a.Cl
	go func() {
		l, err := cl.Thread(root)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not load the thread: "+err.Error(), 6)
				return
			}
			ps := make([]*api.Post, 0, len(l.Posts))
			var ids []string
			for _, q := range l.Posts {
				ps = append(ps, q)
				ids = append(ids, q.UserID)
			}
			sort.SliceStable(ps, func(i, j int) bool { return ps[i].CreateAt < ps[j].CreateAt })
			a.fetchNames(ids, func() {
				if a.Cur != ch {
					return
				}
				if a.thr != nil {
					a.closeThread()
				}
				a.stash()
				pc := &Chan{Channel: ch.Channel, Display: "Thread in " + ch.Display, Loaded: true, All: true, Posts: ps}
				a.thr = &thread{root: root, ch: pc, scroll: a.scroll, sel: a.selPost}
				a.scroll = 0
				a.selPost = nil
				a.takeDraft()
				a.dirty = true
			})
		})
	}()
}

func (a *App) closeThread() {
	t := a.thr
	if t == nil {
		return
	}
	a.stash()
	a.thr = nil
	a.takeDraft()
	a.scroll = t.scroll
	a.selPost = t.sel
	a.dirty = true
	a.ackIfVisible()
}

func (a *App) refreshThread() {
	t := a.thr
	if t == nil {
		return
	}
	cl := a.Cl
	go func() {
		l, err := cl.Thread(t.root)
		a.post(func() {
			if err != nil || a.thr != t {
				return
			}
			var ps []*api.Post
			var ids []string
			for _, q := range l.Posts {
				ps = append(ps, q)
				ids = append(ids, q.UserID)
			}
			sort.SliceStable(ps, func(i, j int) bool { return ps[i].CreateAt < ps[j].CreateAt })
			a.fetchNames(ids, func() {
				if a.thr == t {
					t.ch.Posts = ps
					t.ch.Ver++
					a.dirty = true
				}
			})
		})
	}()
}

func (a *App) threadSync(p *api.Post, deleted bool) {
	t := a.thr
	if t == nil || (p.ID != t.root && p.RootID != t.root) {
		return
	}
	for i, o := range t.ch.Posts {
		if o.ID == p.ID {
			if deleted {
				t.ch.Posts = append(t.ch.Posts[:i], t.ch.Posts[i+1:]...)
			} else {
				t.ch.Posts[i] = p
			}
			t.ch.Ver++
			a.dirty = true
			return
		}
	}
	if !deleted {
		t.ch.Posts = append(t.ch.Posts, p)
		t.ch.Ver++
		a.dirty = true
	}
}

func (a *App) typingNames() string {
	ch := a.shown()
	if ch == nil {
		return ""
	}
	var names []string
	now := time.Now()
	for id, at := range a.typing[ch.ID] {
		if now.Before(at) {
			names = append(names, a.name(id))
		}
	}
	sort.Strings(names)
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " is typing..."
	case 2:
		return names[0] + " and " + names[1] + " are typing..."
	}
	return "Several people are typing..."
}

func (a *App) onTyping(ch, user string) {
	if user == a.Me.ID || ch == "" {
		return
	}
	if a.typing == nil {
		a.typing = map[string]map[string]time.Time{}
	}
	if a.typing[ch] == nil {
		a.typing[ch] = map[string]time.Time{}
	}
	a.typing[ch][user] = time.Now().Add(5 * time.Second)
	a.fetchNames([]string{user}, func() { a.dirty = true })
	a.dirty = true
}

func (a *App) clearTyping(ch, user string) {
	if m := a.typing[ch]; m != nil {
		delete(m, user)
	}
}

func (a *App) typingWake() time.Time {
	var w time.Time
	for _, m := range a.typing {
		for _, at := range m {
			if w.IsZero() || at.Before(w) {
				w = at
			}
		}
	}
	return w
}

func (a *App) pruneTyping(now time.Time) {
	for c, m := range a.typing {
		for u, at := range m {
			if !now.Before(at) {
				delete(m, u)
			}
		}
		if len(m) == 0 {
			delete(a.typing, c)
		}
	}
}

func (a *App) sendTyping() {
	if !a.set.Typing || a.Cur == nil || a.prompt != nil || a.Cl == nil {
		return
	}
	if time.Since(a.typedAt) < 4*time.Second {
		return
	}
	if len(a.input) > 0 && a.input[0] == '/' {
		return
	}
	a.typedAt = time.Now()
	root := ""
	if a.thr != nil {
		root = a.thr.root
	}
	cl, me, ch := a.Cl, a.Me.ID, a.Cur.ID
	go func() { _ = cl.Typing(me, ch, root) }()
}
