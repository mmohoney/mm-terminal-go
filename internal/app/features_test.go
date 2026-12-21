package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tc/internal/api"
	"tc/internal/emoji"
	"tc/internal/term"
)

func findPost(ch *Chan, msg string) *api.Post {
	for _, p := range ch.Posts {
		if p.Message == msg {
			return p
		}
	}
	return nil
}

func sendOwn(t *testing.T, a *App, msg string) *api.Post {
	t.Helper()
	a.input = []rune(msg)
	a.pos = len(a.input)
	a.submit()
	var p *api.Post
	pumpUntil(t, a, "own message "+msg, func() bool { p = findPost(a.Cur, msg); return p != nil })
	return p
}

func TestThreadLive(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	tag := time.Now().Format("150405.000")
	root := sendOwn(t, a, "thread root "+tag)
	a.openThread(root)
	pumpUntil(t, a, "thread open", func() bool { return a.thr != nil })
	if a.replyID != root.ID {
		t.Fatal("reply target is not the thread root")
	}
	if _, err := bob.Send(a.Cur.ID, "bob reply "+tag, root.ID); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "live reply in thread", func() bool { return findPost(a.thr.ch, "bob reply "+tag) != nil })
	a.input = []rune("alice reply " + tag)
	a.pos = len(a.input)
	a.submit()
	pumpUntil(t, a, "own reply in thread", func() bool { return findPost(a.thr.ch, "alice reply "+tag) != nil })
	if a.replyID != root.ID {
		t.Fatal("thread reply target lost after sending")
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEsc})
	if a.thr != nil || a.replyID != "" {
		t.Fatal("Esc did not return from the thread")
	}
}

func TestReactionsLive(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	bobMe, _ := bob.Me()
	tag := time.Now().Format("150405.000")
	p := sendOwn(t, a, "react to me "+tag)
	a.toggleReaction(p, "eyes")
	pumpUntil(t, a, "my reaction", func() bool {
		gs := a.reactGroups(p)
		return len(gs) == 1 && gs[0].name == "eyes" && gs[0].mine
	})
	if err := bob.React(bobMe.ID, p.ID, "eyes"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "bob's reaction arrives live", func() bool {
		gs := a.reactGroups(p)
		return len(gs) == 1 && gs[0].n == 2
	})
	lines := a.build(a.Cur, 80)
	found := false
	for _, l := range lines {
		if strings.Contains(l.plain, "[:eyes: 2]") {
			found = true
		}
	}
	if !found {
		t.Fatal("reaction counts are not shown")
	}
	a.toggleReaction(p, "eyes")
	pumpUntil(t, a, "my reaction removed", func() bool { return a.reactGroups(p)[0].n == 1 && !a.reactGroups(p)[0].mine })
}

func TestTypingLive(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	bobMe, _ := bob.Me()
	if err := bob.Typing(bobMe.ID, a.Cur.ID, ""); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, a, "typing shown", func() bool { return strings.Contains(a.typingNames(), "bob is typing") })
	if a.nextWake().IsZero() {
		t.Fatal("no wake scheduled for expiry")
	}
	a.typing[a.Cur.ID][bobMe.ID] = time.Now().Add(-time.Second)
	a.pruneTyping(time.Now())
	if a.typingNames() != "" {
		t.Fatal("typing did not expire")
	}
}

func TestOwnTypingSent(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := newLiveAs(t, base, pw, "bob")
	cur := a.Cur
	bob.open(bob.byID[cur.ID])
	a.key(term.Event{Kind: term.KeyEv, Rune: 'h'})
	pumpUntil(t, bob, "alice typing seen by bob", func() bool { return strings.Contains(bob.typingNames(), "alice") })
}

func newLiveAs(t *testing.T, base, pw, user string) *App {
	t.Helper()
	a := New(&fakeCon{})
	cl := login(t, base, user, pw)
	me, err := cl.Me()
	if err != nil {
		t.Fatal(err)
	}
	a.Cl, a.Me = cl, *me
	a.loadAll()
	pumpUntil(t, a, "channels", func() bool { return a.ready && a.Cur != nil && a.Cur.Loaded })
	return a
}

func TestContextWindowAndLatest(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	bob := login(t, base, "bob", pw)
	tag := time.Now().Format("150405.000")
	var mid *api.Post
	for i := 0; i < 5; i++ {
		p, err := bob.Send(a.Cur.ID, "ctx "+tag+" "+itoa(i), "")
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			mid = p
		}
	}
	pumpUntil(t, a, "posts arrive", func() bool { return findPost(a.Cur, "ctx "+tag+" 4") != nil })
	back := &picker{title: "x", source: func(string) []pickItem { return nil }}
	a.openAt(mid, back)
	pumpUntil(t, a, "context loaded", func() bool {
		return a.Cur.Window && findPost(a.Cur, "ctx "+tag+" 0") != nil && findPost(a.Cur, "ctx "+tag+" 4") != nil
	})
	if a.selPost == nil || a.selPost.ID != mid.ID {
		t.Fatal("hit not selected")
	}
	if _, err := bob.Send(a.Cur.ID, "late "+tag, ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	for len(a.Tasks) > 0 {
		(<-a.Tasks)()
	}
	if findPost(a.Cur, "late "+tag) != nil {
		t.Fatal("live post was appended into a history window")
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEsc})
	if a.pick != back {
		t.Fatal("Esc did not return to the results")
	}
	a.jumpLatest()
	pumpUntil(t, a, "latest", func() bool { return !a.Cur.Window && findPost(a.Cur, "late "+tag) != nil })
}

func TestMarkUnreadAndFirstUnread(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	p := sendOwn(t, a, "mark from here "+time.Now().Format("150405.000"))
	a.markUnreadHere(p)
	pumpUntil(t, a, "marked", func() bool { return a.Cur.Hold && a.Cur.Unread > 0 })
	a.markRead(a.Cur)
	if a.Cur.Unread == 0 {
		t.Fatal("hold did not keep the unread mark")
	}
	a.Cur.Hold = false
	a.Cur.Unread = 0
}

func TestAttachSendAndSave(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	dir := t.TempDir()
	t.Setenv("TC_DOWNLOADS", filepath.Join(t.TempDir(), "dl"))
	f1 := filepath.Join(dir, "same.txt")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	f2 := filepath.Join(dir, "sub", "same.txt")
	os.WriteFile(f1, []byte("one"), 0o644)
	os.WriteFile(f2, []byte("two two"), 0o644)
	a.attach(f1)
	a.attach(f2)
	if len(a.staged) != 2 || !strings.Contains(a.stagedLine(), "2:same.txt") {
		t.Fatalf("staging: %v", a.stagedLine())
	}
	a.detach("1")
	a.attach(f1)
	a.input = nil
	a.submit()
	if !a.uploading {
		t.Fatal("empty text with attachments should send")
	}
	var got *api.Post
	pumpUntil(t, a, "file post", func() bool {
		for _, p := range a.Cur.Posts {
			if len(p.Metadata.Files) == 2 {
				got = p
			}
		}
		return got != nil && !a.uploading
	})
	if len(a.staged) != 0 {
		t.Fatal("staged files not cleared after send")
	}
	if got.Metadata.Files[0].Name != "same.txt" || got.Metadata.Files[1].Name != "same.txt" {
		t.Fatalf("names: %+v", got.Metadata.Files)
	}
	lines := a.build(a.Cur, 80)
	shown := false
	for _, l := range lines {
		if strings.Contains(l.plain, "[file] same.txt (7 B)") {
			shown = true
		}
	}
	if !shown {
		t.Fatal("file name and size not shown")
	}
	a.saveFiles(got)
	pumpUntil(t, a, "picker for two files", func() bool { return a.pick != nil })
	a.pick = nil
	a.saveFile(got.Metadata.Files[0])
	a.saveFile(got.Metadata.Files[1])
	pumpUntil(t, a, "saved", func() bool {
		es, _ := os.ReadDir(os.Getenv("TC_DOWNLOADS"))
		return len(es) == 2
	})
}

func TestFailedUploadKeepsEverything(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	f := filepath.Join(t.TempDir(), "gone.txt")
	os.WriteFile(f, []byte("x"), 0o644)
	a.attach(f)
	os.Remove(f)
	a.input = []rune("with file")
	a.pos = len(a.input)
	a.submit()
	pumpUntil(t, a, "failure", func() bool { return !a.uploading && strings.HasPrefix(a.flash, "Not sent") })
	if len(a.staged) != 1 || string(a.input) != "with file" {
		t.Fatalf("lost: staged=%d input=%q", len(a.staged), string(a.input))
	}
}

func TestCancelUpload(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	f := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(f, make([]byte, 20<<20), 0o644)
	a.attach(f)
	a.input = []rune("big one")
	a.pos = len(a.input)
	a.submit()
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEsc})
	pumpUntil(t, a, "cancelled", func() bool { return !a.uploading })
	if len(a.staged) != 1 || string(a.input) != "big one" {
		t.Fatalf("not kept: staged=%d input=%q flash=%q", len(a.staged), string(a.input), a.flash)
	}
}

func TestSavedLive(t *testing.T) {
	base, pw := testServer(t)
	a := newLive(t, base, pw)
	p := sendOwn(t, a, "save me "+time.Now().Format("150405.000"))
	a.toggleSaved(p)
	pumpUntil(t, a, "saved", func() bool { return a.flags[p.ID] })
	a.runSaved()
	pumpUntil(t, a, "saved list", func() bool { return a.pick != nil })
	found := false
	for _, it := range a.pick.items {
		if strings.Contains(it.detail, "save me") {
			found = true
		}
	}
	if !found {
		t.Fatal("saved message not listed")
	}
	a.pick = nil
	a.toggleSaved(p)
	pumpUntil(t, a, "unsaved", func() bool { return !a.flags[p.ID] })
}

func TestSwitcherActivityAndSwap(t *testing.T) {
	a, x, y := bare()
	z := &Chan{Channel: api.Channel{ID: "z", Type: "D"}, Display: "zed", Loaded: true}
	a.Chans = append(a.Chans, z)
	a.byID["z"] = z
	a.side = []sideRow{{ch: x}, {ch: y}, {ch: z}}
	a.open(x)
	y.Unread = 2
	z.Unread = 1
	a.nextActivity()
	if a.Cur != z {
		t.Fatalf("DMs should come first, got %s", a.Cur.Display)
	}
	a.nextActivity()
	if a.Cur != y {
		t.Fatalf("then unmuted channels, got %s", a.Cur.Display)
	}
	a.nextActivity()
	if a.Cur != x {
		t.Fatalf("should return to the start, got %s", a.Cur.Display)
	}
	a.swapPrevious()
	if a.Cur != y {
		t.Fatalf("swap should go back to the last channel, got %s", a.Cur.Display)
	}
	a.openSwitcher()
	if a.pick == nil || len(a.pick.items) != 3 {
		t.Fatal("switcher items")
	}
	a.key(term.Event{Kind: term.KeyEv, Rune: 'z'})
	if len(a.pick.items) != 1 || a.pick.items[0].label != "@ zed" {
		t.Fatalf("filter: %+v", a.pick.items)
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	if a.Cur != z || a.pick != nil {
		t.Fatal("Enter should open the match")
	}
}

func TestCompletionAndEditing(t *testing.T) {
	a, _, _ := bare()
	a.Cur = a.Chans[0]
	a.Names = map[string]string{"1": "alice", "2": "alice2", "3": "bob"}
	a.Chans[0].Name = "dev-ops"
	type step struct {
		in    string
		tabs  int
		shift bool
		want  string
	}
	for _, s := range []step{
		{"hi @al", 1, false, "hi @alice"},
		{"hi @al", 2, false, "hi @alice2"},
		{"hi @al", 2, true, "hi @alice2"},
		{"see ~dev", 1, false, "see ~dev-ops"},
		{"nice :tada", 1, false, "nice :tada:"},
		{"/me", 1, false, "/members"},
	} {
		a.input, a.pos, a.comp = []rune(s.in), len(s.in), nil
		for i := 0; i < s.tabs; i++ {
			dir := 1
			if s.shift {
				dir = -1
			}
			a.complete(dir)
		}
		if string(a.input) != s.want {
			t.Errorf("%q x%d: got %q want %q", s.in, s.tabs, string(a.input), s.want)
		}
	}
	a.input, a.pos = []rune("one two  three"), 14
	if a.wordLeft(14) != 9 || a.wordLeft(9) != 4 || a.wordRight(0) != 3 {
		t.Fatal("word movement")
	}
	a.deleteRange(a.wordLeft(a.pos), a.pos)
	if string(a.input) != "one two  " {
		t.Fatalf("word delete: %q", string(a.input))
	}
	a.input, a.pos = []rune("abc\ndefgh\nij"), 6
	a.moveVert(-1)
	if a.pos != 2 {
		t.Fatalf("up: %d", a.pos)
	}
	a.moveVert(1)
	a.moveVert(1)
	if a.pos != 12 {
		t.Fatalf("down clamps to the shorter line: %d", a.pos)
	}
}

func TestCommandHistorySeparate(t *testing.T) {
	a, x, _ := bare()
	a.open(x)
	x.Posts = []*api.Post{{ID: "m", UserID: "me", ChannelID: "x", Message: "my last", CreateAt: 1}}
	a.pushHistory("/topic one")
	a.pushHistory("/mute")
	a.input, a.pos = []rune("/"), 1
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKUp})
	if string(a.input) != "/mute" {
		t.Fatalf("history: %q", string(a.input))
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKUp})
	if string(a.input) != "/topic one" {
		t.Fatalf("history 2: %q", string(a.input))
	}
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKDown})
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKDown})
	if string(a.input) != "/" {
		t.Fatalf("back to draft: %q", string(a.input))
	}
	a.input, a.pos, a.histIx = nil, 0, -1
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKUp})
	if a.editID != "m" {
		t.Fatal("Up on an empty box should still edit the last message")
	}
}

func TestEmojiAndLinks(t *testing.T) {
	if len(emoji.Search("")) == 0 || emoji.Glyph("tada") == "" {
		t.Fatal("emoji data")
	}
	got := emoji.Search("smi")
	if len(got) == 0 || got[0].Name[:3] != "smi" {
		t.Fatalf("prefix matches first: %+v", got)
	}
	a, x, _ := bare()
	a.open(x)
	a.input = nil
	a.emojiInsert()
	a.key(term.Event{Kind: term.KeyEv, Rune: 't'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'a'})
	a.key(term.Event{Kind: term.KeyEv, Rune: 'd'})
	a.key(term.Event{Kind: term.KeyEv, VK: term.VKEnter})
	if string(a.input) != ":tada: " {
		t.Fatalf("emoji insert: %q", string(a.input))
	}
	long := "see https://example.com/" + strings.Repeat("a", 90) + "/end and (https://example.com/x). also https://example.com/x"
	p := &api.Post{Message: long}
	ls := a.linksOf(p)
	if len(ls) != 2 || !strings.HasSuffix(ls[0], "/end") || ls[1] != "https://example.com/x" {
		t.Fatalf("links: %v", ls)
	}
	if safeName(`..\evil/..\x:y.txt`) != "x_y.txt" || safeName("..") != "file" {
		t.Fatalf("safe names: %q", safeName(`..\evil/..\x:y.txt`))
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.txt"), nil, 0o644)
	f, path, err := createUnique(d, "a.txt")
	if err != nil || filepath.Base(path) != "a (1).txt" {
		t.Fatal("unique name")
	}
	f.Close()
}
