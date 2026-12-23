package app

import (
	"net/http"
	"strings"
	"testing"

	"tc/internal/api"
	"tc/internal/term"
)

func TestTinyHeightsNeverPanic(t *testing.T) {
	for h := 1; h <= 8; h++ {
		for _, w := range []int{1, 5, 20, 80} {
			a, x, _ := bare()
			a.open(x)
			a.H, a.W = h, w
			a.input = []rune("one\ntwo\nthree\nfour\nfive\nsix\nseven")
			a.pos = len(a.input)
			a.View()
			a.openOver(helpText)
			a.View()
			a.over = nil
			a.prompt = &prompt{label: "Password: ", secret: true}
			a.View()
			a.prompt = nil
			a.openSwitcher()
			a.View()
		}
	}
}

func TestFailedItemsKeptApartAndRecoverable(t *testing.T) {
	a, x, y := bare()
	a.open(x)
	a.input, a.pos = []rune("typing now"), 10
	a.restore(x, draft{text: []rune("old reply"), reply: "root9", key: "x"}, false, "rejected")
	if string(a.input) != "typing now" || len(a.failed) != 1 {
		t.Fatalf("input=%q failed=%d", string(a.input), len(a.failed))
	}
	a.restore(y, draft{text: []rune("maybe sent"), key: "y"}, true, "timeout")
	if len(a.failed) != 2 || !a.failed[1].uncertain {
		t.Fatal("uncertain delivery must wait for an explicit choice")
	}
	a.recoverFailed()
	if string(a.input) != "typing now" {
		t.Fatal("recover must not overwrite what is being typed")
	}
	a.input, a.pos = nil, 0
	a.recoverFailed()
	if string(a.input) != "old reply" || a.replyID != "root9" || len(a.failed) != 1 {
		t.Fatalf("recover: %q %q %d", string(a.input), a.replyID, len(a.failed))
	}
	a.discardFailed()
	if len(a.failed) != 0 {
		t.Fatal("discard")
	}
}

func TestDeleteNeedsYAndDiesOnNavigation(t *testing.T) {
	a, x, y := bare()
	a.side = []sideRow{{ch: x}, {ch: y}}
	a.open(x)
	x.Posts = []*api.Post{{ID: "own", UserID: "me", ChannelID: "x", Message: "m", CreateAt: 1}}
	a.selPost = x.Posts[0]
	a.key(term.Event{Kind: term.KeyEv, Rune: 'd'})
	if a.confirm == nil {
		t.Fatal("no confirmation")
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	if a.confirm != nil {
		t.Fatal("Enter must cancel, only y deletes")
	}
	a.selPost = x.Posts[0]
	a.key(term.Event{Kind: term.KeyEv, Rune: 'd'})
	a.open(y)
	if a.confirm != nil {
		t.Fatal("navigation must cancel the pending delete")
	}
}

func TestLogoutStopsRenewal(t *testing.T) {
	t.Setenv("TC_APPDATA", t.TempDir())
	a, _, _ := bare()
	a.Cl.HTTP.Transport = reviewTransport(func(r *http.Request) (*http.Response, error) {
		return auditResponse(401, "{}")
	})
	a.armRenew(a.Cl)
	a.logout()
	if !a.loggedOut.Load() {
		t.Fatal("not marked signed out")
	}
	if a.Cl.Renew() == nil {
		t.Fatal("renewal must be refused after sign-out")
	}
}

func TestFocusEventsDecideUnread(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.Names["bob"] = "bob"
	a.focused = func() bool { return true }
	a.handle(term.Event{Kind: term.FocusEv, Focus: false})
	a.onPosted(&api.Post{ID: "f1", UserID: "bob", ChannelID: "x", Message: "away", CreateAt: 9})
	for len(a.Tasks) > 0 {
		(<-a.Tasks)()
	}
	if x.Unread != 1 {
		t.Fatalf("a focus-lost event must keep the message unread, unread=%d", x.Unread)
	}
	a.handle(term.Event{Kind: term.FocusEv, Focus: true})
	if x.Unread != 0 {
		t.Fatal("focus returning must clear it")
	}
}

func TestUnreadCountsWhileUnfocused(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.Names["bob"] = "bob"
	focus := false
	a.focused = func() bool { return focus }
	a.onPosted(&api.Post{ID: "u1", UserID: "bob", ChannelID: "x", Message: "hello", CreateAt: 9})
	for len(a.Tasks) > 0 {
		(<-a.Tasks)()
	}
	if x.Unread != 1 || a.unreadTotal() != 1 {
		t.Fatalf("unfocused window must keep the message unread: unread=%d total=%d", x.Unread, a.unreadTotal())
	}
	focus = true
	a.handle(term.Event{Kind: term.FocusEv, Focus: true})
	if x.Unread != 0 || a.unreadTotal() != 0 {
		t.Fatalf("regaining focus should clear it: unread=%d", x.Unread)
	}
	a.onPosted(&api.Post{ID: "u2", UserID: "bob", ChannelID: "x", Message: "again", CreateAt: 10})
	for len(a.Tasks) > 0 {
		(<-a.Tasks)()
	}
	if x.Unread != 0 {
		t.Fatal("a focused window at the bottom reads new messages at once")
	}
}

func TestClickPlacesCursor(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	click := func(col, row int) {
		a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: col, Y: a.H - a.inputHeight() + row})
	}
	a.input = []rune("hello wrnog world")
	a.pos = len(a.input)
	click(2+9, 0)
	if a.pos != 9 {
		t.Fatalf("pos=%d want 9", a.pos)
	}
	click(0, 0)
	if a.pos != 0 {
		t.Fatalf("left margin should go to the start, pos=%d", a.pos)
	}
	click(90, 0)
	if a.pos != len(a.input) {
		t.Fatalf("past the end should go to the end, pos=%d", a.pos)
	}
	a.input = []rune("first line\nsecond line")
	a.pos = len(a.input)
	click(2+3, 0)
	if a.pos != 3 {
		t.Fatalf("multiline first row: %d", a.pos)
	}
	click(2+3, 1)
	if a.pos != len("first line\n")+3 {
		t.Fatalf("multiline second row: %d", a.pos)
	}
	a.W = 22
	a.input = []rune(strings.Repeat("abcdefghij", 5))
	a.pos = len(a.input)
	ih := a.inputHeight()
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 5, Y: a.H - ih})
	if a.pos < 5 || a.pos > 45 {
		t.Fatalf("wrapped click: %d", a.pos)
	}
	a.input = []rune("typed 日本語 text")
	a.W = 100
	a.pos = 0
	click(2+8, 0)
	if string(a.input[a.pos:a.pos+1]) != "本" {
		t.Fatalf("wide characters: pos=%d", a.pos)
	}
}

func TestDoubleClickSelectsWord(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.input = []rune("hello wrnog world")
	a.pos = len(a.input)
	row := a.H - a.inputHeight()
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 8, Y: row})
	a.mouse(term.Event{Kind: term.MouseEv, Button: -1, X: 2 + 8, Y: row})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 8, Y: row})
	if got := a.inputSelText(); got != "wrnog" {
		t.Fatalf("selected %q", got)
	}
	rows, _, _, _ := a.View()
	if !strings.Contains(rows[a.H-1], "\x1b[7mwrnog\x1b[0m") {
		t.Fatalf("selection not drawn: %q", rows[a.H-1])
	}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'w'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'r'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'o'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'n'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'g'})
	if string(a.input) != "hello wrong world" || a.inputSelText() != "" {
		t.Fatalf("typing should replace the selection: %q", string(a.input))
	}
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 2, Y: row})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 2, Y: row})
	if a.inputSelText() != "hello" {
		t.Fatalf("selected %q", a.inputSelText())
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKBack})
	if string(a.input) != " wrong world" || a.pos != 0 {
		t.Fatalf("backspace should delete the selection: %q pos=%d", string(a.input), a.pos)
	}
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 40, Y: row})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: 2 + 40, Y: row})
	if a.inputSelText() != "world" && a.inputSelText() != "" {
		t.Fatalf("unexpected %q", a.inputSelText())
	}
}

func TestDoubleClickSelectsWordInMessages(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.msgs = []mline{{plain: "  hello brave world", w: 19}}
	px := a.sideWidth() + 1
	a.visStart, a.visPad, a.paneX, a.paneW = 0, 0, px, 70
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: px + 10, Y: 1})
	a.mouse(term.Event{Kind: term.MouseEv, Button: -1, X: px + 10, Y: 1})
	a.mouse(term.Event{Kind: term.MouseEv, Button: 1, X: px + 10, Y: 1})
	if got := a.selText(); got != "brave" {
		t.Fatalf("selected %q", got)
	}
}

func TestCtrlASelectsAll(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.input = []rune("one two\nthree")
	a.pos = 3
	a.key(term.Event{Kind: term.KeyEv, Ctrl: true, Rune: 'a'})
	if a.inputSelText() != "one two\nthree" {
		t.Fatalf("selected %q", a.inputSelText())
	}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'x'})
	if string(a.input) != "x" {
		t.Fatalf("typing should replace everything: %q", string(a.input))
	}
}
