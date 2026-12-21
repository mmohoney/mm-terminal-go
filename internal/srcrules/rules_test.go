package srcrules

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func localWords() *regexp.Regexp {
	w := strings.TrimSpace(os.Getenv("TC_BANNED_WORDS"))
	if w == "" {
		b, err := os.ReadFile(filepath.Join("..", "..", ".git", "info", "banned-words"))
		if err != nil {
			return nil
		}
		w = strings.TrimSpace(string(b))
	}
	if w == "" {
		return nil
	}
	re, err := regexp.Compile("(?i)" + w)
	if err != nil {
		return nil
	}
	return re
}

func walk(t *testing.T, fn func(path string, b []byte)) {
	root := filepath.Join("..", "..")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testenv", "srcrules":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".exe") {
			return nil
		}
		b, _ := os.ReadFile(p)
		if bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		fn(p, b)
		return nil
	})
}

func TestSources(t *testing.T) {
	words := localWords()
	walk(t, func(p string, b []byte) {
		if !strings.HasSuffix(p, ".go") {
			return
		}
		if words != nil && words.Match(b) {
			t.Errorf("%s contains a word from the local banned list", p)
		}
		f, e := parser.ParseFile(token.NewFileSet(), p, b, parser.ParseComments)
		if e != nil {
			t.Errorf("%s: %v", p, e)
			return
		}
		if len(f.Comments) > 0 {
			t.Errorf("%s has comments", p)
		}
	})
}

var secretRules = []struct {
	name string
	re   *regexp.Regexp
}{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"credentials in a link", regexp.MustCompile(`://[^/\s:@"'` + "`" + `]+:[^/\s@"'` + "`" + `]+@`)},
	{"quoted secret", regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key)\s*[:=]\s*"[^"]{6,}"`)},
	{"private address", regexp.MustCompile(`\b(10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b`)},
	{"service token", regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[bp]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}`)},
	{"long secret-looking string", regexp.MustCompile(`[A-Za-z0-9+/_-]{48,}={0,2}`)},
	{"absolute local path", regexp.MustCompile(`(?i)\b[A-Z]:[\\/]+(Users|WIP|Windows)[\\/]`)},
}

func TestNoSecrets(t *testing.T) {
	walk(t, func(p string, b []byte) {
		for i, line := range strings.Split(string(b), "\n") {
			for _, r := range secretRules {
				if r.re.MatchString(line) {
					t.Errorf("%s:%d looks like a %s", filepath.ToSlash(p), i+1, r.name)
				}
			}
		}
	})
}
