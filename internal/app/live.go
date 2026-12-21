package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"tc/internal/api"
	"tc/internal/ws"
)

type socketIn struct {
	Status    string         `json:"status"`
	Event     string         `json:"event"`
	Data      map[string]any `json:"data"`
	Broadcast struct {
		ChannelID string `json:"channel_id"`
	} `json:"broadcast"`
}

func (a *App) startSocket() {
	if a.NoLive {
		return
	}
	a.sockGen++
	gen := a.sockGen
	cl := a.Cl
	go func() {
		delay := 2 * time.Second
		renewed := false
		for {
			alive := false
			conn, err := ws.Dial(cl.Base)
			if err == nil {
				conn.Idle = 20 * time.Second
				auth, _ := json.Marshal(map[string]any{"seq": 1, "action": "authentication_challenge", "data": map[string]string{"token": cl.Token()}})
				if err = conn.WriteText(auth); err != nil {
					conn.Close()
				}
			}
			if err == nil {
				for {
					msg, e := conn.Read()
					if e != nil {
						err = e
						break
					}
					var s socketIn
					if json.Unmarshal(msg, &s) != nil {
						continue
					}
					if s.Status == "FAIL" {
						err = errors.New("the server rejected the session")
						break
					}
					if !alive && (s.Status == "OK" || s.Event == "hello") {
						alive = true
						delay = 2 * time.Second
						conn.Idle = 3 * time.Minute
						a.post(func() { a.offline = false; a.resync() })
					}
					if alive && s.Event != "" {
						a.post(func() { a.onEvent(s) })
					}
				}
				conn.Close()
			}
			a.post(func() { a.offline = true; a.dirty = true })
			var se *ws.StatusError
			if se2, ok := err.(*ws.StatusError); ok {
				se = se2
			}
			if se != nil && se.Code == 401 && !renewed {
				renewed = cl.Renew() == nil
				if renewed {
					continue
				}
			}
			renewed = false
			done := make(chan bool, 1)
			a.post(func() { done <- a.sockGen != gen })
			if <-done {
				return
			}
			time.Sleep(delay)
			delay = min(delay*2, 30*time.Second)
		}
	}()
}

func (a *App) resync() {
	if !a.ready {
		return
	}
	for _, ch := range a.byID {
		if ch != a.Cur && ch.Loaded {
			ch.Loaded, ch.Window, ch.Posts = false, false, nil
			ch.Ver++
		}
	}
	a.loadChannels(false)
	if a.Cur != nil {
		a.Cur.Loaded = false
		a.Cur.Window = false
		a.Cur.Hold = false
		a.loadPosts(a.Cur)
	}
	if a.thr != nil {
		a.refreshThread()
	}
}

func (a *App) onEvent(s socketIn) {
	switch s.Event {
	case "posted":
		str, _ := s.Data["post"].(string)
		var p api.Post
		if json.Unmarshal([]byte(str), &p) != nil {
			return
		}
		var ids []string
		var known bool
		if m, ok := s.Data["mentions"].(string); ok {
			known = json.Unmarshal([]byte(m), &ids) == nil
		}
		if known {
			a.onPostedAs(&p, mentioned(ids, a.Me.ID), true)
		} else {
			a.onPostedAs(&p, false, false)
		}
	case "typing":
		u, _ := s.Data["user_id"].(string)
		a.onTyping(s.Broadcast.ChannelID, u)
	case "reaction_added":
		a.onReactionEvent(s.Data["reaction"], true)
	case "reaction_removed":
		a.onReactionEvent(s.Data["reaction"], false)
	case "post_edited":
		str, _ := s.Data["post"].(string)
		var p api.Post
		if json.Unmarshal([]byte(str), &p) != nil {
			return
		}
		a.threadSync(&p, false)
		if ch := a.byID[p.ChannelID]; ch != nil {
			for i, o := range ch.Posts {
				if o.ID == p.ID {
					ch.Posts[i] = &p
					ch.Ver++
					a.dirty = true
				}
			}
		}
	case "post_deleted":
		str, _ := s.Data["post"].(string)
		var p api.Post
		if json.Unmarshal([]byte(str), &p) != nil {
			return
		}
		a.threadSync(&p, true)
		if ch := a.byID[p.ChannelID]; ch != nil {
			for i, o := range ch.Posts {
				if o.ID == p.ID {
					ch.Posts = append(ch.Posts[:i], ch.Posts[i+1:]...)
					ch.Ver++
					a.dirty = true
					break
				}
			}
		}
	case "channel_viewed":
		id, _ := s.Data["channel_id"].(string)
		a.viewed(id, 0)
	case "multiple_channels_viewed":
		times, _ := s.Data["channel_times"].(map[string]any)
		for id, v := range times {
			t, _ := v.(float64)
			a.viewed(id, int64(t))
		}
	case "sidebar_category_updated", "sidebar_category_created", "sidebar_category_deleted", "sidebar_category_order_updated":
		a.loadChannels(false)
	case "channel_created", "direct_added", "group_added", "user_added", "user_removed", "channel_deleted", "added_to_team", "leave_team":
		a.loadChannels(false)
	}
}

func mentioned(ids []string, me string) bool {
	for _, id := range ids {
		if id == me {
			return true
		}
	}
	return false
}

func (a *App) onPosted(p *api.Post) { a.onPostedAs(p, false, false) }

func (a *App) onPostedAs(p *api.Post, server, known bool) {
	if a.seen[p.ID] {
		return
	}
	if len(a.seen) > 5000 {
		a.seen = map[string]bool{}
	}
	a.seen[p.ID] = true
	a.clearTyping(p.ChannelID, p.UserID)
	a.threadSync(p, false)
	ch := a.byID[p.ChannelID]
	if ch == nil {
		a.loadOther()
		a.loadChannels(false)
		return
	}
	for _, o := range ch.Posts {
		if o.ID == p.ID {
			return
		}
	}
	ch.LastPostAt = max(ch.LastPostAt, p.CreateAt)
	a.fetchNames([]string{p.UserID}, func() {
		if ch.Loaded && !ch.Window {
			dup := false
			for _, o := range ch.Posts {
				if o.ID == p.ID {
					dup = true
				}
			}
			if !dup {
				ch.Posts = append(ch.Posts, p)
				ch.Ver++
				if a.scroll > 0 && ch == a.Cur {
					a.scroll++
				}
			}
		}
		if p.UserID != a.Me.ID {
			if a.canAck(ch) {
				a.markRead(ch)
			} else {
				if ch == a.Cur && ch.Unread == 0 {
					ch.MarkAt = p.CreateAt - 1
				}
				ch.Unread++
				ping := server
				if !known {
					ping = a.mentions(ch, p)
				}
				if ch.Type == "D" || ch.Type == "G" {
					ping = true
				}
				if ping {
					ch.Mentions++
				}
			}
		}
		a.dirty = true
	})
}

func (a *App) mentions(ch *Chan, p *api.Post) bool {
	if ch.Type == "D" {
		return true
	}
	m := strings.ToLower(p.Message)
	for _, k := range []string{"@" + strings.ToLower(a.Me.Username), "@all", "@channel", "@here"} {
		for from := 0; ; {
			i := strings.Index(m[from:], k)
			if i < 0 {
				break
			}
			end := from + i + len(k)
			if end >= len(m) || !handleByte(m[end]) {
				return true
			}
			from = end
		}
	}
	return false
}

func handleByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

func (a *App) viewed(id string, at int64) {
	ch := a.byID[id]
	if ch == nil {
		a.loadOther()
		return
	}
	if ch == a.Cur {
		return
	}
	if at != 0 && ch.LastPostAt > at {
		return
	}
	ch.Unread, ch.Mentions = 0, 0
	a.dirty = true
}
