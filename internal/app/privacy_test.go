package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"tc/internal/api"
	"tc/internal/store"
	"tc/internal/term"
	"testing"
	"time"
)

type stubbed struct {
	path    chan string
	release chan struct{}
}

func stubEditor(a *App) *stubbed {
	s := &stubbed{path: make(chan string, 1), release: make(chan struct{}, 1)}
	a.runEditor = func(editor, path string) error {
		s.path <- path
		<-s.release
		return nil
	}
	return s
}

func privateEnv(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("TC_APPDATA", d)
	t.Setenv("TEMP", d)
	t.Setenv("TMP", d)
}
func TestPrivacyPasswordPrompt(t *testing.T) {
	privateEnv(t)
	a := New(&fakeCon{})
	a.Sess = &store.Session{Server: "https://review.invalid"}
	st := stubEditor(a)
	a.askLogin()
	a.insert([]rune("sample"))
	a.submit()
	if a.prompt == nil || !a.prompt.secret {
		t.Fatal("test did not reach secret entry")
	}
	sample := "temporary-audit-marker"
	a.insert([]rune(sample))
	a.key(term.Event{Kind: term.KeyEv, Ctrl: true, Rune: 'e'})
	select {
	case path := <-st.path:
		b, err := os.ReadFile(path)
		st.release <- struct{}{}
		auditWait(t, a)
		if err != nil {
			t.Fatal("cannot inspect dummy file")
		}
		t.Errorf("password prompt reached external editor, dummy secret present as plaintext=%t", string(b) == sample)
	case <-time.After(200 * time.Millisecond):
	}
}
func TestPrivacyInFlightRenew(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "sample", Password: strings.Repeat("x", 6)}
	if err := store.Save(a.Sess); err != nil {
		t.Fatal("test session setup failed")
	}
	a.armRenew(a.Cl)
	started := make(chan struct{})
	release := make(chan struct{})
	logstart := make(chan struct{})
	logrelease := make(chan struct{})
	var once sync.Once
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			close(started)
			<-release
			res, err := auditResponse(200, "{}")
			res.Header.Set("Token", "sample")
			return res, err
		}
		once.Do(func() { close(logstart) })
		<-logrelease
		return auditResponse(200, "{}")
	})
	done := make(chan error, 1)
	go func() { done <- a.Cl.Renew() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("renew did not start")
	}
	a.logout()
	select {
	case <-logstart:
	case <-time.After(2 * time.Second):
		t.Fatal("logout did not start")
	}
	removed := store.Load() == nil
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("renew did not finish")
	}
	close(logrelease)
	auditWait(t, a)
	if store.Load() != nil {
		t.Errorf("renewal already running at logout recreated session, removed initially=%t, quitting=%t", removed, a.Quit)
	}
}
func TestPrivacyEditorContext(t *testing.T) {
	privateEnv(t)
	a, x, _, _ := reviewNew()
	a.thr = &thread{root: "thread", ch: &Chan{Channel: x.Channel, Loaded: true}}
	a.replyID = "thread"
	a.insert([]rune("old thread draft"))
	st := stubEditor(a)
	a.externalEdit()
	select {
	case path := <-st.path:
		a.closeThread()
		a.insert([]rune("new top-level text"))
		if err := os.WriteFile(path, []byte("edited reply"), 0600); err != nil {
			t.Fatal(err)
		}
		st.release <- struct{}{}
		auditWait(t, a)
		if string(a.input) != "new top-level text" {
			t.Errorf("background editor replaced the parent channel draft, parent now contains reply=%t, reply target missing=%t", string(a.input) == "edited reply", a.replyID == "")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not start")
	}
}
func TestPrivacyChannelHeader(t *testing.T) {
	a, _, _, _ := reviewNew()
	marker := "sample" + string(rune(27)) + " marker"
	a.Team.DisplayName = marker
	a.side = []sideRow{{head: true, text: marker}}
	rows, _, _, _ := a.View()
	team := strings.Contains(rows[0], marker)
	side := strings.Contains(strings.Join(rows[1:], ""), marker)
	if team || side {
		t.Errorf("unstyled ESC marker preserved in team=%t category=%t", team, side)
	}
}
func TestPrivacyLogoutFailure(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) { return auditResponse(503, "{}") })
	a.logout()
	auditWait(t, a)
	if a.Quit && a.flash == "Signing out..." {
		t.Error("server logout returned 503, client quit without a failure notice")
	}
}
func TestPrivacyThreadJump(t *testing.T) {
	a, x, _, _ := reviewNew()
	a.insert([]rune("channel draft"))
	a.stash()
	a.thr = &thread{root: "thread", ch: &Chan{Channel: x.Channel, Loaded: true}}
	a.takeDraft()
	a.insert([]rune("thread draft"))
	a.key(term.Event{Kind: term.KeyEv, Ctrl: true, VK: term.VKEnd})
	if a.thr == nil && a.replyID == "thread" && string(a.input) == "thread draft" {
		t.Error("Ctrl+End left the thread without restoring the parent draft or clearing reply target")
	}
}
func TestPrivacyHiddenRead(t *testing.T) {
	a, x, _, _ := reviewNew()
	a.thr = &thread{root: "thread", ch: &Chan{Channel: x.Channel, Loaded: true}}
	x.Unread = 1
	x.Mentions = 1
	a.Names["bob"] = "bob"
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		return auditResponse(200, `{"order":["p"],"posts":{"p":{"id":"p","channel_id":"x","user_id":"bob","message":"outside the thread"}}}`)
	})
	a.loadPosts(x)
	auditWait(t, a)
	if x.Unread == 0 && x.Mentions == 0 {
		t.Error("refresh acknowledged unseen channel post while a thread was open")
	}
}

func TestPrivacyLogoutTeamSwitch(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "sample", Password: strings.Repeat("x", 6)}
	if err := store.Save(a.Sess); err != nil {
		t.Fatal("test session setup failed")
	}
	a.Teams = []api.Team{{ID: "other", Name: "other"}}
	started, release := make(chan struct{}), make(chan struct{})
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/logout") {
			close(started)
			<-release
			return auditResponse(200, "{}")
		}
		return auditResponse(200, "[]")
	})
	a.command("/logout")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("expected logout request")
	}
	removed := store.Load() == nil
	a.insert([]rune("/team other"))
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	close(release)
	for !a.Quit {
		auditWait(t, a)
	}
	if store.Load() != nil {
		t.Errorf("team switch during logout recreated the saved session, initially removed=%t", removed)
	}
}
func TestPrivacyFileChanged(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.Names["alice"] = "alice"
	name := filepath.Join(t.TempDir(), "attachment.txt")
	if err := os.WriteFile(name, []byte("selected"), 0600); err != nil {
		t.Fatal("fixture setup failed")
	}
	a.command("/attach " + name)
	if err := os.WriteFile(name, []byte("changed contents since selection"), 0600); err != nil {
		t.Fatal("could not update fixture")
	}
	changed := make(chan bool, 1)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/files") {
			f, _, err := r.FormFile("files")
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				return nil, err
			}
			changed <- string(b) == "changed contents since selection"
			return auditResponse(201, `{"file_infos":[{"id":"f"}]}`)
		}
		return auditResponse(201, `{"id":"sent","channel_id":"x","user_id":"alice"}`)
	})
	a.submit()
	if a.uploading {
		auditWait(t, a)
	}
	select {
	case yes := <-changed:
		if yes {
			t.Error("file contents changed after staging and the new bytes were sent without reconfirmation")
		}
	default:
	}
}
