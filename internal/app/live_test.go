package app

import (
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"tc/internal/api"
	"tc/internal/store"
	"tc/internal/term"
)

type fakeCon struct{ out strings.Builder }

func (f *fakeCon) Size() (int, int) { return 100, 30 }
func (f *fakeCon) Write(s string)   { f.out.WriteString(s) }
func (f *fakeCon) SetTitle(string)  {}

func testServer(t *testing.T) (string, string) {
	if os.Getenv("TC_LIVE_TESTS") != "1" {
		t.Skip("live tests are off; set TC_LIVE_TESTS=1, TC_TEST_SERVER and TC_TEST_PW_FILE for a disposable server")
	}
	base, file := os.Getenv("TC_TEST_SERVER"), os.Getenv("TC_TEST_PW_FILE")
	if base == "" || file == "" {
		t.Skip("TC_TEST_SERVER and TC_TEST_PW_FILE must name a disposable server")
	}
	u, perr := url.Parse(base)
	if perr != nil || u.Host == "" || u.User != nil {
		t.Skip("TC_TEST_SERVER must be a plain address without credentials")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	local := host == "localhost" || (ip != nil && ip.IsLoopback())
	if !local && (os.Getenv("TC_TEST_ALLOW_REMOTE") != "1" || u.Scheme != "https") {
		t.Skip("only a loopback server is allowed; a remote disposable server needs https and TC_TEST_ALLOW_REMOTE=1")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Skip("cannot read the test password file")
	}
	return base, strings.TrimSpace(string(b))
}

func pumpUntil(t *testing.T, a *App, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		select {
		case f := <-a.Tasks:
			f()
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

func login(t *testing.T, base, user, pw string) *api.Client {
	t.Helper()
	c := api.New(base)
	if err := c.Login(user, pw); err != nil {
		t.Fatal(err)
	}
	return c
}

func newLive(t *testing.T, base, pw string) *App {
	t.Setenv("TC_APPDATA", t.TempDir())
	a := New(&fakeCon{})
	cl := login(t, base, "alice", pw)
	me, err := cl.Me()
	if err != nil {
		t.Fatal(err)
	}
	a.Cl, a.Me = cl, *me
	a.Sess = &store.Session{Server: base, Login: "alice", Password: pw, Token: cl.Token()}
	a.armRenew(cl)
	a.loadAll()
	pumpUntil(t, a, "channels", func() bool { return a.ready && a.Cur != nil && a.Cur.Loaded })
	return a
}

func chanNamed(a *App, name string) *Chan {
	for _, c := range a.Chans {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestUnreadFromOtherSession(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	other := login(t, base, "alice", pw)
	var target *Chan
	for _, c := range a.Chans {
		if c.Type == "O" && c != a.Cur {
			target = c
			break
		}
	}
	if target == nil {
		t.Skip("need a second channel")
	}
	_, err := bob.Send(target.ID, "unread probe "+time.Now().Format("150405.000"), "")
	if err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "unread appears", func() bool { return target.Unread > 0 })
	if err := other.View(target.ID); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "unread cleared by other session", func() bool { return target.Unread == 0 })
	rows, _, _, _ := a.View()
	if len(rows) != a.H {
		t.Fatal("bad row count")
	}
	_ = term.Event{}
}

func TestSendAppearsLive(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	marker := "live probe " + time.Now().Format("150405.000")
	if _, err := bob.Send(a.Cur.ID, marker, ""); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "message appears", func() bool {
		for _, p := range a.Cur.Posts {
			if p.Message == marker {
				return true
			}
		}
		return false
	})
}

func TestOtherTeamUnreads(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	a.loadOther()
	pumpUntil(t, a, "other loaded", func() bool { return a.other != nil })
	_ = a.otherBadge()
}

func TestSendEditReplyDelete(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	tag := time.Now().Format("150405.000")
	a.input = []rune("round trip " + tag)
	a.pos = len(a.input)
	a.submit()
	var mine *api.Post
	pumpUntil(t, a, "own message", func() bool {
		for _, p := range a.Cur.Posts {
			if p.Message == "round trip "+tag {
				mine = p
			}
		}
		return mine != nil
	})
	a.editLast()
	if a.editID != mine.ID {
		t.Fatal("editLast did not pick the latest own message")
	}
	a.input = []rune("edited " + tag)
	a.pos = len(a.input)
	a.submit()
	pumpUntil(t, a, "edit applied", func() bool {
		for _, p := range a.Cur.Posts {
			if p.ID == mine.ID && p.Message == "edited "+tag {
				return true
			}
		}
		return false
	})
	a.selPost = mine
	a.selKey(term.Event{Kind: term.KeyEv, Rune: 'r'})
	if a.replyID != mine.ID {
		t.Fatal("reply target not set")
	}
	a.input = []rune("reply " + tag)
	a.pos = len(a.input)
	a.submit()
	pumpUntil(t, a, "reply arrives", func() bool {
		for _, p := range a.Cur.Posts {
			if p.Message == "reply "+tag && p.RootID == mine.ID {
				return true
			}
		}
		return false
	})
	a.selPost = mine
	a.selKey(term.Event{Kind: term.KeyEv, Rune: 'd'})
	a.selKey(term.Event{Kind: term.KeyEv, Rune: 'y'})
	pumpUntil(t, a, "delete applied", func() bool {
		for _, p := range a.Cur.Posts {
			if p.ID == mine.ID {
				return false
			}
		}
		return true
	})
}

func TestSearchOverlay(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	a.runSearch("probe")
	pumpUntil(t, a, "results", func() bool { return a.pick != nil })
	rows, _, _, _ := a.View()
	if len(rows) != a.H {
		t.Fatal("rows")
	}
}

func TestMembersTopicMute(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	a.showMembers()
	pumpUntil(t, a, "members", func() bool { return a.over != nil && strings.Contains(strings.Join(a.over, " "), "alice") })
	a.over = nil
	tag := "topic " + time.Now().Format("150405")
	a.topic(tag)
	pumpUntil(t, a, "topic set", func() bool { return a.Cur.Header == tag })
	a.toggleMute()
	pumpUntil(t, a, "muted", func() bool { return a.Cur.Muted })
	a.toggleMute()
	pumpUntil(t, a, "unmuted", func() bool { return !a.Cur.Muted })
}

func TestLeaveAndJoin(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	cl := a.Cl
	name := "tmp" + time.Now().Format("150405")
	ch := &api.Channel{}
	err := cl.DoForTest("POST", "/channels", map[string]any{"team_id": a.Team.ID, "name": name, "display_name": name, "type": "O"}, ch)
	if err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "new channel appears", func() bool { return chanNamed(a, name) != nil })
	a.open(chanNamed(a, name))
	a.leaveChannel()
	pumpUntil(t, a, "left", func() bool { return chanNamed(a, name) == nil })
	a.joinChannel(name)
	pumpUntil(t, a, "joined again", func() bool { return chanNamed(a, name) != nil })
}

func TestFavoritesShown(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	ch := chanNamed(a, "off-topic")
	if ch == nil {
		t.Skip("no off-topic channel")
	}
	if a.favorite(ch) {
		a.Cur = ch
		a.toggleFavorite()
		pumpUntil(t, a, "unfavorited", func() bool { return !a.favorite(ch) })
	}
	a.Cur = ch
	a.toggleFavorite()
	pumpUntil(t, a, "favorited", func() bool { return a.favorite(ch) })
	if len(a.side) == 0 || a.side[0].text != "Favorites" || a.side[1].ch != ch {
		t.Fatalf("favorites not first: %+v", a.side[:min(3, len(a.side))])
	}
	a.loadChannels(false)
	pumpUntil(t, a, "reload keeps it", func() bool { return a.favorite(ch) && len(a.side) > 1 && a.side[1].ch == ch })
	a.toggleFavorite()
	pumpUntil(t, a, "removed", func() bool { return !a.favorite(ch) })
}

func TestRemembersLastChannel(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	target := chanNamed(a, "off-topic")
	if target == nil || target == a.Cur {
		target = chanNamed(a, "town-square")
	}
	a.open(target)
	b := New(&fakeCon{})
	b.set = store.LoadSettings()
	b.Cl, b.Me, b.Sess = a.Cl, a.Me, a.Sess
	b.NoLive = true
	b.loadAll()
	pumpUntil(t, b, "reopened", func() bool { return b.ready && b.Cur != nil })
	if b.Cur.ID != target.ID {
		t.Fatalf("reopened on %s, want %s", b.Cur.Display, target.Display)
	}
}
