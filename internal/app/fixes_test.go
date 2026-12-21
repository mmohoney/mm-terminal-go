package app

import (
	"testing"

	"tc/internal/api"
	"tc/internal/term"
)

func bare() (*App, *Chan, *Chan) {
	a := New(&fakeCon{})
	a.Me = api.User{ID: "me", Username: "alice"}
	a.Cl = api.New("http://127.0.0.1:1")
	x := &Chan{Channel: api.Channel{ID: "x", Type: "O"}, Display: "x", Loaded: true}
	y := &Chan{Channel: api.Channel{ID: "y", Type: "O"}, Display: "y", Loaded: true}
	a.Chans = []*Chan{x, y}
	a.byID = map[string]*Chan{"x": x, "y": y}
	return a, x, y
}

func TestFailedSendDoesNotReplaceNewerDraft(t *testing.T) {
	a, x, y := bare()
	a.open(x)
	a.open(y)
	a.input, a.pos = []rune("newer"), 5
	a.restore(x, draft{text: []rune("failed"), pos: 6, reply: "root1"}, false, "")
	if string(a.input) != "newer" {
		t.Fatalf("current input replaced: %q", string(a.input))
	}
	a.open(x)
	if string(a.input) != "failed" || a.replyID != "root1" {
		t.Fatalf("failed item lost: %q %q", string(a.input), a.replyID)
	}
	a.open(y)
	if string(a.input) != "newer" {
		t.Fatalf("draft not restored: %q", string(a.input))
	}
}

func TestDraftSurvivesSwitch(t *testing.T) {
	a, x, y := bare()
	a.open(x)
	a.input, a.pos, a.replyID = []rune("hello"), 5, "r"
	a.open(y)
	if len(a.input) != 0 || a.replyID != "" {
		t.Fatal("draft leaked")
	}
	a.open(x)
	if string(a.input) != "hello" || a.replyID != "r" || a.pos != 5 {
		t.Fatalf("draft lost: %q", string(a.input))
	}
}

func TestOverlayBlocksPostActions(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	x.Posts = []*api.Post{{ID: "p", UserID: "other", ChannelID: "x", Message: "hi", CreateAt: 1}}
	a.over = []string{"result"}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKUp, Ctrl: true})
	if a.selPost != nil {
		t.Fatal("selection moved under overlay")
	}
}

func TestMentionWholeHandle(t *testing.T) {
	a, x, _ := bare()
	cases := map[string]bool{
		"hi @alice2":      false,
		"hi @alice":       true,
		"hi @alice, ok":   true,
		"@alice.":         true,
		"@alice_x":        false,
		"@channel please": true,
		"@channels":       false,
	}
	for m, want := range cases {
		if got := a.mentions(x, &api.Post{Message: m}); got != want {
			t.Errorf("%q: got %v want %v", m, got, want)
		}
	}
}

func TestScrolledUpKeepsUnread(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	a.Names["me2"] = "bob"
	a.scroll = 13
	a.onPosted(&api.Post{ID: "n1", UserID: "me2", ChannelID: "x", Message: "hey", CreateAt: 5})
	for len(a.Tasks) > 0 {
		(<-a.Tasks)()
	}
	if x.Unread != 1 || x.MarkAt != 4 {
		t.Fatalf("unread=%d mark=%d", x.Unread, x.MarkAt)
	}
}
