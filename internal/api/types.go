package api

import "encoding/json"

type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
}

type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

type Channel struct {
	ID            string `json:"id"`
	TeamID        string `json:"team_id"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	TotalMsgCount int64  `json:"total_msg_count"`
	LastPostAt    int64  `json:"last_post_at"`
	Header        string `json:"header"`
	Purpose       string `json:"purpose"`
}

type Member struct {
	ChannelID    string            `json:"channel_id"`
	MsgCount     int64             `json:"msg_count"`
	MentionCount int64             `json:"mention_count"`
	LastViewedAt int64             `json:"last_viewed_at"`
	NotifyProps  map[string]string `json:"notify_props"`
}

type Post struct {
	ID        string          `json:"id"`
	ChannelID string          `json:"channel_id"`
	UserID    string          `json:"user_id"`
	RootID    string          `json:"root_id"`
	Message   string          `json:"message"`
	Type      string          `json:"type"`
	CreateAt  int64           `json:"create_at"`
	UpdateAt  int64           `json:"update_at"`
	EditAt    int64           `json:"edit_at"`
	DeleteAt  int64           `json:"delete_at"`
	Pinned    bool            `json:"is_pinned"`
	FileIDs   []string        `json:"file_ids"`
	Props     json.RawMessage `json:"props"`
	Metadata  Metadata        `json:"metadata"`
}

type PostList struct {
	Order []string         `json:"order"`
	Posts map[string]*Post `json:"posts"`
}

func (l *PostList) Ordered() []*Post {
	out := make([]*Post, 0, len(l.Order))
	for i := len(l.Order) - 1; i >= 0; i-- {
		if p := l.Posts[l.Order[i]]; p != nil {
			out = append(out, p)
		}
	}
	return out
}

type TeamUnread struct {
	TeamID       string `json:"team_id"`
	MsgCount     int64  `json:"msg_count"`
	MentionCount int64  `json:"mention_count"`
}

type ChannelMember struct {
	UserID string `json:"user_id"`
}

type Category struct {
	ID          string   `json:"id"`
	UserID      string   `json:"user_id"`
	TeamID      string   `json:"team_id"`
	Type        string   `json:"type"`
	DisplayName string   `json:"display_name"`
	Sorting     string   `json:"sorting"`
	Muted       bool     `json:"muted"`
	Collapsed   bool     `json:"collapsed"`
	ChannelIDs  []string `json:"channel_ids"`
}

type Categories struct {
	Order      []string   `json:"order"`
	Categories []Category `json:"categories"`
}

func (c *Categories) Ordered() []Category {
	byID := map[string]Category{}
	for _, x := range c.Categories {
		byID[x.ID] = x
	}
	var out []Category
	for _, id := range c.Order {
		if x, ok := byID[id]; ok {
			out = append(out, x)
			delete(byID, id)
		}
	}
	for _, x := range c.Categories {
		if _, ok := byID[x.ID]; ok {
			out = append(out, x)
		}
	}
	return out
}
