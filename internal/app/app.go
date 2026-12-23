package app

import (
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tc/internal/api"
	"tc/internal/cells"
	"tc/internal/store"
	"tc/internal/sysx"
	"tc/internal/term"
)

type Console interface {
	Size() (int, int)
	Write(string)
	SetTitle(string)
}

type Chan struct {
	api.Channel
	Display  string
	Unread   int64
	Mentions int64
	Posts    []*api.Post
	Loaded   bool
	Loading  bool
	All      bool
	MarkAt   int64
	Muted    bool
	Ver      int
	Hold     bool
	Window   bool
}

type sideRow struct {
	text string
	ch   *Chan
	head bool
}

type draft struct {
	text        []rune
	pos         int
	edit, reply string
	files       []staged
	key         string
}

type failedSend struct {
	d         draft
	chID      string
	why       string
	uncertain bool
}

type prompt struct {
	label  string
	secret bool
	fn     func(string)
	esc    func()
}

type App struct {
	Cl     *api.Client
	Sess   *store.Session
	Me     api.User
	Team   api.Team
	Teams  []api.Team
	Names  map[string]string
	Chans  []*Chan
	byID   map[string]*Chan
	Cur    *Chan
	Tasks  chan func()
	Quit   bool
	NoLive bool

	con     Console
	frame   term.Frame
	W, H    int
	theme   Theme
	dirty   bool
	input   []rune
	pos     int
	hist    []string
	histIx  int
	scroll  int
	side    []sideRow
	sideTop int
	prompt  *prompt
	flash   string
	flashAt time.Time
	editID  string
	replyID string
	quitAt  time.Time
	viewAt  time.Time
	cache   struct {
		ch   *Chan
		ver  int
		w    int
		mark int64
		out  []mline
	}
	sockGen                        int
	ready                          bool
	over                           []string
	msgs                           []mline
	visStart, visPad, paneX, paneW int
	sel                            struct {
		on             bool
		drag           bool
		ar, ac, fr, fc int
	}
	selPost *api.Post
	confirm *struct {
		text string
		fn   func()
	}
	other       map[string]*api.TeamUnread
	set         store.Settings
	editorBusy  bool
	otherAt     time.Time
	cats        []api.Category
	drafts      map[string]draft
	after       []func()
	offline     bool
	badge       int
	pick        *picker
	backPick    *picker
	prev        *Chan
	navFrom     *Chan
	keepBack    bool
	keepFrom    bool
	thr         *thread
	typing      map[string]map[string]time.Time
	typedAt     time.Time
	staged      []staged
	flags       map[string]bool
	upCancel    func()
	uploading   bool
	comp        *comp
	histDraft   string
	failed      []failedSend
	navGen      int
	teamGen     int
	seen        map[string]bool
	flagBusy    map[string]bool
	loggedOut   atomic.Bool
	sessMu      sync.Mutex
	saveMu      sync.Mutex
	loginGen    int
	pending     atomic.Int32
	grace       time.Time
	graceOver   bool
	quitIdle    bool
	reauthAsked bool
	tmpMu       sync.Mutex
	tmp         map[string]bool
	runEditor   func(string, string) error
	copyText    func(string) bool
	focused     func() bool
	focusSeen   bool
	isel        inputSel
	lastClick   struct {
		at   time.Time
		x, y int
	}
	focusState bool
	exitOnKey  bool
	title      string
}

func New(con Console) *App {
	a := &App{focused: sysx.Focused, runEditor: sysx.RunEditor, copyText: sysx.CopyText, seen: map[string]bool{}, drafts: map[string]draft{}, con: con, Names: map[string]string{}, byID: map[string]*Chan{}, Tasks: make(chan func(), 256), theme: themes[0], histIx: -1, dirty: true, set: store.DefaultSettings()}
	a.W, a.H = con.Size()
	return a
}

func (a *App) post(f func()) { a.Tasks <- f }

func (a *App) setFlash(s string, secs int) {
	a.flash = cells.Line(s)
	a.flashAt = time.Now().Add(time.Duration(secs) * time.Second)
	a.dirty = true
}

func (a *App) Run(events <-chan term.Event) {
	defer a.cleanTemps()
	a.Sess = store.Load()
	a.set = store.LoadSettings()
	a.theme = themeByName(a.set.Theme)
	go a.boot()
	timer := time.NewTimer(time.Hour)
	for !a.Quit {
		a.draw()
		var wait <-chan time.Time
		if due := a.nextWake(); !due.IsZero() {
			d := time.Until(due)
			if d < 0 {
				d = 0
			}
			timer.Reset(d)
			wait = timer.C
		}
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			a.handle(ev)
		case f := <-a.Tasks:
			f()
		case <-wait:
			now := time.Now()
			a.graceExpired(now)
			if !a.flashAt.IsZero() && !now.Before(a.flashAt) {
				a.flashAt = time.Time{}
				a.flash = ""
			}
			a.pruneTyping(now)
			a.dirty = true
		}
		if wait != nil && !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
}

func (a *App) nextWake() time.Time {
	w := a.flashAt
	if t := a.typingWake(); !t.IsZero() && (w.IsZero() || t.Before(w)) {
		w = t
	}
	if !a.grace.IsZero() && (w.IsZero() || a.grace.Before(w)) {
		w = a.grace
	}
	return w
}

func (a *App) boot() {
	s := a.Sess
	if s != nil && s.Server != "" {
		cl := api.New(s.Server)
		a.armRenew(cl)
		if s.Token != "" || s.Password != "" {
			if s.Token != "" {
				cl.SetToken(s.Token)
			} else if cl.Login(s.Login, s.Password) != nil {
				a.post(a.askLogin)
				return
			}
			if me, err := cl.Me(); err == nil {
				a.post(func() { a.Cl = cl; a.Me = *me; a.loadAll() })
				return
			}
		}
		a.post(func() { a.Cl = cl; a.askLogin() })
		return
	}
	a.post(a.askServer)
}

func (a *App) sessCopy() (store.Session, bool) {
	a.sessMu.Lock()
	defer a.sessMu.Unlock()
	if a.Sess == nil {
		return store.Session{}, false
	}
	return *a.Sess, true
}

func (a *App) saveSess() error {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if a.loggedOut.Load() {
		return nil
	}
	s, ok := a.sessCopy()
	if !ok {
		return nil
	}
	return store.Save(&s)
}

func (a *App) tryPost(f func()) {
	select {
	case a.Tasks <- f:
	default:
	}
}

func (a *App) quit() {
	a.Quit = true
	a.cleanTemps()
}

const graceWait = 10 * time.Second

func (a *App) busy() bool { return a.pending.Load() > 0 }

func (a *App) holdForKey(msg string) {
	a.exitOnKey = true
	a.quitIdle = false
	a.setFlash(msg, 3600)
	if a.busy() && a.grace.IsZero() && !a.graceOver {
		a.grace = time.Now().Add(graceWait)
	}
}

func (a *App) quitWhenIdle() {
	if a.exitOnKey {
		return
	}
	if !a.busy() {
		a.quit()
		return
	}
	a.quitIdle = true
	if a.grace.IsZero() && !a.graceOver {
		a.grace = time.Now().Add(graceWait)
	}
	a.setFlash("Waiting for a sign-in or renewal that was still in progress so it can be ended...", 30)
}

func (a *App) settle() {
	if a.exitOnKey || !a.quitIdle || a.busy() {
		return
	}
	a.quit()
}

func (a *App) graceExpired(now time.Time) {
	if a.grace.IsZero() || now.Before(a.grace) {
		return
	}
	a.grace = time.Time{}
	if !a.busy() {
		a.settle()
		return
	}
	a.graceOver = true
	if a.exitOnKey {
		return
	}
	a.holdForKey("Still waiting for the server to answer a sign-in. Press any key to exit now. A session may stay open, so check Security in your account settings.")
}

func (a *App) track(name string) {
	a.tmpMu.Lock()
	if a.tmp == nil {
		a.tmp = map[string]bool{}
	}
	a.tmp[name] = true
	a.tmpMu.Unlock()
}

func (a *App) untrack(name string) {
	a.tmpMu.Lock()
	delete(a.tmp, name)
	a.tmpMu.Unlock()
}

func (a *App) cleanTemps() {
	a.tmpMu.Lock()
	defer a.tmpMu.Unlock()
	for name := range a.tmp {
		if err := os.Remove(name); err == nil || os.IsNotExist(err) {
			delete(a.tmp, name)
		}
	}
}

func (a *App) Leftover() []string {
	a.tmpMu.Lock()
	defer a.tmpMu.Unlock()
	var out []string
	for name := range a.tmp {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (a *App) armRenew(cl *api.Client) {
	cl.Relogin = func() error {
		a.pending.Add(1)
		defer func() {
			a.pending.Add(-1)
			if a.loggedOut.Load() {
				a.tryPost(a.settle)
			}
		}()
		s, ok := a.sessCopy()
		if a.loggedOut.Load() || !ok {
			return api.ErrNoLogin
		}
		if s.Password == "" {
			a.tryPost(func() { a.askPassword(false) })
			return api.ErrNoLogin
		}
		if err := cl.Login(s.Login, s.Password); err != nil {
			return err
		}
		if a.loggedOut.Load() {
			a.endRenewed(cl)
			return api.ErrNoLogin
		}
		a.sessMu.Lock()
		if a.Sess != nil {
			a.Sess.Token = cl.Token()
		}
		a.sessMu.Unlock()
		a.saveSess()
		if a.loggedOut.Load() {
			_ = store.Forget()
			a.endRenewed(cl)
			return api.ErrNoLogin
		}
		return nil
	}
}

func (a *App) endRenewed(cl *api.Client) {
	err := a.revokeNow(cl, cl.Token())
	a.post(func() { a.revokeDone(err, "A background sign-in renewal") })
}

func (a *App) revokeNow(cl *api.Client, tok string) error {
	if tok == "" {
		return nil
	}
	if cl.Token() == tok {
		cl.SetToken("")
	}
	rc := &api.Client{Base: cl.Base, HTTP: cl.HTTP}
	rc.SetToken(tok)
	return rc.Logout()
}

func (a *App) revokeDone(err error, what string) {
	if err != nil {
		a.holdForKey(what + " could not be ended (" + cells.Line(err.Error()) + "). Revoke it under Security in your account settings. Press any key to exit.")
	}
	a.settle()
}

func (a *App) askServer() {
	a.prompt = &prompt{label: "Server address (for example https://example.com): ", fn: func(v string) {
		u, err := api.ParseServer(v)
		if err != nil {
			a.setFlash(err.Error(), 6)
			a.askServer()
			return
		}
		a.Cl = api.New(u)
		a.armRenew(a.Cl)
		a.Sess = &store.Session{Server: u, Theme: a.theme.Name}
		a.askLogin()
	}}
	a.dirty = true
}

func (a *App) askLogin() {
	if a.Sess == nil {
		a.askServer()
		return
	}
	a.prompt = &prompt{label: "Username or email: ", fn: func(v string) {
		login := strings.TrimSpace(v)
		a.prompt = &prompt{label: "Password: ", secret: true, fn: func(pw string) {
			a.prompt = nil
			a.setFlash("Signing in...", 30)
			cl := a.Cl
			a.signIn(cl, login, pw, func(me *api.User, err error) {
				if err != nil {
					a.setFlash("Login failed: "+err.Error(), 8)
					a.askLogin()
					return
				}
				a.sessMu.Lock()
				a.Sess.Login, a.Sess.Token = login, cl.Token()
				a.Sess.Password = ""
				if !a.Sess.Volatile {
					a.Sess.Password = pw
				}
				a.sessMu.Unlock()
				store.Reopen()
				a.loggedOut.Store(false)
				a.saveSess()
				a.Me = *me
				a.loadAll()
			})
		}}
		a.dirty = true
	}}
	a.dirty = true
}

func (a *App) signIn(cl *api.Client, login, pw string, done func(*api.User, error)) {
	gen := a.loginGen
	a.pending.Add(1)
	go func() {
		err := cl.Login(login, pw)
		tok := ""
		var me *api.User
		if err == nil {
			tok = cl.Token()
			me, err = cl.Me()
		}
		a.post(func() {
			a.pending.Add(-1)
			if a.loginGen != gen {
				a.revokeLate(cl, tok)
				return
			}
			done(me, err)
		})
	}()
}

func (a *App) revokeLate(cl *api.Client, tok string) {
	if tok == "" {
		a.settle()
		return
	}
	a.pending.Add(1)
	go func() {
		err := a.revokeNow(cl, tok)
		a.post(func() {
			a.pending.Add(-1)
			a.revokeDone(err, "A sign-in that was still in progress")
		})
	}()
}

func (a *App) askPassword(force bool) {
	if a.loggedOut.Load() || a.prompt != nil || a.Cl == nil || a.Me.ID == "" || (a.reauthAsked && !force) {
		return
	}
	s, ok := a.sessCopy()
	if !ok || s.Login == "" {
		return
	}
	a.reauthAsked = true
	a.stash()
	a.input, a.pos, a.editID, a.replyID, a.staged = nil, 0, "", "", nil
	a.pick, a.over, a.confirm, a.selPost, a.comp = nil, nil, nil, nil, nil
	a.sel.on, a.isel.on = false, false
	cl := a.Cl
	a.prompt = &prompt{label: "Password for " + cells.Line(s.Login) + ": ", secret: true, esc: func() {
		a.prompt = nil
		a.takeDraft()
		a.setFlash("Not signed in again. Use /login when you are ready.", 8)
	}, fn: func(pw string) {
		a.prompt = nil
		a.takeDraft()
		a.setFlash("Signing in...", 30)
		a.signIn(cl, s.Login, pw, func(me *api.User, err error) {
			if err != nil {
				a.setFlash("Sign-in failed: "+cells.Line(err.Error()), 8)
				a.askPassword(true)
				return
			}
			a.sessMu.Lock()
			if a.Sess != nil {
				a.Sess.Token = cl.Token()
				if !a.Sess.Volatile {
					a.Sess.Password = pw
				}
			}
			a.sessMu.Unlock()
			a.reauthAsked = false
			a.saveSess()
			a.setFlash("Signed in again", 4)
			a.ackIfVisible()
		})
	}}
	a.dirty = true
}

func (a *App) loadAll() {
	a.prompt = nil
	a.setFlash("Loading...", 30)
	cl := a.Cl
	go func() {
		teams, err := cl.Teams()
		if err == nil && len(teams) == 0 {
			err = api.ErrNoTeams
		}
		a.post(func() {
			if err != nil {
				a.setFlash("Could not load teams: "+err.Error(), 10)
				return
			}
			a.Teams = teams
			a.Team = teams[0]
			for _, t := range teams {
				if a.Sess != nil && t.ID == a.Sess.Team {
					a.Team = t
				}
			}
			a.loadChannels(true)
			a.loadOther()
			a.startSocket()
		})
	}()
}

func (a *App) loadChannels(first bool) {
	cl, team, me, gen := a.Cl, a.Team.ID, a.Me.ID, a.teamGen
	go func() {
		chs, err := cl.Channels(team)
		var mem []api.Member
		var cats *api.Categories
		if err == nil {
			mem, err = cl.Members(team)
		}
		if err == nil {
			cats, _ = cl.Categories(me, team)
		}
		a.post(func() {
			if gen != a.teamGen || team != a.Team.ID {
				return
			}
			if err != nil {
				a.setFlash("Could not load channels: "+err.Error(), 10)
				return
			}
			a.cats = nil
			if cats != nil {
				a.cats = cats.Ordered()
			}
			a.applyChannels(chs, mem, first)
		})
	}()
}

func (a *App) applyChannels(chs []api.Channel, mem []api.Member, first bool) {
	mm := map[string]api.Member{}
	for _, m := range mem {
		mm[m.ChannelID] = m
	}
	old := a.byID
	a.byID = map[string]*Chan{}
	a.Chans = nil
	var need []string
	for _, c := range chs {
		ch := old[c.ID]
		if ch == nil {
			ch = &Chan{}
		}
		ch.Channel = c
		m := mm[c.ID]
		ch.Muted = m.NotifyProps["mark_unread"] == "mention"
		if ch != a.Cur || first {
			ch.Unread = max(0, c.TotalMsgCount-m.MsgCount)
			ch.Mentions = m.MentionCount
		}
		if c.Type == "D" {
			parts := strings.Split(c.Name, "__")
			other := parts[0]
			if other == a.Me.ID && len(parts) > 1 {
				other = parts[1]
			}
			ch.Display = other
			need = append(need, other)
		} else {
			ch.Display = cells.Line(c.DisplayName)
			if ch.Display == "" {
				ch.Display = cells.Line(c.Name)
			}
		}
		a.byID[c.ID] = ch
		a.Chans = append(a.Chans, ch)
	}
	a.fetchNames(need, func() {
		for _, ch := range a.Chans {
			if ch.Type == "D" {
				if n, ok := a.Names[ch.Display]; ok {
					ch.Display = n
				}
			}
		}
		a.sortSide()
		if a.Cur == nil || a.byID[a.Cur.ID] == nil {
			a.openFirst()
		} else {
			a.Cur = a.byID[a.Cur.ID]
		}
		a.ready = true
		a.setFlash("", 0)
		a.dirty = true
		fs := a.after
		a.after = nil
		for _, f := range fs {
			f()
		}
	})
}

func (a *App) fetchNames(ids []string, then func()) {
	var missing []string
	seen := map[string]bool{}
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			if _, ok := a.Names[id]; !ok {
				missing = append(missing, id)
			}
		}
	}
	if len(missing) == 0 {
		then()
		return
	}
	cl := a.Cl
	go func() {
		us, _ := cl.Users(missing)
		a.post(func() {
			for _, u := range us {
				a.Names[u.ID] = cells.Line(u.Username)
			}
			then()
		})
	}()
}

func (a *App) name(id string) string {
	if n, ok := a.Names[id]; ok {
		return n
	}
	return "someone"
}

func (a *App) sortSide() {
	sort.SliceStable(a.Chans, func(i, j int) bool {
		gi, gj := group(a.Chans[i]), group(a.Chans[j])
		if gi != gj {
			return gi < gj
		}
		if gi == 1 {
			return a.Chans[i].LastPostAt > a.Chans[j].LastPostAt
		}
		return strings.ToLower(a.Chans[i].Display) < strings.ToLower(a.Chans[j].Display)
	})
	a.side = a.side[:0]
	if len(a.cats) > 0 {
		a.sideFromCategories()
		return
	}
	last := -1
	for _, ch := range a.Chans {
		g := group(ch)
		if g != last {
			a.side = append(a.side, sideRow{text: []string{"Channels", "Direct messages"}[g], head: true})
			last = g
		}
		a.side = append(a.side, sideRow{ch: ch})
	}
}

func group(c *Chan) int {
	if c.Type == "D" || c.Type == "G" {
		return 1
	}
	return 0
}

func (a *App) openFirst() {
	var pick *Chan
	if id := a.set.Last[a.Team.ID]; id != "" {
		pick = a.byID[id]
	}
	if pick == nil {
		pick = a.firstUnread()
	}
	if pick == nil {
		for _, ch := range a.Chans {
			if ch.Name == "town-square" {
				pick = ch
			}
		}
	}
	if pick == nil && len(a.Chans) > 0 {
		pick = a.Chans[0]
	}
	if pick != nil {
		a.open(pick)
	}
}

func (a *App) composerKey() string {
	if a.Cur == nil {
		return ""
	}
	if a.thr != nil {
		return a.Cur.ID + "#" + a.thr.root
	}
	return a.Cur.ID
}

func (a *App) composerEmpty() bool {
	reply := a.replyID
	if a.thr != nil && reply == a.thr.root {
		reply = ""
	}
	return len(a.input) == 0 && reply == "" && a.editID == "" && len(a.staged) == 0
}

func (a *App) stash() {
	if a.Cur == nil || a.prompt != nil {
		return
	}
	k := a.composerKey()
	if a.composerEmpty() {
		delete(a.drafts, k)
		return
	}
	a.drafts[k] = draft{text: a.input, pos: a.pos, edit: a.editID, reply: a.replyID, files: a.staged, key: k}
}

func (a *App) takeDraft() {
	if a.prompt != nil {
		return
	}
	a.editID, a.replyID = "", ""
	a.input, a.pos = nil, 0
	a.staged = nil
	if a.thr != nil {
		a.replyID = a.thr.root
	}
	k := a.composerKey()
	if d, ok := a.drafts[k]; ok {
		a.input, a.pos, a.editID, a.staged = d.text, d.pos, d.edit, d.files
		if d.reply != "" {
			a.replyID = d.reply
		}
		delete(a.drafts, k)
	}
}

func (a *App) open(ch *Chan) {
	if a.thr != nil {
		a.closeThread()
	}
	a.navGen++
	a.confirm = nil
	same := a.Cur == ch
	if a.Cur != nil && !same {
		a.stash()
		a.Cur.MarkAt = 0
		a.Cur.Hold = false
		if a.Cur.Window {
			a.Cur.Window, a.Cur.Loaded, a.Cur.Posts = false, false, nil
		}
		a.prev = a.Cur
	}
	a.pick = nil
	if !a.keepBack {
		a.backPick = nil
	}
	if !a.keepFrom {
		a.navFrom = nil
	}
	a.Cur = ch
	a.scroll = 0
	a.remember(ch)
	a.over, a.selPost, a.sel.on = nil, nil, false
	if !same {
		a.takeDraft()
	}
	if !ch.Loaded {
		a.loadPosts(ch)
	} else {
		if ch.Unread > 0 {
			a.setMark(ch, ch.Posts)
		}
		a.markRead(ch)
	}
	a.dirty = true
}

func (a *App) loadPosts(ch *Chan) {
	if ch.Loading {
		return
	}
	ch.Loading = true
	cl := a.Cl
	size := int(min(200, max(60, ch.Unread+5)))
	go func() {
		l, err := cl.PostsLimit(ch.ID, "", size)
		a.post(func() {
			ch.Loading = false
			if err != nil {
				a.setFlash("Could not load messages: "+err.Error(), 8)
				return
			}
			ps := l.Ordered()
			var ids []string
			for _, p := range ps {
				ids = append(ids, p.UserID)
			}
			a.fetchNames(ids, func() {
				ch.Posts = ps
				ch.Loaded = true
				ch.All = len(ps) < size
				if ch.Unread > 0 {
					a.setMark(ch, ps)
				}
				ch.Ver++
				a.ackIfVisible()
				a.dirty = true
			})
		})
	}()
}

func (a *App) setMark(ch *Chan, ps []*api.Post) {
	n := int(ch.Unread)
	idx := len(ps) - n
	if idx < 0 {
		idx = 0
	}
	if idx < len(ps) {
		ch.MarkAt = ps[idx].CreateAt - 1
	}
}

func (a *App) hasFocus() bool {
	if a.focusSeen {
		return a.focusState
	}
	return a.focused()
}

func (a *App) canAck(ch *Chan) bool {
	return a.hasFocus() && a.prompt == nil && ch == a.Cur && a.thr == nil && a.scroll == 0 && a.over == nil && a.pick == nil && ch.Loaded && !ch.Window && !ch.Hold && !ch.Loading
}

func (a *App) ackIfVisible() {
	if ch := a.Cur; ch != nil && (ch.Unread > 0 || ch.Mentions > 0) && a.canAck(ch) {
		a.markRead(ch)
	}
}

func (a *App) markRead(ch *Chan) {
	if !a.canAck(ch) {
		return
	}
	if ch.Loaded && !ch.All && len(ch.Posts) > 0 && int(ch.Unread) > len(ch.Posts) {
		a.loadOlder(ch)
		return
	}
	ch.Unread, ch.Mentions = 0, 0
	a.viewAt = time.Now()
	cl := a.Cl
	go func() { _ = cl.View(ch.ID) }()
}

func (a *App) loadOlder(ch *Chan) {
	if ch.Loading || ch.All || len(ch.Posts) == 0 {
		return
	}
	ch.Loading = true
	cl := a.Cl
	before := ch.Posts[0].ID
	go func() {
		l, err := cl.Posts(ch.ID, before, 60)
		a.post(func() {
			ch.Loading = false
			if err != nil {
				a.setFlash("Could not load older messages: "+err.Error(), 8)
				return
			}
			ps := l.Ordered()
			var ids []string
			for _, p := range ps {
				ids = append(ids, p.UserID)
			}
			a.fetchNames(ids, func() {
				ch.Posts = append(ps, ch.Posts...)
				ch.All = len(ps) < 60
				if ch.Unread > 0 && ch.MarkAt != 0 && a.Cur == ch {
					a.setMark(ch, ch.Posts)
				}
				ch.Ver++
				a.dirty = true
				if a.Cur == ch {
					a.ackIfVisible()
				}
			})
		})
	}()
}

func (a *App) sideFromCategories() {
	placed := map[string]bool{}
	for _, c := range a.cats {
		var rows []sideRow
		for _, id := range c.ChannelIDs {
			if ch := a.byID[id]; ch != nil && !placed[id] {
				placed[id] = true
				rows = append(rows, sideRow{ch: ch})
			}
		}
		if c.Sorting == "alpha" || c.Type == "channels" {
			sort.SliceStable(rows, func(i, j int) bool {
				return strings.ToLower(rows[i].ch.Display) < strings.ToLower(rows[j].ch.Display)
			})
		} else if c.Sorting == "recent" || c.Type == "direct_messages" {
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].ch.LastPostAt > rows[j].ch.LastPostAt })
		}
		if len(rows) == 0 {
			continue
		}
		name := cells.Line(c.DisplayName)
		if c.Type == "favorites" && name == "" {
			name = "Favorites"
		}
		a.side = append(a.side, sideRow{text: name, head: true})
		a.side = append(a.side, rows...)
	}
	var rest []*Chan
	for _, ch := range a.Chans {
		if !placed[ch.ID] {
			rest = append(rest, ch)
		}
	}
	if len(rest) > 0 {
		a.side = append(a.side, sideRow{text: "Other", head: true})
		for _, ch := range rest {
			a.side = append(a.side, sideRow{ch: ch})
		}
	}
}

func (a *App) favorite(ch *Chan) bool {
	for _, c := range a.cats {
		if c.Type == "favorites" {
			for _, id := range c.ChannelIDs {
				if id == ch.ID {
					return true
				}
			}
		}
	}
	return false
}

func (a *App) firstUnread() *Chan {
	for _, r := range a.side {
		if r.ch != nil && r.ch.Unread > 0 && !r.ch.Muted {
			return r.ch
		}
	}
	return nil
}

func (a *App) remember(ch *Chan) {
	if a.Team.ID == "" || a.set.Last[a.Team.ID] == ch.ID {
		return
	}
	if a.set.Last == nil {
		a.set.Last = map[string]string{}
	}
	a.set.Last[a.Team.ID] = ch.ID
	_ = store.SaveSettings(a.set)
}
