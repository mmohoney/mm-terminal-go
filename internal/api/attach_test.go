package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBodyIncludesAttachments(t *testing.T) {
	p := &Post{Message: "hi", Props: json.RawMessage(`{"attachments":[{"pretext":"pre","title":"T","title_link":"https://x.test","text":"line1\nline2","fields":[{"title":"F","value":3}],"footer":"foot"}]}`)}
	b := p.Body()
	for _, w := range []string{"hi", "> pre", "> T (https://x.test)", "> line1", "> line2", "> **F:** 3", "> foot"} {
		if !strings.Contains(b, w) {
			t.Errorf("missing %q in %q", w, b)
		}
	}
}

func TestParseServer(t *testing.T) {
	if _, err := ParseServer("http://x.test"); err == nil {
		t.Error("http must be rejected")
	}
	if u, err := ParseServer("x.test/"); err != nil || u != "https://x.test" {
		t.Errorf("got %q %v", u, err)
	}
}
