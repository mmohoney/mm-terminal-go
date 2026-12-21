package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("request failed (%d) %s", e.Status, e.Message)
}

type Client struct {
	Base    string
	HTTP    *http.Client
	Relogin func() error
	mu      sync.Mutex
	token   string
	renew   sync.Mutex
	noRenew bool
}

func New(base string) *Client {
	return &Client{
		Base: strings.TrimRight(base, "/"),
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func ParseServer(text string) (string, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return "", errors.New("enter a server address")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", errors.New("that is not a valid server address")
	}
	if u.Scheme != "https" {
		return "", errors.New("the server address must start with https://")
	}
	return "https://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

func (c *Client) Token() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

func (c *Client) SetToken(t string) {
	c.mu.Lock()
	c.token = t
	c.mu.Unlock()
}

func (c *Client) send(method, path string, in any) (int, []byte, http.Header, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, nil, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+"/api/v4"+path, body)
	if err != nil {
		return 0, nil, nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if t := c.Token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return resp.StatusCode, data, resp.Header, err
}

func failure(code int, data []byte) error {
	var m struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &m)
	return &Error{Status: code, Message: m.Message}
}

func (c *Client) do(method, path string, in, out any) error {
	code, data, _, err := c.send(method, path, in)
	if err != nil {
		return err
	}
	if code == 401 && c.Relogin != nil && !c.renewDisabled() && path != "/users/login" {
		if c.renewSession() == nil {
			code, data, _, err = c.send(method, path, in)
			if err != nil {
				return err
			}
		}
	}
	if code < 200 || code > 299 {
		return failure(code, data)
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *Client) DisableRenew() {
	c.mu.Lock()
	c.noRenew = true
	c.mu.Unlock()
}

func (c *Client) renewDisabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noRenew
}

func (c *Client) renewSession() error {
	c.renew.Lock()
	defer c.renew.Unlock()
	if c.renewDisabled() {
		return errors.New("signed out")
	}
	return c.Relogin()
}

func (c *Client) Renew() error {
	if c.Relogin == nil {
		return errors.New("no saved login")
	}
	return c.renewSession()
}

func (c *Client) Login(login, password string) error {
	code, data, hdr, err := c.send("POST", "/users/login", map[string]string{"login_id": login, "password": password})
	if err != nil {
		return err
	}
	if code != 200 || hdr.Get("Token") == "" {
		return failure(code, data)
	}
	c.SetToken(hdr.Get("Token"))
	return nil
}

func (c *Client) Logout() error {
	c.DisableRenew()
	hc := *c.HTTP
	hc.Timeout = 4 * time.Second
	req, err := http.NewRequest("POST", c.Base+"/api/v4/users/logout", nil)
	if err != nil {
		return err
	}
	if t := c.Token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := hc.Do(req)
	c.SetToken("")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return failure(resp.StatusCode, nil)
	}
	return nil
}

func (c *Client) Me() (*User, error) {
	var u User
	return &u, c.do("GET", "/users/me", nil, &u)
}

func (c *Client) Teams() ([]Team, error) {
	var t []Team
	return t, c.do("GET", "/users/me/teams", nil, &t)
}

func (c *Client) Channels(team string) ([]Channel, error) {
	var r []Channel
	return r, c.do("GET", "/users/me/teams/"+team+"/channels", nil, &r)
}

func (c *Client) Members(team string) ([]Member, error) {
	var r []Member
	return r, c.do("GET", "/users/me/teams/"+team+"/channels/members", nil, &r)
}

func (c *Client) Posts(channel, before string, n int) (*PostList, error) {
	q := "?per_page=" + strconv.Itoa(n)
	if before != "" {
		q += "&before=" + before
	}
	var l PostList
	return &l, c.do("GET", "/channels/"+channel+"/posts"+q, nil, &l)
}

func (c *Client) Users(ids []string) ([]User, error) {
	var r []User
	return r, c.do("POST", "/users/ids", ids, &r)
}

func (c *Client) Send(channel, text, root string) (*Post, error) {
	return c.SendFiles(channel, text, root, nil)
}

func (c *Client) PostsLimit(channel, before string, n int) (*PostList, error) {
	return c.Posts(channel, before, min(n, 200))
}

func (c *Client) Edit(id, text string) error {
	return c.do("PUT", "/posts/"+id+"/patch", map[string]any{"message": text}, nil)
}

func (c *Client) Delete(id string) error { return c.do("DELETE", "/posts/"+id, nil, nil) }

func (c *Client) View(channel string) error {
	return c.do("POST", "/channels/members/me/view", map[string]string{"channel_id": channel}, nil)
}

func (c *Client) Direct(me, other string) (*Channel, error) {
	var ch Channel
	return &ch, c.do("POST", "/channels/direct", []string{me, other}, &ch)
}

func (c *Client) Thread(root string) (*PostList, error) {
	var l PostList
	return &l, c.do("GET", "/posts/"+root+"/thread", nil, &l)
}

func (c *Client) UserByName(name string) (*User, error) {
	var u User
	return &u, c.do("GET", "/users/username/"+url.PathEscape(name), nil, &u)
}

var (
	ErrNoLogin = errors.New("no saved login")
	ErrNoTeams = errors.New("you are not a member of any team")
)

func (c *Client) TeamUnreads() ([]TeamUnread, error) {
	var r []TeamUnread
	return r, c.do("GET", "/users/me/teams/unread", nil, &r)
}

func (c *Client) Search(team, terms string) (*PostList, error) {
	var l PostList
	return &l, c.do("POST", "/teams/"+team+"/posts/search", map[string]any{"terms": terms, "is_or_search": false}, &l)
}

func (c *Client) PinnedPosts(channel string) (*PostList, error) {
	var l PostList
	return &l, c.do("GET", "/channels/"+channel+"/pinned", nil, &l)
}

func (c *Client) Pin(id string, on bool) error {
	verb := "/unpin"
	if on {
		verb = "/pin"
	}
	return c.do("POST", "/posts/"+id+verb, nil, nil)
}

func (c *Client) ChannelMembers(channel string) ([]ChannelMember, error) {
	var r []ChannelMember
	return r, c.do("GET", "/channels/"+channel+"/members?per_page=200", nil, &r)
}

func (c *Client) SetHeader(channel, header string) error {
	return c.do("PUT", "/channels/"+channel+"/patch", map[string]string{"header": header}, nil)
}

func (c *Client) Mute(channel, me string, on bool) error {
	v := "all"
	if on {
		v = "mention"
	}
	return c.do("PUT", "/channels/"+channel+"/members/"+me+"/notify_props", map[string]string{"mark_unread": v}, nil)
}

func (c *Client) ChannelByName(team, name string) (*Channel, error) {
	var ch Channel
	return &ch, c.do("GET", "/teams/"+team+"/channels/name/"+url.PathEscape(name), nil, &ch)
}

func (c *Client) Join(channel, user string) error {
	return c.do("POST", "/channels/"+channel+"/members", map[string]string{"user_id": user}, nil)
}

func (c *Client) Leave(channel, user string) error {
	return c.do("DELETE", "/channels/"+channel+"/members/"+user, nil, nil)
}

func (c *Client) DoForTest(method, path string, in, out any) error {
	return c.do(method, path, in, out)
}

func (c *Client) Categories(me, team string) (*Categories, error) {
	var r Categories
	return &r, c.do("GET", "/users/"+me+"/teams/"+team+"/channels/categories", nil, &r)
}

func (c *Client) UpdateCategories(me, team string, cats []Category) error {
	return c.do("PUT", "/users/"+me+"/teams/"+team+"/channels/categories", cats, nil)
}
