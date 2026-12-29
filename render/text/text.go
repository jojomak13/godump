// Package text renders cloned nodes as terminal output: colored, indented,
// Symfony-CliDumper-shaped. Plain mode (no ANSI) serves pipes and golden
// tests.
package text

import (
	"fmt"
	"io"
	"strings"

	"github.com/jojomak13/godump/cloner"
)

// Options control one render.
type Options struct {
	// Color enables ANSI escapes. The caller decides (TTY detection lives
	// in the root package); text itself stays dependency-free.
	Color bool
	// Indent is the unit of indentation per level, default two spaces.
	Indent string
}

func (o Options) indent() string {
	if o.Indent == "" {
		return "  "
	}
	return o.Indent
}

// Renderer writes node trees as terminal text.
type Renderer struct {
	opts Options
}

// New returns a renderer with the given options.
func New(opts Options) *Renderer {
	return &Renderer{opts: opts}
}

// Render writes one value's tree, prefixed by a header line.
func (r *Renderer) Render(w io.Writer, node cloner.Node) {
	var b strings.Builder
	r.node(&b, node, 0)
	fmt.Fprint(w, b.String())
}

// RenderMany writes several trees, one per value, separated by a blank line.
func (r *Renderer) RenderMany(w io.Writer, nodes []cloner.Node) {
	for i, n := range nodes {
		if i > 0 {
			fmt.Fprintln(w)
		}
		r.Render(w, n)
	}
}

func (r *Renderer) node(b *strings.Builder, n cloner.Node, depth int) {
	r.line(b, n, depth)
}

// line renders one node as a single logical line (composites open a block).
func (r *Renderer) line(b *strings.Builder, n cloner.Node, depth int) {
	pad := strings.Repeat(r.opts.indent(), depth)

	// A pointer to a single composite folds into one header: the child's
	// header under the pointer's identity, so "User { #1 … }" renders once.
	if n.Kind == cloner.Ptr && len(n.Children) == 1 && isComposite(n.Children[0]) {
		merged := n.Children[0]
		merged.ID = n.ID
		r.line(b, merged, depth)
		return
	}

	// header: type / length summary
	var header string
	switch n.Kind {
	case cloner.Struct:
		header = n.Type + " {"
	case cloner.Map, cloner.Slice, cloner.Array:
		header = fmt.Sprintf("%s (len %d) {", n.Type, n.Len)
	case cloner.Ptr:
		header = fmt.Sprintf("*%s {", strings.TrimPrefix(n.Type, "*"))
	case cloner.Interface:
		header = "interface {"
	case cloner.Chan:
		header = fmt.Sprintf("%s (len %d, cap %d)", n.Type, n.Len, n.Cap)
	case cloner.Bytes:
		header = fmt.Sprintf("bytes (len %d) %q", n.Len, n.Value)
	case cloner.Func:
		header = fmt.Sprintf("func %s", n.Value)
	default:
		// scalars render inline with their prefix label if any
		if n.Field != "" || n.Key != "" {
			b.WriteString(pad + r.label(n) + r.scalar(n) + "\n")
			return
		}
		b.WriteString(pad + r.scalar(n) + "\n")
		return
	}

	if n.ID != 0 {
		header += fmt.Sprintf(" #%d", n.ID)
	}
	if n.Truncated {
		header += " …"
	}
	b.WriteString(pad + header + "\n")

	// children
	for _, c := range n.Children {
		r.line(b, c, depth+1)
	}

	// closing brace
	switch n.Kind {
	case cloner.Struct, cloner.Map, cloner.Slice, cloner.Array, cloner.Ptr,
		cloner.Interface:
		b.WriteString(pad + "}" + "\n")
	}

	if n.Note != "" && n.Note != "cast" {
		b.WriteString(pad + r.color(note, n.Note) + "\n")
	}
}

func isComposite(n cloner.Node) bool {
	switch n.Kind {
	case cloner.Struct, cloner.Map, cloner.Slice, cloner.Array, cloner.Interface:
		return true
	}
	return false
}

func (r *Renderer) label(n cloner.Node) string {
	if n.Field != "" {
		return r.color(key, n.Field+": ")
	}
	if n.Key != "" {
		return r.color(key, n.Key+": ")
	}
	return ""
}

func (r *Renderer) scalar(n cloner.Node) string {
	switch n.Kind {
	case cloner.Nil:
		return r.color(dim, "nil")
	case cloner.Ref:
		return r.color(dim, fmt.Sprintf("&%s #%d", strings.TrimPrefix(n.Type, "*"), n.Ref))
	case cloner.Bool:
		return r.color(ctrue, n.Value)
	case cloner.Int:
		return r.color(num, n.Value)
	case cloner.Uint:
		return r.color(num, n.Value)
	case cloner.Float:
		return r.color(num, n.Value)
	case cloner.String:
		return r.color(str, fmt.Sprintf("%q", n.Value)) + r.lenNote(n)
	case cloner.Func, cloner.Chan:
		return r.color(dim, n.Value)
	default:
		if n.Value != "" {
			return r.color(str, n.Value)
		}
		return r.color(dim, n.Kind.String())
	}
}

func (r *Renderer) lenNote(n cloner.Node) string {
	if n.Truncated {
		return " " + r.color(dim, fmt.Sprintf("… %s", n.Note))
	}
	return ""
}

// ANSI palette: 256-color codes, tuned for Symfony's look.
const (
	esc   = "\x1b["
	reset = "\x1b[0m"
)

type colorCode string

const (
	num   colorCode = "38;5;209" // orange
	str   colorCode = "38;5;114" // green
	key   colorCode = "38;5;39"  // blue
	dim   colorCode = "38;5;245" // gray
	ctrue colorCode = "38;5;170" // magenta
	note  colorCode = "38;5;214" // yellow
)

func (r *Renderer) color(c colorCode, s string) string {
	if !r.opts.Color {
		return s
	}
	return esc + string(c) + "m" + s + reset
}
