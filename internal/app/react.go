package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"tc/internal/api"
	"tc/internal/cells"
	"tc/internal/emoji"
	"tc/internal/sysx"
)

type staged struct {
	path string
	name string
	size int64
	mod  time.Time
	sum  [sha256.Size]byte
}

const maxAttach = 100 << 20

var errChanged = errors.New("an attached file changed after it was attached; /detach it and /attach it again")

func readStaged(f staged) ([]byte, error) {
	h, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() != f.size || !st.ModTime().Equal(f.mod) {
		return nil, errChanged
	}
	b, err := io.ReadAll(io.LimitReader(h, f.size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) != f.size || sha256.Sum256(b) != f.sum {
		return nil, errChanged
	}
	return b, nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

type reactGroup struct {
	name  string
	n     int
	mine  bool
	users []string
}

func (a *App) reactGroups(p *api.Post) []reactGroup {
	var out []reactGroup
	idx := map[string]int{}
	for _, r := range p.Metadata.Reactions {
		i, ok := idx[r.EmojiName]
		if !ok {
			i = len(out)
			idx[r.EmojiName] = i
			out = append(out, reactGroup{name: r.EmojiName})
		}
		out[i].n++
		out[i].users = append(out[i].users, r.UserID)
		if r.UserID == a.Me.ID {
			out[i].mine = true
		}
	}
	return out
}

func (a *App) patchPost(id string, fn func(*api.Post)) {
	for _, ch := range a.Chans {
		for _, p := range ch.Posts {
			if p.ID == id {
				fn(p)
				ch.Ver++
			}
		}
	}
	if a.thr != nil {
		for _, p := range a.thr.ch.Posts {
			if p.ID == id {
				fn(p)
				a.thr.ch.Ver++
			}
		}
	}
	a.dirty = true
}

func (a *App) applyReaction(r api.Reaction, add bool) {
	a.patchPost(r.PostID, func(p *api.Post) {
		rs := p.Metadata.Reactions
		for i, x := range rs {
			if x.UserID == r.UserID && x.EmojiName == r.EmojiName {
				if !add {
					p.Metadata.Reactions = append(append([]api.Reaction{}, rs[:i]...), rs[i+1:]...)
				}
				return
			}
		}
		if add {
			p.Metadata.Reactions = append(append([]api.Reaction{}, rs...), r)
		}
	})
}

func (a *App) toggleReaction(p *api.Post, name string) {
	mine := false
	for _, r := range p.Metadata.Reactions {
		if r.UserID == a.Me.ID && r.EmojiName == name {
			mine = true
		}
	}
	cl, me := a.Cl, a.Me.ID
	go func() {
		var err error
		if mine {
			err = cl.Unreact(me, p.ID, name)
		} else {
			err = cl.React(me, p.ID, name)
		}
		a.post(func() {
			if err != nil {
				a.setFlash("Could not change the reaction: "+err.Error(), 6)
				return
			}
			a.applyReaction(api.Reaction{UserID: me, PostID: p.ID, EmojiName: name, CreateAt: time.Now().UnixMilli()}, !mine)
		})
	}()
}

func emojiSource(pick func(string)) func(string) []pickItem {
	return func(q string) []pickItem {
		var out []pickItem
		for _, it := range emoji.Search(q) {
			name := it.Name
			out = append(out, pickItem{label: ":" + name + ":", detail: it.Glyph, fn: func() { pick(name) }})
		}
		return out
	}
}

func (a *App) emojiInsert() {
	if a.prompt != nil {
		return
	}
	a.showPicker(&picker{title: "Emoji (type to search, Enter inserts)", typed: true, source: emojiSource(func(n string) {
		a.insert([]rune(":" + n + ": "))
	})})
}

func (a *App) emojiReact(p *api.Post) {
	a.showPicker(&picker{title: "React (type to search, Enter toggles)", typed: true, source: emojiSource(func(n string) {
		a.toggleReaction(p, n)
	})})
}

func (a *App) whoReacted(p *api.Post) {
	gs := a.reactGroups(p)
	if len(gs) == 0 {
		a.setFlash("No reactions on that message", 3)
		return
	}
	var ids []string
	for _, g := range gs {
		ids = append(ids, g.users...)
	}
	a.fetchNames(ids, func() {
		lines := []string{hd("Reactions")}
		for _, g := range gs {
			var ns []string
			for _, u := range g.users {
				ns = append(ns, a.name(u))
			}
			lines = append(lines, ent(":"+cells.Line(g.name)+":", strings.Join(ns, ", ")))
		}
		a.openOver(lines)
	})
}

var reURLs = regexp.MustCompile(`https?://[^\s<>)\]]+`)

func (a *App) linksOf(p *api.Post) []string {
	seen := map[string]bool{}
	var out []string
	for _, u := range reURLs.FindAllString(p.Body(), -1) {
		u = strings.TrimRight(u, ".,;:!?")
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func (a *App) showLinks(p *api.Post) {
	ls := a.linksOf(p)
	if len(ls) == 0 {
		a.setFlash("No links in that message", 3)
		return
	}
	var items []pickItem
	for _, u := range ls {
		items = append(items, pickItem{label: u, fn: func() { sysx.OpenURL(u) }})
	}
	a.showPicker(listPicker("Links (Enter opens in the browser)", items))
}

func safeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '_'
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		n = "file"
	}
	return n
}

func createUnique(dir, name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	p := filepath.Join(dir, name)
	for i := 1; i < 10000; i++ {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return f, p, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
	return nil, "", os.ErrExist
}

func downloadDir() string {
	if d := os.Getenv("TC_DOWNLOADS"); d != "" {
		return d
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(h, "Downloads")
}

func (a *App) saveFile(f api.FileInfo) {
	cl := a.Cl
	dir := downloadDir()
	a.setFlash("Saving "+f.Name+"...", 30)
	go func() {
		err := os.MkdirAll(dir, 0o755)
		var path string
		if err == nil {
			var out *os.File
			out, path, err = createUnique(dir, safeName(f.Name))
			if err == nil {
				err = cl.Download(f.ID, out)
				out.Close()
				if err != nil {
					os.Remove(path)
				}
			}
		}
		a.post(func() {
			if err != nil {
				a.setFlash("Could not save the file: "+err.Error(), 8)
				return
			}
			a.setFlash("Saved "+path, 8)
		})
	}()
}

func (a *App) saveFiles(p *api.Post) {
	fs := p.Metadata.Files
	if len(fs) == 0 {
		a.setFlash("No files on that message", 3)
		return
	}
	if len(fs) == 1 {
		a.saveFile(fs[0])
		return
	}
	var items []pickItem
	for _, f := range fs {
		items = append(items, pickItem{label: f.Name, detail: humanSize(f.Size), fn: func() { a.saveFile(f) }})
	}
	items = append(items, pickItem{label: "Save all", fn: func() {
		for _, f := range fs {
			a.saveFile(f)
		}
	}})
	a.showPicker(listPicker("Save a file to Downloads", items))
}

func (a *App) permalink(p *api.Post) {
	if a.copyText(a.Cl.Base + "/" + a.Team.Name + "/pl/" + p.ID) {
		a.setFlash("Link to the message copied", 3)
	} else {
		a.setFlash("Could not reach the clipboard", 4)
	}
}

func (a *App) toggleSaved(p *api.Post) {
	cl, me := a.Cl, a.Me.ID
	if a.flags == nil {
		go func() {
			flags, err := cl.Flags(me)
			a.post(func() {
				if err != nil {
					a.setFlash("Could not load saved messages: "+cells.Clean(err.Error()), 6)
					return
				}
				if a.flags == nil {
					a.flags = flags
				}
				a.toggleSaved(p)
			})
		}()
		return
	}
	if a.flagBusy[p.ID] {
		return
	}
	if a.flagBusy == nil {
		a.flagBusy = map[string]bool{}
	}
	a.flagBusy[p.ID] = true
	on := !a.flags[p.ID]
	go func() {
		err := cl.Flag(me, p.ID, on)
		a.post(func() {
			delete(a.flagBusy, p.ID)
			if err != nil {
				a.setFlash("Could not change saved: "+cells.Clean(err.Error()), 6)
				return
			}
			if on {
				a.flags[p.ID] = true
			} else {
				delete(a.flags, p.ID)
			}
			a.setFlash(map[bool]string{true: "Saved for later", false: "Removed from saved"}[on], 3)
		})
	}()
}

func (a *App) runSaved() {
	cl, me, team := a.Cl, a.Me.ID, a.Team.ID
	go func() {
		l, err := cl.Flagged(me, team)
		a.post(func() {
			if err != nil {
				a.setFlash("Could not load saved messages: "+err.Error(), 6)
				return
			}
			a.showPosts("Saved messages", l)
		})
	}()
}

func (a *App) attach(arg string) {
	arg = strings.Trim(strings.TrimSpace(arg), `"`)
	if arg == "" {
		a.setFlash("Usage: /attach path-to-file", 5)
		return
	}
	h, err := os.Open(arg)
	if err != nil {
		a.setFlash("Cannot read that file", 5)
		return
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil || !st.Mode().IsRegular() {
		a.setFlash("Cannot read that file", 5)
		return
	}
	if st.Size() > maxAttach {
		a.setFlash("That file is too large to upload from here", 5)
		return
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(h, st.Size()+1))
	if err != nil || n != st.Size() {
		a.setFlash("Cannot read that file, or it changed while it was being read", 5)
		return
	}
	f := staged{path: arg, name: filepath.Base(arg), size: st.Size(), mod: st.ModTime()}
	copy(f.sum[:], hash.Sum(nil))
	a.staged = append(a.staged, f)
	a.setFlash(fmt.Sprintf("Attached %s (%s). /detach removes it.", filepath.Base(arg), humanSize(st.Size())), 5)
}

func (a *App) detach(arg string) {
	if len(a.staged) == 0 {
		a.setFlash("Nothing is attached", 3)
		return
	}
	i := len(a.staged) - 1
	if n := strings.TrimSpace(arg); n != "" {
		v := 0
		for _, c := range n {
			if c < '0' || c > '9' {
				v = 0
				break
			}
			v = v*10 + int(c-'0')
		}
		if v < 1 || v > len(a.staged) {
			a.setFlash("Usage: /detach [number]", 4)
			return
		}
		i = v - 1
	}
	a.setFlash("Removed "+a.staged[i].name, 3)
	a.staged = append(a.staged[:i], a.staged[i+1:]...)
}

func (a *App) stagedLine() string {
	var parts []string
	for i, s := range a.staged {
		parts = append(parts, fmt.Sprintf("%d:%s (%s)", i+1, s.name, humanSize(s.size)))
	}
	return "Attached " + strings.Join(parts, ", ") + "  /detach [n] removes"
}

func (a *App) upload(ch *Chan, d draft) {
	cl := a.Cl
	ctx, cancel := context.WithCancel(context.Background())
	a.upCancel = cancel
	a.uploading = true
	a.setFlash("Uploading to "+cells.Clean(ch.Display)+"... Esc cancels", 600)
	go func() {
		var ids []string
		var err error
		for _, f := range d.files {
			var b []byte
			b, err = readStaged(f)
			if err != nil {
				break
			}
			var fi *api.FileInfo
			fi, err = cl.UploadCtx(ctx, ch.ID, f.name, b)
			if err != nil {
				break
			}
			ids = append(ids, fi.ID)
		}
		posting := false
		var p *api.Post
		if err == nil {
			if err = ctx.Err(); err == nil {
				posting = true
				p, err = cl.SendFilesCtx(ctx, ch.ID, string(d.text), d.reply, ids)
			}
		}
		a.post(func() {
			a.uploading = false
			a.upCancel = nil
			cancel()
			if err == nil {
				a.setFlash("", 0)
			}
			a.finish(ch, d, p, err, posting)
		})
	}()
}

func (a *App) onReactionEvent(raw any, add bool) {
	s, _ := raw.(string)
	var r api.Reaction
	if json.Unmarshal([]byte(s), &r) == nil && r.PostID != "" {
		a.applyReaction(r, add)
	}
}

func sortedNames(m map[string]string) []string {
	var out []string
	for _, n := range m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
