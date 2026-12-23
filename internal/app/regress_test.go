package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tc/internal/api"
	"tc/internal/store"
	"tc/internal/term"
)

func enter(a *App, s string) {
	a.insert([]rune(s))
	a.handle(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
}

func pressKey(a *App, vk int) {
	a.key(term.Event{Kind: term.KeyEv, VK: vk})
}

func ctrlKey(a *App, r rune) {
	a.key(term.Event{Kind: term.KeyEv, Ctrl: true, Rune: r})
}

func TestRegressLateLoginAfterLogout(t *testing.T) {
	privateEnv(t)
	a := New(&fakeCon{})
	a.askServer()
	enter(a, "https://review.invalid")
	entered, release := make(chan struct{}), make(chan struct{})
	revoked := make(chan string, 4)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			close(entered)
			<-release
			res, err := auditResponse(200, "{}")
			res.Header.Set("Token", "fixture")
			return res, err
		case strings.HasSuffix(r.URL.Path, "/me"):
			return auditResponse(200, "{\"id\":\"user\"}")
		case strings.HasSuffix(r.URL.Path, "/logout"):
			revoked <- r.Header.Get("Authorization")
			return auditResponse(401, "{}")
		}
		return auditResponse(200, "[]")
	})
	enter(a, "user")
	enter(a, strings.Repeat("z", 7))
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no initial login")
	}
	enter(a, "/logout")
	<-revoked
	auditWait(t, a)
	close(release)
	auditWait(t, a)
	select {
	case got := <-revoked:
		if got != "Bearer fixture" {
			t.Errorf("the late session was not the one revoked: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Error("the late sign-in was never revoked")
	}
	auditWait(t, a)
	if !a.loggedOut.Load() || store.Load() != nil {
		t.Error("a late sign-in undid the logout")
	}
	if a.Cl.Token() != "" {
		t.Error("the client still holds the late token")
	}
	if a.Quit {
		t.Error("exited before the user saw that the revoke failed")
	}
	if !a.exitOnKey {
		t.Error("a failed revoke was not surfaced")
	}
}

func TestRegressPasswordOffWriteFailure(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	store.Reopen()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "sample", Password: strings.Repeat("x", 8)}
	if err := store.Save(a.Sess); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(os.Getenv("TC_APPDATA"), "tc", "session.bin")
	if err := os.Chmod(p, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0600)
	enter(a, "/set password off")
	if s := store.Load(); s != nil && s.Password != "" {
		t.Error("the password is still readable on disk")
	}
	if strings.Contains(a.flash, "no longer saved") {
		t.Errorf("success was reported after a failed write: %q", a.flash)
	}
	if !strings.Contains(a.flash, "Could not update") {
		t.Errorf("the failure was not reported: %q", a.flash)
	}
	if s, _ := a.sessCopy(); s.Password != "" {
		t.Error("the password is still held in memory")
	}
}

func TestRegressPasswordOffSuccess(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	store.Reopen()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "sample", Password: strings.Repeat("x", 8)}
	if err := store.Save(a.Sess); err != nil {
		t.Fatal(err)
	}
	enter(a, "/set password off")
	if s := store.Load(); s == nil || s.Password != "" || !s.Volatile {
		t.Fatal("opt-out was not saved")
	}
	if !strings.Contains(a.flash, "no longer saved") {
		t.Errorf("unexpected message %q", a.flash)
	}
}

func TestRegressHiddenChannelStaysUnread(t *testing.T) {
	for _, mode := range []string{"thread", "unfocused", "open-cached"} {
		t.Run(mode, func(t *testing.T) {
			a, x, y, requests := reviewNew()
			a.focused = func() bool { return true }
			ch := x
			if mode == "open-cached" {
				ch = y
			}
			ch.Unread, ch.Mentions = 3, 1
			switch mode {
			case "thread":
				a.thr = &thread{root: "root", ch: &Chan{Channel: x.Channel, Loaded: true, All: true}}
			default:
				a.handle(term.Event{Kind: term.FocusEv, Focus: false})
			}
			switch mode {
			case "open-cached":
				a.open(y)
			case "unfocused":
				a.handle(term.Event{Kind: term.MouseEv, Wheel: -1})
			default:
				a.handle(term.Event{Kind: term.KeyEv, VK: term.VKPgDn})
			}
			if ch.Unread != 3 || ch.Mentions != 1 {
				t.Error("the counter was cleared")
			}
			select {
			case path := <-requests:
				t.Errorf("the server was told about a read through %s", path)
			case <-time.After(200 * time.Millisecond):
			}
			a.handle(term.Event{Kind: term.FocusEv, Focus: true})
			if mode == "thread" {
				a.thr = nil
				a.handle(term.Event{Kind: term.MouseEv, Wheel: -1})
			}
			if mode != "open-cached" && ch.Unread != 0 {
				t.Error("the channel was not marked read once it was visible again")
			}
			if mode == "open-cached" && ch.Unread != 0 {
				t.Error("the opened channel was not marked read after focus returned")
			}
		})
	}
}

func TestRegressOpenCachedFocusedMarksRead(t *testing.T) {
	a, _, y, _ := reviewNew()
	a.focused = func() bool { return true }
	y.Unread = 2
	a.open(y)
	if y.Unread != 0 {
		t.Error("a visible cached channel stayed unread")
	}
}

func TestRegressCopyUsesNewestSelection(t *testing.T) {
	a, _, _, _ := reviewNew()
	var got string
	a.copyText = func(s string) bool { got = s; return true }
	a.insert([]rune("draft"))
	ctrlKey(a, 'a')
	a.msgs = []mline{{plain: "visible word", w: 12}}
	px := a.sideWidth() + 1
	a.visStart, a.visPad, a.paneX, a.paneW = 0, 0, px, 70
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, Double: true, X: px + 2, Y: 1})
	a.mouse(term.Event{Kind: term.MouseEv, Button: -1, X: px + 2, Y: 1})
	if a.selText() != "visible" {
		t.Fatal("message word not selected")
	}
	ctrlKey(a, 'c')
	if got != "visible" {
		t.Errorf("copied %q", got)
	}
	a.insert([]rune("!"))
	ctrlKey(a, 'a')
	got = ""
	ctrlKey(a, 'c')
	if got != "draft!" {
		t.Errorf("composer selection copied %q", got)
	}
}

func TestRegressCutKeepsTextWhenClipboardFails(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.copyText = func(string) bool { return false }
	a.insert([]rune("keep me"))
	ctrlKey(a, 'a')
	ctrlKey(a, 'x')
	if string(a.input) != "keep me" {
		t.Errorf("the draft was deleted: %q", string(a.input))
	}
	a.copyText = func(string) bool { return true }
	ctrlKey(a, 'a')
	ctrlKey(a, 'x')
	if len(a.input) != 0 {
		t.Errorf("a successful cut left %q", string(a.input))
	}
}

func TestRegressMovementKeysDropSelection(t *testing.T) {
	for name, vk := range map[string]int{"home": term.VKHome, "end": term.VKEnd, "up": term.VKUp, "down": term.VKDown, "pgup": term.VKPgUp, "pgdn": term.VKPgDn, "left": term.VKLeft, "right": term.VKRight} {
		t.Run(name, func(t *testing.T) {
			a, _, _, _ := reviewNew()
			a.insert([]rune("draft"))
			ctrlKey(a, 'a')
			pressKey(a, vk)
			a.key(term.Event{Kind: term.KeyEv, Rune: 'x'})
			if len(a.input) != 6 || (name != "left" && !strings.Contains(string(a.input), "draft")) {
				t.Errorf("the next character replaced the draft: %q", string(a.input))
			}
		})
	}
}

func TestRegressNewSelectionReplacesOld(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.msgs = []mline{{plain: "visible word", w: 12}}
	px := a.sideWidth() + 1
	a.visStart, a.visPad, a.paneX, a.paneW = 0, 0, px, 70
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: px, Y: 1})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, Move: true, X: px + 5, Y: 1})
	a.mouse(term.Event{Kind: term.MouseEv, Button: -1, X: px + 5, Y: 1})
	a.insert([]rune("draft"))
	ctrlKey(a, 'a')
	if a.selText() != "" && a.inputSelText() == "" {
		t.Error("both selections are active")
	}
	if a.inputSelText() != "draft" {
		t.Errorf("composer selection %q", a.inputSelText())
	}
}

func TestRegressWrapBoundaryCursor(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.W = 12
	a.insert([]rune("abcdefghij1234"))
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2, Y: a.H - 1})
	_, x, y, _ := a.View()
	if a.pos != 10 || x != 2 || y != a.H-1 {
		t.Errorf("click gave offset %d and cursor (%d,%d)", a.pos, x, y)
	}
	a.pos = 14
	_, x, y, _ = a.View()
	if x != 6 || y != a.H-1 {
		t.Errorf("end cursor (%d,%d)", x, y)
	}
	a.pos = 3
	_, x, y, _ = a.View()
	if x != 5 || y != a.H-2 {
		t.Errorf("mid cursor (%d,%d)", x, y)
	}
}

func TestRegressFullWidthLineKeepsCursorInside(t *testing.T) {
	a, _, _, _ := reviewNew()
	a.W = 12
	a.insert([]rune("abcdefghij"))
	rows, x, y, _ := a.View()
	if x >= a.W {
		t.Errorf("cursor column %d is outside width %d", x, a.W)
	}
	if x != 2 || y != a.H-1 {
		t.Errorf("cursor (%d,%d)", x, y)
	}
	if len(rows) != a.H {
		t.Errorf("rows %d", len(rows))
	}
	a.input, a.pos = []rune("abcdefghij\nxy"), 10
	_, x, y, _ = a.View()
	if x >= a.W {
		t.Errorf("cursor column %d is outside width %d before a line break", x, a.W)
	}
	a.pos = 11
	_, x, _, _ = a.View()
	if x != 2 {
		t.Errorf("start of the next line gave column %d", x)
	}
}

func TestRegressEditorKeepsDetachedFileOut(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	p := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	enter(a, "/attach "+p)
	a.insert([]rune("draft"))
	st := stubEditor(a)
	a.externalEdit()
	var out string
	select {
	case out = <-st.path:
	case <-time.After(2 * time.Second):
		t.Fatal("editor did not start")
	}
	pressKey(a, term.VKEsc)
	enter(a, "/detach")
	if len(a.staged) != 0 {
		t.Fatal("detach failed")
	}
	if err := os.WriteFile(out, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	st.release <- struct{}{}
	auditWait(t, a)
	if len(a.staged) != 0 {
		t.Error("the editor result brought the detached file back")
	}
	if string(a.input) != "edited" {
		t.Errorf("the editor text was lost: %q", string(a.input))
	}
}

func TestRegressEditorKeepsCurrentFiles(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	dir := t.TempDir()
	first, second := filepath.Join(dir, "one.txt"), filepath.Join(dir, "two.txt")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	enter(a, "/attach "+first)
	a.insert([]rune("draft"))
	st := stubEditor(a)
	a.externalEdit()
	out := <-st.path
	a.attach(second)
	if err := os.WriteFile(out, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	st.release <- struct{}{}
	auditWait(t, a)
	if len(a.staged) != 2 {
		t.Errorf("attachments changed while the editor was open: %d", len(a.staged))
	}
}

func TestRegressAttachmentSwapIsRefused(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	p := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(p, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	enter(a, "/attach "+p)
	if len(a.staged) != 1 {
		t.Fatal("attach failed")
	}
	when := a.staged[0].mod
	if err := os.WriteFile(p, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	sent := make(chan string, 1)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/files") {
			f, _, err := r.FormFile("files")
			if err != nil {
				return nil, err
			}
			b, _ := io.ReadAll(f)
			f.Close()
			sent <- string(b)
		}
		return auditResponse(403, "{}")
	})
	a.submit()
	auditWait(t, a)
	select {
	case got := <-sent:
		t.Errorf("uploaded %q", got)
	default:
	}
	if !strings.Contains(a.flash, "changed") && len(a.failed) == 0 {
		t.Errorf("the refusal was not explained: %q", a.flash)
	}
}

func TestRegressPasswordOffStopsSilentRenewal(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	store.Reopen()
	a.Sess = &store.Session{Server: "https://review.invalid", Login: "sample", Password: strings.Repeat("q", 7)}
	a.armRenew(a.Cl)
	a.Cl.SetToken("before")
	logins := 0
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			logins++
			res, err := auditResponse(200, "{}")
			res.Header.Set("Token", "after")
			return res, err
		case strings.HasSuffix(r.URL.Path, "/me"):
			if r.Header.Get("Authorization") == "Bearer before" {
				return auditResponse(401, "{}")
			}
			return auditResponse(200, "{\"id\":\"alice\"}")
		}
		return auditResponse(200, "{}")
	})
	enter(a, "/set password off")
	a.insert([]rune("keep this draft"))
	if _, err := a.Cl.Me(); err == nil || logins != 0 {
		t.Fatalf("silent login happened: logins=%d err=%v", logins, err)
	}
	auditWait(t, a)
	if a.prompt == nil || !a.prompt.secret || !strings.Contains(a.prompt.label, "sample") {
		t.Fatal("no password prompt after the session expired")
	}
	if a.input != nil && len(a.input) != 0 {
		t.Error("the draft leaked into the password prompt")
	}
	pressKey(a, term.VKEsc)
	if a.prompt != nil || string(a.input) != "keep this draft" {
		t.Errorf("cancel did not restore the draft: %q", string(a.input))
	}
	a.Cl.Me()
	auditWait(t, a)
	if a.prompt != nil {
		t.Error("the prompt came back without being asked")
	}
	a.askPassword(true)
	if a.prompt == nil {
		t.Fatal("/login did not ask")
	}
	a.insert([]rune(strings.Repeat("n", 8)))
	a.submit()
	auditWait(t, a)
	if logins != 1 {
		t.Errorf("logins=%d", logins)
	}
	if s, _ := a.sessCopy(); s.Token != "after" || s.Password != "" {
		t.Errorf("session after sign-in: token=%q password kept=%t", s.Token, s.Password != "")
	}
	if s := store.Load(); s == nil || s.Token != "after" || s.Password != "" {
		t.Error("the stored session is wrong")
	}
	if string(a.input) != "keep this draft" {
		t.Errorf("draft after sign-in: %q", string(a.input))
	}
}

func TestRegressQuitRemovesEditorFile(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.insert([]rune("private fixture"))
	st := stubEditor(a)
	a.externalEdit()
	path := <-st.path
	if b, err := os.ReadFile(path); err != nil || string(b) != "private fixture" {
		t.Fatal("editor file missing")
	}
	pressKey(a, term.VKEsc)
	enter(a, "/quit")
	if !a.Quit {
		t.Fatal("did not quit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the plaintext draft file survived quitting")
	}
	if len(a.Leftover()) != 0 {
		t.Error("a leftover was reported for a removed file")
	}
	st.release <- struct{}{}
	auditWait(t, a)
}

func TestRegressLogoutRemovesEditorFile(t *testing.T) {
	privateEnv(t)
	a, _, _, _ := reviewNew()
	a.insert([]rune("private fixture"))
	st := stubEditor(a)
	a.externalEdit()
	path := <-st.path
	pressKey(a, term.VKEsc)
	enter(a, "/logout")
	auditWait(t, a)
	if a.Quit {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Error("logout reached exit with the draft file still present")
		}
	}
	st.release <- struct{}{}
	auditWait(t, a)
	a.key(term.Event{Kind: term.KeyEv, Rune: 'x'})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the draft file survived")
	}
}

func TestRegressUnfocusedStillMarksReadOnReturn(t *testing.T) {
	a, x, _, _ := reviewNew()
	a.focused = func() bool { return true }
	a.handle(term.Event{Kind: term.FocusEv, Focus: false})
	a.onPosted(&api.Post{ID: "test", ChannelID: x.ID, UserID: "bob", Message: "one"})
	if x.Unread != 1 {
		t.Fatal("background read")
	}
	a.handle(term.Event{Kind: term.FocusEv, Focus: true})
	if x.Unread != 0 {
		t.Fatal("foreground unread")
	}
}
