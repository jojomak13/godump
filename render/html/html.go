// Package html renders cloned nodes as the VarDumper-style browser page:
// self-contained HTML, escaped values, light/dark themes, and a small
// embedded script for collapsing, searching, and copying.
package html

import (
	"html"
	"strings"

	"github.com/jojomak13/godump/cloner"
	"github.com/jojomak13/godump/wire"
	"go.laravel.com/web"
)

// Theme selects the color scheme of the page.
type Theme string

const (
	// Auto follows the browser's prefers-color-scheme.
	Auto Theme = "auto"
	// Light is the fixed light theme.
	Light Theme = "light"
	// Dark is the fixed dark theme.
	Dark Theme = "dark"
)

// Page renders the standalone dumps page for the given entries.
func Page(entries []Entry) string {
	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n")
	sb.WriteString("<title>godump</title>\n<style>" + css + "</style>\n</head>\n<body>\n")
	sb.WriteString(`<div class="godump" data-theme="auto">` + "\n")
	for _, e := range entries {
		sb.WriteString(`<div class="entry">` + "\n")
		sb.WriteString(`<div class="source">` + html.EscapeString(e.Source.String()) + `</div>` + "\n")
		for _, n := range e.Nodes {
			sb.WriteString(nodeHTML(n, 0))
		}
		sb.WriteString("</div>\n")
	}
	sb.WriteString("</div>\n<script>" + js + "</script>\n</body>\n</html>\n")
	return sb.String()
}

// Entry couples a dump's source with its node trees. The root package's
// Entry converts implicitly: Source is a wire.Source, whose String method
// renders the location.
type Entry struct {
	Source wire.Source
	Nodes  []cloner.Node
}

// Inject prepends the dumps fragment to a response's HTML page, splicing
// it in right after the opening <body> tag when the page has one so the
// document type stays first. The caller (the middleware) applies the
// result with res.WithBody, which fixes the content headers.
func Inject(res *web.Response, entries []Entry) *web.Response {
	return res.WithBody(web.HTML(spliceAfterOpeningBody(string(res.Body), Fragment(entries))))
}

// spliceAfterOpeningBody returns the page with fragment inside it: after
// the opening <body ...> tag when there is one, and before everything
// otherwise. A fragment ahead of a doctype puts browsers in quirks mode, so
// a body tag wins; the page itself is never dropped.
func spliceAfterOpeningBody(page, fragment string) string {
	if i := strings.Index(page, "<body"); i >= 0 {
		if j := strings.IndexByte(page[i:], '>'); j >= 0 {
			at := i + j + 1
			return page[:at] + "\n" + fragment + page[at:]
		}
	}
	return fragment + "\n" + page
}

// Fragment renders the injectable in-page block (no <html> scaffold).
func Fragment(entries []Entry) string {
	var sb strings.Builder
	sb.WriteString(`<div class="godump" data-theme="auto">` + "\n")
	for _, e := range entries {
		sb.WriteString(`<div class="entry">` + "\n")
		sb.WriteString(`<div class="source">` + html.EscapeString(e.Source.String()) + `</div>` + "\n")
		for _, n := range e.Nodes {
			sb.WriteString(nodeHTML(n, 0))
		}
		sb.WriteString("</div>\n")
	}
	sb.WriteString("</div>\n")
	return sb.String()
}

// nodeHTML renders one node; depth drives auto-collapse.
func nodeHTML(n cloner.Node, depth int) string {
	var sb strings.Builder
	sb.WriteString(`<div class="node ` + classFor(n) + `" data-depth="` + itoa(depth) + `">` + "\n")

	label := n.Field
	if label == "" {
		label = n.Key
	}
	if label != "" {
		sb.WriteString(`<span class="label">` + html.EscapeString(label) + `</span>: `)
	}

	switch n.Kind {
	case cloner.Struct, cloner.Ptr, cloner.Map, cloner.Slice, cloner.Array,
		cloner.Interface:
		summary := n.Type
		if n.Len > 0 {
			summary += " (" + itoa(n.Len) + ")"
		}
		if n.ID != 0 {
			summary += " #" + itoa(int(n.ID))
		}
		sb.WriteString(`<button class="toggle" aria-expanded="true">` +
			html.EscapeString(summary) + `</button>` + "\n")
		sb.WriteString(`<div class="children">` + "\n")
		for _, c := range n.Children {
			sb.WriteString(nodeHTML(c, depth+1))
		}
		sb.WriteString("</div>\n")
	default:
		sb.WriteString(`<span class="value ` + classFor(n) + `">` + valueHTML(n) + "</span>\n")
	}

	if n.Truncated || n.Note != "" && n.Note != "cast" {
		note := n.Note
		if note == "cast" {
			note = ""
		}
		if note != "" {
			sb.WriteString(`<div class="note">` + html.EscapeString(note) + "</div>\n")
		}
	}

	sb.WriteString("</div>\n")
	return sb.String()
}

func valueHTML(n cloner.Node) string {
	switch n.Kind {
	case cloner.String:
		return html.EscapeString(`"` + n.Value + `"`)
	case cloner.Ref:
		return html.EscapeString("&" + strings.TrimPrefix(n.Type, "*") +
			" #" + itoa(int(n.Ref)))
	case cloner.Nil:
		return "nil"
	default:
		return html.EscapeString(n.Value)
	}
}

func classFor(n cloner.Node) string {
	switch n.Kind {
	case cloner.String:
		return "string"
	case cloner.Int, cloner.Uint, cloner.Float:
		return "num"
	case cloner.Bool:
		return "bool"
	case cloner.Struct:
		return "struct"
	case cloner.Map:
		return "map"
	case cloner.Slice, cloner.Array:
		return "slice"
	case cloner.Ref:
		return "ref"
	default:
		return "other"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// css and js are embedded below.
const css = `
.godump{font:13px/1.5 ui-monospace,Menlo,monospace;color:#222;background:#f8f8f8;padding:12px;border-radius:6px}
.godump .entry{margin:0 0 18px}
.godump .source{color:#888;font-size:11px;margin-bottom:4px;white-space:pre-wrap}
.godump .node{margin-left:14px;position:relative}
.godump .node::before{content:"";position:absolute;left:-10px;top:0;bottom:0;border-left:1px solid #ddd}
.godump .label{color:#0645ad}
.godump .value.num{color:#b45309}
.godump .value.string{color:#16803c}
.godump .value.bool{color:#a21caf}
.godump .value.ref,.godump .note{color:#888}
.godump .note{font-style:italic;font-size:11px}
.godump .toggle{background:none;border:none;font:inherit;color:inherit;cursor:pointer;padding:0}
.godump .children.collapsed{display:none}
@media (prefers-color-scheme:dark){
 .godump[data-theme=auto]{color:#e6e6e6;background:#1e1e1e}
 .godump .node::before{border-color:#444}
 .godump .label{color:#7ab0ff}
 .godump .value.num{color:#e5a54b}
 .godump .value.string{color:#7dd97a}
 .godump .value.bool{color:#d68bd6}
}
`

const js = `
(function(){
 var root=document.currentScript.previousElementSibling;
 if(!root)return;
 root.querySelectorAll(".toggle").forEach(function(btn){
  btn.addEventListener("click",function(){
   var ch=btn.nextElementSibling;
   if(!ch)return;
   ch.classList.toggle("collapsed");
   btn.setAttribute("aria-expanded",ch.classList.contains("collapsed")?"false":"true");
  });
 });
})();
`
