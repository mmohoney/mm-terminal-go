package srcrules

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func localList(env, file string) string {
	if w := strings.TrimSpace(os.Getenv(env)); w != "" {
		return w
	}
	b, err := os.ReadFile(filepath.Join("..", "..", ".git", "info", file))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func compile(expr string) (*regexp.Regexp, bool) {
	if expr == "" {
		return nil, true
	}
	re, err := regexp.Compile("(?i)" + expr)
	return re, err == nil
}

func walk(root string, fn func(path string, b []byte)) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testenv":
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

func scanSources(root string, words *regexp.Regexp) []string {
	var out []string
	walk(root, func(p string, b []byte) {
		if !strings.HasSuffix(p, ".go") {
			return
		}
		if words != nil && words.Match(b) {
			out = append(out, fmt.Sprintf("%s contains a word from the local banned list", p))
		}
		f, e := parser.ParseFile(token.NewFileSet(), p, b, parser.ParseComments)
		if e != nil {
			out = append(out, fmt.Sprintf("%s: %v", p, e))
			return
		}
		if len(f.Comments) > 0 {
			out = append(out, fmt.Sprintf("%s has comments", p))
		}
	})
	return out
}

const secretKey = `(?i)(password|passwd|secret|token|api[_-]?key)["']?\s*(?::=|==?|:)\s*`

var secretRules = []struct {
	name string
	re   *regexp.Regexp
}{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"credentials in a link", regexp.MustCompile(`://[^/\s:@"'` + "`" + `]+:[^/\s@"'` + "`" + `]+@`)},
	{"quoted secret", regexp.MustCompile(secretKey + `(?:"[^"]{6,}"|'[^']{6,}'|` + "`[^`]{6,}`)")},
	{"private address", regexp.MustCompile(`\b(10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b`)},
	{"service token", regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[bp]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}`)},
	{"long secret-looking string", regexp.MustCompile(`[A-Za-z0-9+/_-]{48,}={0,2}`)},
	{"absolute local path", regexp.MustCompile(`(?i)\b[A-Z]:[\\/]+(Users|WIP|Windows)[\\/]`)},
}

func secretHits(line string) []string {
	var out []string
	for _, r := range secretRules {
		if r.re.MatchString(line) {
			out = append(out, r.name)
		}
	}
	return out
}

func isRuleFixture(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && strings.HasPrefix(filepath.ToSlash(rel), "internal/srcrules/")
}

func scanSecrets(root string, markers *regexp.Regexp) []string {
	var out []string
	walk(root, func(p string, b []byte) {
		fixture := isRuleFixture(root, p)
		for i, line := range strings.Split(string(b), "\n") {
			if !fixture {
				for _, name := range secretHits(line) {
					out = append(out, fmt.Sprintf("%s:%d looks like a %s", filepath.ToSlash(p), i+1, name))
				}
			}
			if markers != nil && markers.MatchString(line) {
				out = append(out, fmt.Sprintf("%s:%d contains a private marker", filepath.ToSlash(p), i+1))
			}
		}
	})
	return out
}

func TestSources(t *testing.T) {
	words, ok := compile(localList("TC_BANNED_WORDS", "banned-words"))
	if !ok {
		t.Error("the local banned-word list is not a valid regular expression")
	}
	for _, m := range scanSources(filepath.Join("..", ".."), words) {
		t.Error(m)
	}
}

func TestNoSecrets(t *testing.T) {
	markers, ok := compile(localList("TC_PRIVATE_MARKERS", "private-markers"))
	if !ok {
		t.Error("the local private-marker list is not a valid regular expression")
	}
	for _, m := range scanSecrets(filepath.Join("..", ".."), markers) {
		t.Error(m)
	}
}

func TestSecretRules(t *testing.T) {
	key := "pass" + "word"
	val := strings.Repeat("x", 9)
	hit := map[string]string{
		"quoted json key":     `{"` + key + `": "` + val + `"}`,
		"single quoted value": "token: '" + val + "'",
		"go map entry":        `var d = map[string]string{"token": "` + val + `"}`,
		"short assignment":    `secret := "` + val + `"`,
		"backtick value":      "api_key = `" + val + "`",
		"link credentials":    "https://" + "someone:" + val + "@example.test/path",
		"private key":         "-----BEGIN " + "RSA PRIVATE KEY-----",
		"service token":       "ghp" + "_" + strings.Repeat("A", 30),
		"private address":     "host 10" + ".20.30.40",
		"local path":          `C` + `:\Users\someone\file`,
	}
	for name, line := range hit {
		if len(secretHits(line)) == 0 {
			t.Errorf("%s was not flagged", name)
		}
	}
	miss := []string{
		"the token expires after a while",
		"`json:\"token\"`",
		key + `: ""`,
		`label: "Password: "`,
		"token: " + val,
		`Token: cl.Token(),`,
		"https://example.test/path",
		`s.Password == ""`,
	}
	for _, line := range miss {
		if h := secretHits(line); len(h) > 0 {
			t.Errorf("%q was flagged as %v", line, h)
		}
	}
}

func TestScanFixtures(t *testing.T) {
	root := t.TempDir()
	val := strings.Repeat("x", 9)
	files := map[string]string{
		"config.json": `{"` + "pass" + `word": "` + val + `"}`,
		"ci.yml":      "token: '" + val + "'",
		"sample.go":   "package sample\n\nvar d = map[string]string{\"token\": \"" + val + "\"}\n",
		"README.md":   "see https://marker.invalid/ for details",
		"clean.md":    "nothing to see here",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	markers, _ := compile("marker[.]invalid")
	got := strings.Join(scanSecrets(root, markers), "\n")
	for _, name := range []string{"config.json", "ci.yml", "sample.go", "README.md"} {
		if !strings.Contains(got, name+":") {
			t.Errorf("%s was not reported", name)
		}
	}
	if strings.Contains(got, "clean.md") {
		t.Error("a clean file was reported")
	}
	if strings.Contains(got, "marker.invalid") {
		t.Error("a report repeated the private marker")
	}
}

func TestSourceFixtures(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a.go":     "package a\n\nvar banned = 1\n",
		"b.go":     "package b\n\nvar ok = 1\n",
		"c.go":     "package c\n\n// note\nvar ok = 1\n",
		"notes.md": "banned words are fine in docs",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	words, _ := compile("banned")
	got := strings.Join(scanSources(root, words), "\n")
	if !strings.Contains(got, "a.go") || !strings.Contains(got, "c.go") {
		t.Errorf("missing reports: %q", got)
	}
	if strings.Contains(got, "b.go") || strings.Contains(got, "notes.md") {
		t.Errorf("unexpected reports: %q", got)
	}
}

func TestInvalidPatternIsReported(t *testing.T) {
	if _, ok := compile("(unclosed"); ok {
		t.Error("an invalid pattern was accepted")
	}
	if re, ok := compile(""); !ok || re != nil {
		t.Error("an empty pattern should mean no check")
	}
}

func TestMarkersCoverRuleFolder(t *testing.T) {
	root := t.TempDir()
	val := strings.Repeat("x", 9)
	for _, folder := range []string{"other", "srcrules"} {
		dir := filepath.Join(root, "internal", folder)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		text := "see marker.invalid\ntoken: '" + val + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	markers, _ := compile("marker[.]invalid")
	got := strings.Join(scanSecrets(root, markers), "\n")
	if !strings.Contains(got, "internal/srcrules/notes.md:1 contains a private marker") {
		t.Errorf("a marker in the rules folder was missed: %q", got)
	}
	if !strings.Contains(got, "internal/other/notes.md:2 looks like a quoted secret") {
		t.Errorf("a secret outside the rules folder was missed: %q", got)
	}
	if strings.Contains(got, "internal/srcrules/notes.md:2") {
		t.Error("deliberate rule fixtures were reported as secrets")
	}
}
