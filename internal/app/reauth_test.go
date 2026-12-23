package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"tc/internal/api"
	"tc/internal/store"
	"tc/internal/term"
)

func reauthApp(t *testing.T) (*App, *Chan, *Chan) {
	t.Helper()
	privateEnv(t)
	a, x, y, _ := reviewNew()
	a.NoLive = true
	a.focused = func() bool { return true }
	a.Sess = &store.Session{Server: a.Cl.Base, Login: "alice", Volatile: true}
	a.Cl.SetToken("old")
	a.armRenew(a.Cl)
	a.Chans = []*Chan{x, y}
	x.Display = "first"
	y.Display = "second"
	a.side = []sideRow{{ch: x}, {ch: y}}
	return a, x, y
}

func reauthPump(t *testing.T, a *App, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for !cond() {
		select {
		case f := <-a.Tasks:
			f()
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func reauthExpire(t *testing.T, a *App, deleted chan bool) func() {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/typing") {
			close(started)
			<-release
		}
		if r.Method == "DELETE" && deleted != nil {
			deleted <- true
		}
		return auditResponse(401, "{}")
	})
	a.set.Typing = true
	a.handle(term.Event{Kind: term.KeyEv, Rune: 'x'})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no request in flight")
	}
	pressKey(a, term.VKEsc)
	return func() {
		close(release)
		reauthPump(t, a, "the password prompt", func() bool { return a.prompt != nil })
		if !a.prompt.secret {
			t.Fatal("the prompt is not masked")
		}
	}
}

func TestReauthPromptTakesKeysBeforeSwitcher(t *testing.T) {
	a, _, _ := reauthApp(t)
	expire := reauthExpire(t, a, nil)
	ctrlKey(a, 'g')
	if a.pick == nil {
		t.Fatal("switcher missing")
	}
	expire()
	if a.pick != nil {
		t.Error("the switcher stayed open under the password prompt")
	}
	word := "sampletext"
	for _, r := range word {
		a.handle(term.Event{Kind: term.KeyEv, Rune: r})
	}
	rows, _, _, _ := a.View()
	if strings.Contains(strings.Join(rows, "\n"), word) {
		t.Error("typed text is visible")
	}
	if string(a.input) != word {
		t.Errorf("the prompt received %q", string(a.input))
	}
}

func TestReauthPromptTakesKeysBeforeEmojiPicker(t *testing.T) {
	a, _, _ := reauthApp(t)
	expire := reauthExpire(t, a, nil)
	a.key(term.Event{Kind: term.KeyEv, Alt: true, Rune: 'e'})
	if a.pick == nil {
		t.Fatal("emoji picker missing")
	}
	expire()
	if a.pick != nil {
		t.Error("the picker stayed open under the password prompt")
	}
	a.showPicker(listPicker("late", nil))
	if a.pick != nil {
		t.Error("a late result opened a picker over the prompt")
	}
	for _, r := range "smile" {
		a.handle(term.Event{Kind: term.KeyEv, Rune: r})
	}
	rows, _, _, _ := a.View()
	if strings.Contains(strings.Join(rows, "\n"), "smile") || string(a.input) != "smile" {
		t.Error("typing did not go to the masked prompt")
	}
}

func TestReauthPromptCancelsPendingDelete(t *testing.T) {
	a, x, _ := reauthApp(t)
	deleted := make(chan bool, 1)
	expire := reauthExpire(t, a, deleted)
	x.Posts = []*api.Post{{ID: "p", ChannelID: x.ID, UserID: a.Me.ID, Message: "fixture"}}
	a.handle(term.Event{Kind: term.KeyEv, Ctrl: true, VK: term.VKUp})
	a.handle(term.Event{Kind: term.KeyEv, Rune: 'd'})
	if a.confirm == nil {
		t.Fatal("confirmation missing")
	}
	expire()
	if a.confirm != nil {
		t.Error("the confirmation survived")
	}
	a.handle(term.Event{Kind: term.KeyEv, Rune: 'y'})
	select {
	case <-deleted:
		t.Error("a password keystroke deleted a message")
	case <-time.After(150 * time.Millisecond):
	}
	if string(a.input) != "y" {
		t.Errorf("the prompt received %q", string(a.input))
	}
	a.handle(term.Event{Kind: term.KeyEv, Ctrl: true, VK: term.VKUp})
	if a.selPost != nil {
		t.Error("a message was selected under the prompt")
	}
}

func TestReauthPromptKeepsSecretApartFromDrafts(t *testing.T) {
	a, _, y := reauthApp(t)
	draftText := "unsent draft"
	a.drafts[y.ID] = draft{key: y.ID, text: []rune(draftText), pos: len(draftText)}
	started, release := make(chan struct{}), make(chan struct{})
	sent := make(chan string, 2)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/username/bob"):
			return auditResponse(200, "{\"id\":\"bob\"}")
		case strings.HasSuffix(r.URL.Path, "/channels/direct"):
			close(started)
			<-release
			return auditResponse(200, "{\"id\":\"y\"}")
		case strings.HasSuffix(r.URL.Path, "/login"):
			var b map[string]string
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
				return nil, err
			}
			sent <- b["password"]
			return auditResponse(401, "{}")
		}
		return auditResponse(200, "{}")
	})
	enter(a, "/dm bob")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no pending navigation")
	}
	a.insert([]rune("first draft"))
	a.askPassword(true)
	if a.prompt == nil {
		t.Fatal("no prompt")
	}
	a.insert([]rune("sample"))
	close(release)
	reauthPump(t, a, "the conversation change", func() bool { return a.Cur == y })
	if string(a.input) != "sample" {
		t.Errorf("the prompt buffer was replaced: %q", string(a.input))
	}
	pressKey(a, term.VKEnter)
	select {
	case got := <-sent:
		if got != "sample" {
			t.Errorf("the login request carried %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no login request")
	}
	if kept := a.drafts[a.byID["x"].ID]; string(kept.text) != "first draft" {
		t.Errorf("the first conversation lost its draft: %q", string(kept.text))
	}
	reauthPump(t, a, "the failed login", func() bool { return a.prompt != nil })
	pressKey(a, term.VKEsc)
	if string(a.input) != draftText {
		t.Errorf("the second conversation draft was not restored: %q", string(a.input))
	}
}

func TestReauthPromptHoldsReadMarks(t *testing.T) {
	a, x, _ := reauthApp(t)
	viewed := make(chan bool, 4)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/view") {
			viewed <- true
		}
		return auditResponse(200, "{}")
	})
	x.Posts = []*api.Post{{ID: "o", ChannelID: x.ID, UserID: "bob", Message: "older", CreateAt: 1}}
	a.scroll = 3
	a.askPassword(true)
	if a.prompt == nil {
		t.Fatal("no prompt")
	}
	a.onPostedAs(&api.Post{ID: "n", ChannelID: x.ID, UserID: "bob", Message: "unseenfixture", CreateAt: 99}, true, true)
	a.View()
	if a.scroll != 4 {
		t.Errorf("the scroll position was reset to %d", a.scroll)
	}
	select {
	case <-viewed:
		t.Error("the server was told a hidden message was read")
	case <-time.After(150 * time.Millisecond):
	}
	if x.Unread != 1 || x.Mentions != 1 {
		t.Errorf("counters %d/%d", x.Unread, x.Mentions)
	}
	pressKey(a, term.VKEsc)
	a.scroll = 0
	a.ackIfVisible()
	if x.Unread != 0 {
		t.Error("the message stayed unread after the prompt closed")
	}
	select {
	case <-viewed:
	case <-time.After(time.Second):
		t.Error("the read was never reported after the prompt closed")
	}
}

func TestLogoutWaitsForRenewalAndRevokesIt(t *testing.T) {
	a, _, _ := reauthApp(t)
	a.Sess.Volatile = false
	a.Sess.Password = strings.Repeat("z", 7)
	started, release := make(chan struct{}), make(chan struct{})
	revoked := make(chan string, 4)
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			close(started)
			<-release
			res, err := auditResponse(200, "{}")
			res.Header.Set("Token", "renewed")
			return res, err
		case strings.HasSuffix(r.URL.Path, "/logout"):
			revoked <- r.Header.Get("Authorization")
		}
		return auditResponse(200, "{}")
	})
	done := make(chan error, 1)
	go func() { done <- a.Cl.Renew() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("renewal missing")
	}
	enter(a, "/logout")
	reauthPump(t, a, "the logout answer", func() bool { return a.quitIdle })
	if a.Quit {
		t.Fatal("exited with a renewal still pending")
	}
	close(release)
	<-done
	reauthPump(t, a, "the exit", func() bool { return a.Quit })
	var seen []string
	for len(revoked) > 0 {
		seen = append(seen, <-revoked)
	}
	if len(seen) != 2 || seen[1] != "Bearer renewed" {
		t.Errorf("revoked %v", seen)
	}
	if store.Load() != nil {
		t.Error("the session came back")
	}
}

func TestLogoutWaitIsBounded(t *testing.T) {
	a, _, _ := reauthApp(t)
	a.Sess.Volatile = false
	a.Sess.Password = strings.Repeat("z", 7)
	started, release := make(chan struct{}), make(chan struct{})
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			close(started)
			<-release
			return auditResponse(401, "{}")
		}
		return auditResponse(200, "{}")
	})
	defer close(release)
	go func() { _ = a.Cl.Renew() }()
	<-started
	enter(a, "/logout")
	reauthPump(t, a, "the logout answer", func() bool { return a.quitIdle })
	if a.grace.IsZero() {
		t.Fatal("no time limit was set")
	}
	a.graceExpired(a.grace.Add(-time.Second))
	if a.exitOnKey || a.Quit {
		t.Fatal("gave up early")
	}
	a.graceExpired(a.grace.Add(time.Second))
	if !a.exitOnKey || !strings.Contains(a.flash, "Press any key") {
		t.Errorf("no warning after the limit: %q", a.flash)
	}
	if a.Quit {
		t.Fatal("exited without a key")
	}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'x'})
	if !a.Quit {
		t.Error("a key did not exit after the limit")
	}
}

func TestLogoutKeepsFailedRevokeVisible(t *testing.T) {
	a, _, _ := reauthApp(t)
	loginStarted, releaseLogin := make(chan struct{}), make(chan struct{})
	logoutStarted, releaseLogout := make(chan struct{}), make(chan struct{})
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			close(loginStarted)
			<-releaseLogin
			res, err := auditResponse(200, "{}")
			res.Header.Set("Token", "new")
			return res, err
		case strings.HasSuffix(r.URL.Path, "/logout"):
			if r.Header.Get("Authorization") == "Bearer new" {
				return auditResponse(503, "{}")
			}
			close(logoutStarted)
			<-releaseLogout
			return auditResponse(200, "{}")
		case strings.HasSuffix(r.URL.Path, "/me"):
			return auditResponse(200, "{\"id\":\"alice\"}")
		}
		return auditResponse(200, "{}")
	})
	a.askPassword(true)
	enter(a, strings.Repeat("z", 7))
	<-loginStarted
	enter(a, "/logout")
	<-logoutStarted
	close(releaseLogin)
	reauthPump(t, a, "the failed revoke", func() bool { return a.exitOnKey })
	if a.Quit {
		t.Fatal("exited before the warning was seen")
	}
	warning := a.flash
	close(releaseLogout)
	reauthPump(t, a, "the logout answer", func() bool { return !a.busy() })
	for i := 0; i < 3; i++ {
		select {
		case f := <-a.Tasks:
			f()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if a.Quit {
		t.Error("a later success forced exit past the warning")
	}
	if a.flash != warning {
		t.Errorf("the warning was replaced: %q", a.flash)
	}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'x'})
	if !a.Quit {
		t.Error("a key did not exit")
	}
}

func TestLoginCommandCompletes(t *testing.T) {
	a, _, _ := reauthApp(t)
	a.insert([]rune("/logi"))
	pressKey(a, term.VKTab)
	if string(a.input) != "/login" {
		t.Errorf("completed to %q", string(a.input))
	}
	a.input, a.pos, a.comp = nil, 0, nil
	a.insert([]rune("/log"))
	pressKey(a, term.VKTab)
	first := string(a.input)
	pressKey(a, term.VKTab)
	second := string(a.input)
	if !(first == "/login" && second == "/logout") && !(first == "/logout" && second == "/login") {
		t.Errorf("/log offered %q then %q", first, second)
	}
}
