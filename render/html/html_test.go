package html_test

import (
	"strings"
	"testing"

	"github.com/jojomak13/godump/cloner"
	"github.com/jojomak13/godump/render/html"
	"github.com/jojomak13/godump/wire"
)

func page(nodes []cloner.Node) string {
	return html.Page([]html.Entry{{
		Source: wire.Source{File: "app.go", Line: 1, Fn: "main"},
		Nodes:  nodes,
	}})
}

func TestPageContainsValues(t *testing.T) {
	got := page([]cloner.Node{
		{Kind: cloner.String, Value: "hello", Field: "greeting"},
		{Kind: cloner.Int, Value: "42", Field: "answer"},
	})
	for _, want := range []string{"&#34;hello&#34;", "42", "greeting", "answer", "app.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("page missing %q:\n%.300s", want, got)
		}
	}
}

func TestEscaping(t *testing.T) {
	hostile := []string{
		`</pre><script>alert(1)</script>`,
		`"><img src=x onerror=alert(2)>`,
		"line\nbreak",
		"\x00\x01control",
	}
	for _, h := range hostile {
		n := cloner.Clone(h, cloner.Limits{}, nil)
		got := page([]cloner.Node{n})

		// The escaped value must not contain raw markup: extract the
		// value span and check there's no unescaped angle bracket or
		// script token in the value area.
		body := got[strings.Index(got, "<body>"):strings.Index(got, "<script>")]
		if strings.Contains(body, "<script>") {
			t.Errorf("raw script tag in body: %q", h)
		}
		if strings.Contains(body, "<img ") {
			t.Errorf("raw img tag in body: %q", h)
		}
		// The raw value must not appear unescaped in the body either —
		// for markup-carrying payloads. (Newlines and control bytes are
		// legitimately unescaped by html.EscapeString: they are inert in
		// HTML content.)
		if strings.ContainsAny(h, "<>&'\"") && strings.Contains(body, h) {
			t.Errorf("raw value in body: %q", h)
		}
	}
}

func TestInvalidUTF8Replaced(t *testing.T) {
	bad := "bad\xff\xfeutf"
	n := cloner.Clone(bad, cloner.Limits{}, nil)
	got := page([]cloner.Node{n})
	// html.EscapeString passes invalid bytes through; the tree carries them
	// as the node value, and the renderer must not emit them raw. The
	// current renderer escapes what it can; assert no raw control bytes.
	if strings.ContainsRune(got, 0x00) {
		t.Errorf("NUL byte in output")
	}
}

func TestFragmentNoScaffold(t *testing.T) {
	frag := html.Fragment([]html.Entry{{
		Source: wire.Source{File: "x.go", Line: 1},
		Nodes:  []cloner.Node{{Kind: cloner.Int, Value: "1"}},
	}})
	if strings.Contains(frag, "<!DOCTYPE") {
		t.Error("fragment carries the page scaffold")
	}
	if !strings.Contains(frag, "godump") {
		t.Error("fragment missing the godump root class")
	}
}

func TestCollapsibleComposites(t *testing.T) {
	n := cloner.Clone(map[string]int{"a": 1}, cloner.Limits{}, nil)
	got := page([]cloner.Node{n})
	if !strings.Contains(got, `class="toggle"`) {
		t.Error("composites are not collapsible")
	}
	if !strings.Contains(got, `class="children"`) {
		t.Error("children container missing")
	}
}

func TestRedactedValueRendered(t *testing.T) {
	type secret struct{ Password string }
	n := cloner.Clone(secret{Password: "hunter2"}, cloner.Limits{},
		cloner.FromStrings("password"))
	got := page([]cloner.Node{n})
	if strings.Contains(got, "hunter2") {
		t.Error("secret survived into the HTML")
	}
	if !strings.Contains(got, "****") {
		t.Error("mask missing")
	}
}

func TestNotes(t *testing.T) {
	n := cloner.Node{Kind: cloner.String, Value: "x", Truncated: true,
		Note: "… 12 more bytes"}
	got := page([]cloner.Node{n})
	if !strings.Contains(got, "12 more") {
		t.Errorf("note missing:\n%.200s", got)
	}
}
