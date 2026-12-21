package app

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"tc/internal/api"
	"tc/internal/term"
)

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

func TestViewShowsSidebarAndMessages(t *testing.T) {
	a := New(&fakeCon{})
	a.Me = api.User{ID: "me", Username: "alice"}
	a.Names["u2"] = "bob"
	a.Team = api.Team{DisplayName: "Test Team"}
	ch := &Chan{Channel: api.Channel{ID: "c1", Type: "O"}, Display: "town-square", Loaded: true, Unread: 2}
	ch.Posts = []*api.Post{{ID: "p1", UserID: "u2", Message: "hello **world** @alice", CreateAt: time.Now().UnixMilli()}}
	a.Chans = []*Chan{ch}
	a.byID["c1"] = ch
	a.Cur = ch
	a.sortSide()
	rows, _, _, _ := a.View()
	var all []string
	for _, r := range rows {
		all = append(all, ansi.ReplaceAllString(r, ""))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"Test Team", "town-square", "bob", "hello world @alice", "Channels"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if len(rows) != a.H {
		t.Fatalf("rows %d want %d", len(rows), a.H)
	}
}

func TestHelpLayout(t *testing.T) {
	a := New(&fakeCon{})
	a.openOver(helpText)
	rows, _, _, _ := a.View()
	var all []string
	for _, r := range rows {
		all = append(all, ansi.ReplaceAllString(r, ""))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{" Keys", "    Enter                   send the message"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	a.scroll = 0
	rows, _, _, _ = a.View()
	if !strings.Contains(ansi.ReplaceAllString(strings.Join(rows, "\n"), ""), "/dm name") {
		t.Error("end of help not reachable")
	}
	if !strings.Contains(strings.Join(rows, ""), "\x1b[1;38;5;81m") {
		t.Error("keys are not highlighted")
	}
}

func TestWheelUpShowsOlder(t *testing.T) {
	a := New(&fakeCon{})
	a.Cur = &Chan{Channel: api.Channel{ID: "c"}, Display: "x", Loaded: true, All: true}
	a.mouse(term.Event{Kind: term.MouseEv, Wheel: 1})
	if a.scroll <= 0 {
		t.Fatalf("wheel up should move toward older messages, scroll=%d", a.scroll)
	}
	a.mouse(term.Event{Kind: term.MouseEv, Wheel: -1})
	if a.scroll != 0 {
		t.Fatalf("wheel down should return, scroll=%d", a.scroll)
	}
}
