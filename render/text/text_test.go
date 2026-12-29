package text_test

import (
	"strings"
	"testing"

	"github.com/jojomak13/godump/cloner"
	"github.com/jojomak13/godump/render/text"
)

func render(v any, opts text.Options) string {
	n := cloner.Clone(v, cloner.Limits{}, nil)
	var sb strings.Builder
	text.New(opts).Render(&sb, n)
	return sb.String()
}

func TestScalarsRender(t *testing.T) {
	tests := []struct{ name, want string }{
		{"int", "42"},
		{"string", `"hello"`},
		{"bool", "true"},
		{"nil", "nil"},
	}
	values := map[string]any{"int": 42, "string": "hello", "bool": true, "nil": nil}
	for _, tt := range tests {
		got := render(values[tt.name], text.Options{})
		if !strings.Contains(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestStructRenders(t *testing.T) {
	type point struct {
		X, Y int
	}
	got := render(point{1, 2}, text.Options{})
	for _, want := range []string{"X: 1", "Y: 2", "}"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestMapRendersSorted(t *testing.T) {
	got := render(map[int]string{10: "ten", 2: "two"}, text.Options{})
	i2 := strings.Index(got, "2:")
	i10 := strings.Index(got, "10:")
	if i2 < 0 || i10 < 0 {
		t.Fatalf("entries missing: %s", got)
	}
	if i2 > i10 {
		t.Errorf("not sorted: %s", got)
	}
}

func TestIndent(t *testing.T) {
	type inner struct{ A int }
	type outer struct{ B inner }
	got := render(outer{}, text.Options{})
	if !strings.Contains(got, "    A:") {
		t.Errorf("nested indent wrong:\n%s", got)
	}
}

func TestColorDisabledByDefault(t *testing.T) {
	got := render("x", text.Options{})
	if strings.Contains(got, "\x1b[") {
		t.Errorf("ANSI in plain mode: %q", got)
	}
}

func TestColorWhenEnabled(t *testing.T) {
	got := render("x", text.Options{Color: true})
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("no ANSI in color mode: %q", got)
	}
}

func TestRefRenders(t *testing.T) {
	type node struct {
		Next *node
	}
	a := &node{}
	a.Next = a
	got := render(a, text.Options{})
	if !strings.Contains(got, "#") {
		t.Errorf("no ref marker: %s", got)
	}
}

func TestIdentityBadgeInPlainMode(t *testing.T) {
	// The #n badge is deliberately kept in plain mode (like Symfony's
	// object handles): it's how a reader follows references.
	got := render([]int{1}, text.Options{})
	if !strings.Contains(got, "#1") {
		t.Errorf("id badge missing in plain mode: %s", got)
	}
}
