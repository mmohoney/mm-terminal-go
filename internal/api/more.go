package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
)

type FileInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Reaction struct {
	UserID    string `json:"user_id"`
	PostID    string `json:"post_id"`
	EmojiName string `json:"emoji_name"`
	CreateAt  int64  `json:"create_at"`
}

type Metadata struct {
	Files     []FileInfo `json:"files"`
	Reactions []Reaction `json:"reactions"`
}

func (c *Client) SendFiles(channel, text, root string, files []string) (*Post, error) {
	return c.SendFilesCtx(context.Background(), channel, text, root, files)
}

func (c *Client) SendFilesCtx(ctx context.Context, channel, text, root string, files []string) (*Post, error) {
	m := map[string]any{"channel_id": channel, "message": text, "root_id": root}
	if len(files) > 0 {
		m["file_ids"] = files
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var p Post
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/v4/posts", bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if t := c.Token(); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == 401 && attempt == 0 && c.Relogin != nil && !c.renewDisabled() && c.renewSession() == nil {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, failure(resp.StatusCode, data)
		}
		return &p, json.Unmarshal(data, &p)
	}
}

func (c *Client) PostsAfter(channel, after string, n int) (*PostList, error) {
	var l PostList
	return &l, c.do("GET", "/channels/"+channel+"/posts?per_page="+strconv.Itoa(n)+"&after="+after, nil, &l)
}

func (c *Client) PostByID(id string) (*Post, error) {
	var p Post
	return &p, c.do("GET", "/posts/"+id, nil, &p)
}

func (c *Client) SetUnread(me, post string) error {
	return c.do("POST", "/users/"+me+"/posts/"+post+"/set_unread", nil, nil)
}

func (c *Client) React(me, post, name string) error {
	return c.do("POST", "/reactions", map[string]any{"user_id": me, "post_id": post, "emoji_name": name}, nil)
}

func (c *Client) Unreact(me, post, name string) error {
	return c.do("DELETE", "/users/"+me+"/posts/"+post+"/reactions/"+url.PathEscape(name), nil, nil)
}

func (c *Client) Flag(me, post string, on bool) error {
	body := []map[string]string{{"user_id": me, "category": "flagged_post", "name": post, "value": "true"}}
	if on {
		return c.do("PUT", "/users/"+me+"/preferences", body, nil)
	}
	return c.do("POST", "/users/"+me+"/preferences/delete", body, nil)
}

func (c *Client) Flagged(me, team string) (*PostList, error) {
	var l PostList
	return &l, c.do("GET", "/users/"+me+"/posts/flagged?per_page=100&team_id="+team, nil, &l)
}

func (c *Client) Flags(me string) (map[string]bool, error) {
	var r []struct {
		Name string `json:"name"`
	}
	if err := c.do("GET", "/users/"+me+"/preferences/flagged_post", nil, &r); err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, p := range r {
		m[p.Name] = true
	}
	return m, nil
}

func (c *Client) Typing(me, channel, root string) error {
	return c.do("POST", "/users/"+me+"/typing", map[string]string{"channel_id": channel, "parent_id": root}, nil)
}

func (c *Client) Download(id string, w io.Writer) error {
	req, err := http.NewRequest("GET", c.Base+"/api/v4/files/"+id, nil)
	if err != nil {
		return err
	}
	if t := c.Token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	hc := *c.HTTP
	hc.Timeout = 10 * 60 * 1e9
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return failure(resp.StatusCode, b)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

func (c *Client) UploadCtx(ctx context.Context, channel, name string, data []byte) (*FileInfo, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("channel_id", channel)
	fw, err := w.CreateFormFile("files", name)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/v4/files", &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if t := c.Token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	hc := *c.HTTP
	hc.Timeout = 10 * 60 * 1e9
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, failure(resp.StatusCode, b)
	}
	var r struct {
		Infos []FileInfo `json:"file_infos"`
	}
	if err := json.Unmarshal(b, &r); err != nil || len(r.Infos) == 0 {
		return nil, &Error{Status: resp.StatusCode, Message: "upload returned no file"}
	}
	return &r.Infos[0], nil
}

func (c *Client) Autocomplete(team, channel, prefix string) ([]User, error) {
	var r struct {
		Users []User `json:"users"`
	}
	q := "?in_team=" + team + "&in_channel=" + channel + "&name=" + url.QueryEscape(prefix)
	err := c.do("GET", "/users/autocomplete"+q, nil, &r)
	return r.Users, err
}
