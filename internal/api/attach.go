package api

import (
	"encoding/json"
	"fmt"
	"strings"
)

type attachment struct {
	Pretext    string `json:"pretext"`
	AuthorName string `json:"author_name"`
	Title      string `json:"title"`
	TitleLink  string `json:"title_link"`
	Text       string `json:"text"`
	Footer     string `json:"footer"`
	Fallback   string `json:"fallback"`
	Fields     []struct {
		Title string `json:"title"`
		Value any    `json:"value"`
	} `json:"fields"`
}

func (p *Post) Body() string {
	out := p.Message
	if len(p.Props) == 0 {
		return out
	}
	var props struct {
		Attachments []attachment `json:"attachments"`
	}
	if json.Unmarshal(p.Props, &props) != nil {
		return out
	}
	for _, a := range props.Attachments {
		var lines []string
		add := func(s string) {
			if s = strings.TrimSpace(s); s != "" {
				lines = append(lines, s)
			}
		}
		add(a.Pretext)
		add(a.AuthorName)
		switch {
		case a.Title != "" && a.TitleLink != "":
			add(a.Title + " (" + a.TitleLink + ")")
		default:
			add(a.Title)
		}
		add(a.Text)
		for _, f := range a.Fields {
			add("**" + f.Title + ":** " + fmt.Sprint(f.Value))
		}
		add(a.Footer)
		if len(lines) == 0 {
			add(a.Fallback)
		}
		for _, l := range lines {
			for _, sub := range strings.Split(l, "\n") {
				if out != "" {
					out += "\n"
				}
				out += "> " + sub
			}
		}
	}
	return out
}
