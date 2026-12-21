package app

import (
	"regexp"
	"strings"
	"time"

	"tc/internal/cells"
)

type Theme struct {
	Name     string
	HeaderBG string
	SelBG    string
	Dim      string
	Accent   string
	Mention  string
	Rule     string
	Code     string
	Link     string
	Self     string
}

var themes = []Theme{
	{"dark", "48;5;24;38;5;255", "48;5;238", "38;5;244", "38;5;81", "38;5;203", "38;5;240", "38;5;221", "38;5;75", "1;38;5;221"},
	{"light", "48;5;153;38;5;16", "48;5;254", "38;5;243", "38;5;25", "38;5;160", "38;5;250", "38;5;130", "38;5;27", "1;38;5;130"},
	{"mono", "7", "7", "2", "1", "1;4", "2", "1", "4", "1"},
	{"green", "48;5;22;38;5;157", "48;5;236", "38;5;65", "38;5;114", "38;5;209", "38;5;238", "38;5;186", "38;5;80", "1;38;5;186"},
}

func themeByName(n string) Theme {
	for _, t := range themes {
		if t.Name == n {
			return t
		}
	}
	return themes[0]
}

func sgr(s, code string) string {
	if s == "" || code == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

var (
	reBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reCode    = regexp.MustCompile("`([^`]+)`")
	reURL     = regexp.MustCompile(`https?://[^\s<>]+`)
	reMention = regexp.MustCompile(`(^|[^\w/@])(@[A-Za-z0-9._-]+)`)
)

func (a *App) format(s string) string {
	t := a.theme
	s = reBold.ReplaceAllString(s, "\x1b[1m$1\x1b[22m")
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		return "\x1b[" + t.Code + "m" + m[1:len(m)-1] + "\x1b[39m"
	})
	s = reURL.ReplaceAllStringFunc(s, func(m string) string {
		return "\x1b[4;" + t.Link + "m" + m + "\x1b[24;39m"
	})
	s = reMention.ReplaceAllStringFunc(s, func(m string) string {
		i := strings.Index(m, "@")
		name := m[i+1:]
		code := "33"
		if name == a.Me.Username || name == "all" || name == "channel" || name == "here" {
			code = t.Self
		}
		return m[:i] + "\x1b[" + code + "m" + m[i:] + "\x1b[0m"
	})
	return s
}

var nameColors = []string{"36", "33", "35", "32", "91", "94", "96", "93", "95", "92"}

func nameColor(n string) string {
	h := 0
	for _, r := range n {
		h = (h*31 + int(r)) % 100003
	}
	return nameColors[h%len(nameColors)]
}

func hhmm(ms int64) string { return time.UnixMilli(ms).Format("15:04") }

func ruleLine(label string, w int, code string) (string, int) {
	t := " " + label + " "
	c := cells.Width(t)
	left := max(0, (w-c)/2)
	right := max(0, w-left-c)
	return sgr(strings.Repeat("─", left)+t+strings.Repeat("─", right), code), w
}
