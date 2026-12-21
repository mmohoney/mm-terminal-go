package app

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"tc/internal/api"
	"tc/internal/store"
	"tc/internal/term"
	"testing"
	"time"
)

type reviewTransport func(*http.Request) (*http.Response, error)

func (rt reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }
func reviewNew() (*App, *Chan, *Chan, chan string) {
	a := New(&fakeCon{})
	a.Me = api.User{ID: "alice", Username: "alice"}
	a.Names["bob"] = "bob"
	a.Cl = api.New("https://review.invalid")
	requests := make(chan string, 16)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		if r.URL.Path == "/api/v4/posts" {
			code = 403
		}
		requests <- r.URL.Path
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	x := &Chan{Channel: api.Channel{ID: "x"}, Loaded: true, All: true}
	y := &Chan{Channel: api.Channel{ID: "y"}, Loaded: true, All: true}
	a.byID["x"], a.byID["y"] = x, y
	a.Cur = x
	return a, x, y, requests
}

func auditResponse(code int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}
func auditWait(t *testing.T, a *App) {
	t.Helper()
	select {
	case f := <-a.Tasks:
		f()
	case <-time.After(2 * time.Second):
		t.Fatal("missing result")
	}
}
func TestAuditAttachment(t *testing.T) {
	a, x, y, _ := reviewNew()
	a.Names["alice"] = "alice"
	sent := make(chan map[string]any, 1)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v4/files":
			if err := r.ParseMultipartForm(8192); err != nil {
				return nil, err
			}
			return auditResponse(201, `{"file_infos":[{"id":"f"}]}`)
		case "/api/v4/posts":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			sent <- b
			return auditResponse(201, `{"id":"test","user_id":"alice","channel_id":"y"}`)
		default:
			return auditResponse(200, "{}")
		}
	})
	path := filepath.Join(t.TempDir(), "example.txt")
	if err := os.WriteFile(path, []byte("test fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a.command("/attach " + path)
	a.open(y)
	a.insert([]rune("for y"))
	a.submit()
	auditWait(t, a)
	select {
	case b := <-sent:
		if ids, ok := b["file_ids"].([]any); ok && len(ids) > 0 {
			t.Errorf("file staged in %s reached %s", x.ID, b["channel_id"])
		}
	default:
		t.Fatal("no request")
	}
}
func TestAuditFailureSameChannel(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.replyID = "parent"
	a.insert([]rune("reply for parent"))
	a.submit()
	a.insert([]rune("new top-level draft"))
	auditWait(t, a)
	if string(a.input) != "new top-level draft" {
		t.Errorf("new draft changed to %q", string(a.input))
	}
}
func TestAuditSwitchSame(t *testing.T) {
	a, x, _, _ := reviewNew()
	a.side = []sideRow{{ch: x}}
	a.insert([]rune("unsent"))
	a.openSwitcher()
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	if string(a.input) != "unsent" {
		t.Fatalf("draft lost after reselect")
	}
}
func TestAuditThreadRead(t *testing.T) {
	a, x, _, requests := reviewNew()
	a.thr = &thread{root: "other-thread", ch: &Chan{Channel: x.Channel, Loaded: true}}
	a.onPosted(&api.Post{UserID: "bob", ID: "post", ChannelID: "x", CreateAt: 30, Message: "@alice unrelated post"})
	select {
	case path := <-requests:
		t.Errorf("unseen post in another thread was acknowledged via %s", path)
	case <-time.After(150 * time.Millisecond):
		if x.Mentions != 1 || x.Unread != 1 {
			t.Error("unseen mention was not counted")
		}
	}
}
func TestAuditDuplicate(t *testing.T) {
	a, x, _, _ := reviewNew()
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		return auditResponse(200, `[{"id":"alice","username":"alice"}]`)
	})
	p := api.Post{ID: "p", ChannelID: "x", UserID: "alice", Message: "one"}
	q := p
	a.onPosted(&p)
	a.onPosted(&q)
	timer := time.After(150 * time.Millisecond)
loop:
	for {
		select {
		case f := <-a.Tasks:
			f()
		case <-timer:
			break loop
		}
	}
	if len(x.Posts) != 1 {
		t.Fatalf("one post id, displayed %d times", len(x.Posts))
	}
}
func TestAuditDMFocus(t *testing.T) {
	a, _, y, _ := reviewNew()
	a.byID["dm"] = &Chan{Channel: api.Channel{ID: "dm", Type: "D"}, Loaded: true}
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/bob") {
			return auditResponse(200, `{"id":"bob"}`)
		}
		return auditResponse(200, `{"id":"dm"}`)
	})
	a.openDM("bob")
	a.open(y)
	auditWait(t, a)
	if a.Cur != y {
		t.Errorf("delayed /dm moved focus from %s to %s", y.ID, a.Cur.ID)
	}
}
func TestAuditAuthLogout(t *testing.T) {
	t.Setenv("TC_APPDATA", t.TempDir())
	a, _, _, _ := reviewNew()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "test", Password: strings.Repeat("x", 6)}
	a.armRenew(a.Cl)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			resp, err := auditResponse(200, "{}")
			resp.Header.Set("Token", "fake")
			return resp, err
		}
		return auditResponse(401, "{}")
	})
	_ = a.Cl.Logout()
	if a.Cl.Token() != "" || store.Load() != nil {
		t.Error("logout renewed the session")
	}
}
func TestAuditTerminalBoundary(t *testing.T) {
	a, x, _, _ := reviewNew()
	p := &api.Post{ID: "p", ChannelID: "x", UserID: "bob", Message: "ordinary" + string(rune(27)) + " marker"}
	x.Posts = []*api.Post{p}
	lines := a.build(x, 90)
	clean := true
	for _, l := range lines {
		if strings.Contains(l.plain, string(rune(27))) {
			clean = false
		}
	}
	a.showPosts("Search", &api.PostList{Order: []string{"p"}, Posts: map[string]*api.Post{"p": p}})
	rows, _, _, _ := a.View()
	if !clean || strings.Contains(strings.Join(rows, ""), p.Message) {
		t.Error("untrusted control reached terminal text")
	}
}
func TestAuditHistoryWindow(t *testing.T) {
	a, x, _, _ := reviewNew()
	x.Unread = 95
	x.All = false
	var posts []*api.Post
	for i := 36; i <= 95; i++ {
		posts = append(posts, &api.Post{ID: itoa(i), UserID: "bob", CreateAt: int64(i), Message: "item"})
	}
	x.Posts = posts
	a.setMark(x, posts)
	a.markRead(x)
	a.jumpFirstUnread()
	if x.MarkAt == 35 && x.Unread == 0 && !x.Loading {
		t.Error("unread boundary clipped and acknowledged")
	}
}
func TestAuditTinyTerminal(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.H = 2
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("two-row viewport panicked: %v", r)
		}
	}()
	a.View()
}
func TestAuditSelection(t *testing.T) {
	a, x, y, requests := reviewNew()
	a.side = []sideRow{{ch: x}, {ch: y}}
	a.selPost = &api.Post{ID: "own", UserID: "alice", ChannelID: "x"}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'd'})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 1, Y: 2})
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	for i := 0; i < 2; i++ {
		select {
		case path := <-requests:
			if strings.HasSuffix(path, "/own") {
				t.Errorf("Enter in %s still deleted selected post from x", a.Cur.ID)
				return
			}
		case <-time.After(time.Second):
			return
		}
	}
}
func TestAuditCancelUpload(t *testing.T) {
	a, _, _, _ := reviewNew()
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	resume := make(chan struct{})
	sent := make(chan bool, 1)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/files") {
			return auditResponse(201, `{"file_infos":[{"id":"f"}]}`)
		}
		close(started)
		<-resume
		sent <- r.Context().Err() != nil
		return auditResponse(201, `{"id":"sent","channel_id":"x","user_id":"alice"}`)
	})
	a.Names["alice"] = "alice"
	a.command("/attach " + path)
	a.submit()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no final request")
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEsc})
	close(resume)
	auditWait(t, a)
	if !(<-sent) {
		t.Error("Esc was offered, but final post request was not cancelled")
	}
}
func TestAuditSilentReconnect(t *testing.T) {
	a, x, y, _ := reviewNew()
	a.ready = true
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels"):
			return auditResponse(200, `[{"id":"x","type":"O"},{"id":"y","type":"O","total_msg_count":1}]`)
		case strings.HasSuffix(r.URL.Path, "/members"):
			return auditResponse(200, `[{"channel_id":"x"},{"channel_id":"y"}]`)
		default:
			return auditResponse(200, "{}")
		}
	})
	a.resync()
	auditWait(t, a)
	auditWait(t, a)
	t.Logf("after resync of %s, y unread=%d cached posts=%d loaded=%t", x.ID, y.Unread, len(y.Posts), y.Loaded)
	a.open(y)
	if y.Unread == 0 && len(y.Posts) == 0 && !y.Loading {
		t.Error("missed message acknowledged from stale cache")
	}
}
