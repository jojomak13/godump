// Package godump is a debugging and variable inspection library for Laravel
// for Go, modeled on Symfony's VarDumper developer experience.
//
// The basics, in any Go program:
//
//	godump.Dump(ctx, order)      // renders to stderr (color when terminal)
//	godump.DD(ctx, order)        // dump and die
//	godump.Sdump(order)          // string form, for tests
//	godump.Fdump(w, order)       // render to a writer, plain mode
//
// In a Laravel Go application with the github.com/jojomak13/godump/laravel
// package registered, dumps are collected per request and forwarded to the
// configured sinks (dump server, in-page HTML, stderr), and godump.DD
// renders the dumps page as the HTTP response.
package godump

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jojomak13/godump/cloner"
	"github.com/jojomak13/godump/render/text"
	"github.com/jojomak13/godump/wire"
)

// Version is the wire-protocol version of dump frames.
const Version = wire.Version

// Config is the runtime knob set. The zero value is safe defaults.
type Config struct {
	// Server is the dump-server address ("127.0.0.1:9912"). Empty = no
	// server; a dead server is a silent miss, never an error.
	Server string

	// Theme is "auto", "light", or "dark" for HTML rendering.
	Theme string

	// InjectHTML adds collected dumps to text/html responses.
	InjectHTML bool

	// RedactFields masks these field names (case-insensitive, exact) in
	// clone output.
	RedactFields []string

	// MaxDepth, MaxItems, MaxString override clone limits; 0 = defaults.
	MaxDepth  int
	MaxItems  int
	MaxString int
}

func (c *Config) limits() cloner.Limits {
	if c == nil {
		return cloner.Limits{}
	}
	return cloner.Limits{
		MaxDepth:  c.MaxDepth,
		MaxItems:  c.MaxItems,
		MaxString: c.MaxString,
	}
}

func (c *Config) redaction() cloner.Redaction {
	if c == nil || len(c.RedactFields) == 0 {
		return nil
	}
	return cloner.FromStrings(c.RedactFields...)
}

// DefaultRedactFields is the built-in redaction list (case-insensitive,
// exact field names).
var DefaultRedactFields = []string{
	"password", "passwd", "secret", "token", "api_key", "private_key",
}

// Stop is the sentinel panic value DD raises to abort a request. The
// route's panic recovery turns it into the dumps page through the laravel
// package's installed error hook; in plain Go, DD exits instead.
//
// Stop also implements error semantics through the framework's Errors
// plumbing: a PanicError unwraps to it, and the error renderer's hook
// (the laravel package's RenderErrors) answers with the dumps page.
type Stop struct {
	// Collected holds the dumps already collected for this request,
	// including DD's own.
	Collected []Entry
}

// Error implements error, so a recovered *web.PanicError unwraps to it.
func (s Stop) Error() string { return "godump: stop" }

// Entry is one Dump/DD call's collected payload.
type Entry struct {
	Source Source
	Nodes  []cloner.Node
}

// Source describes where a dump call came from.
type Source = wire.Source

// ---- context plumbing ----------------------------------------------

type ctxKey struct{}

// WithCollector returns a context carrying c as this request's sink.
func WithCollector(ctx context.Context, c *Collector) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// CollectorOf returns the request's collector, or nil.
func CollectorOf(ctx context.Context) *Collector {
	c, _ := ctx.Value(ctxKey{}).(*Collector)
	return c
}

// Collector is a request-scoped, mutex-guarded dump sink. Create one with
// NewCollector and attach it to a request's context with WithCollector.
type Collector struct {
	mu       sync.Mutex
	entries  []Entry
	rendered bool
	config   *Config
}

// NewCollector builds a request collector bound to a configuration (nil
// config = plain defaults).
func NewCollector(config *Config) *Collector {
	return &Collector{config: config}
}

// Len reports how many dump calls have been collected.
func (c *Collector) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Entries returns a copy of the collected entries.
func (c *Collector) Entries() []Entry {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Entry, len(c.entries))
	copy(out, c.entries)
	return out
}

// MarkRendered flags this collector's entries as already drawn — the
// laravel package's error renderer calls it when godump.DD's dumps become
// the HTTP response, so the request middleware doesn't draw them twice.
func (c *Collector) MarkRendered() {
	c.mu.Lock()
	c.rendered = true
	c.mu.Unlock()
}

// Rendered reports whether MarkRendered was called; a nil collector never
// rendered anything.
func (c *Collector) Rendered() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rendered
}

// add clones the values and appends one entry.
func (c *Collector) add(source Source, values ...any) {
	nodes := make([]cloner.Node, len(values))
	cfg := c.config
	for i, v := range values {
		nodes[i] = cloner.Clone(v, cfg.limits(), cfg.redaction())
	}
	c.mu.Lock()
	c.entries = append(c.entries, Entry{Source: source, Nodes: nodes})
	c.mu.Unlock()
}

// ---- configuration seam --------------------------------------------

var configLookup atomic.Pointer[func(context.Context) (*Config, bool)]

// Use installs a context-derived configuration lookup. Call it once, at
// startup — the laravel package's Register does this. Without Use, the
// plain-Go default applies: stderr rendering, no server.
func Use(lookup func(context.Context) (*Config, bool)) {
	configLookup.Store(&lookup)
}

func lookup(ctx context.Context) *Config {
	if fn := configLookup.Load(); fn != nil {
		if cfg, ok := (*fn)(ctx); ok {
			return cfg
		}
	}
	return nil
}

// ConfigOf returns the configuration installed for ctx, or nil.
func ConfigOf(ctx context.Context) *Config {
	return lookup(ctx)
}

// ---- the sink resolution chain --------------------------------------

// sink is where a dump goes when no collector is present.
type sink interface {
	render(e Entry)
}

// stderrSink is the default, plain-Go sink.
type stderrSink struct {
	color bool
}

func (s stderrSink) render(e Entry) {
	r := text.New(text.Options{Color: s.color})
	renderEntry(os.Stderr, r, e)
}

func renderEntry(w io.Writer, r *text.Renderer, e Entry) {
	if e.Source.File != "" {
		fmt.Fprintln(w, e.Source.String())
	}
	r.RenderMany(w, e.Nodes)
	fmt.Fprintln(w)
}

// ---- public entry points --------------------------------------------

// Dump clones each value and renders it to the active sink. With a
// collector in ctx (a Laravel request, job, command, or test), dumps are
// collected there and forwarded by the request's flush; otherwise they
// render to stderr, colorized when stderr is a terminal. A nil ctx is
// treated as context.Background(). Dump never returns an error and never
// panics past its own recovery.
func Dump(ctx context.Context, values ...any) {
	if ctx == nil {
		ctx = context.Background()
	}
	src := callerSource(1)
	if c := CollectorOf(ctx); c != nil {
		c.add(src, values...)
		return
	}
	cfg := lookup(ctx)
	e := Entry{Source: src, Nodes: cloneAll(cfg, values)}
	if cfg != nil && cfg.Server != "" {
		serverForward(cfg.Server, e) // fail-open; stderr is the fallback
	} else {
		defaultSink().render(e)
	}
}

// DD dumps, then dies. In an HTTP request carrying a collector, it panics
// with Stop: the route's panic recovery hands it to the laravel package's
// error hook, which renders the dumps page (200, text/html) — code between
// DD and the recovery never runs, and the request middleware leaves the
// drawn page alone. Anywhere else, it renders to stderr and exits 1.
func DD(ctx context.Context, values ...any) {
	Dump(ctx, values...)
	if c := CollectorOf(ctx); c != nil {
		panic(Stop{Collected: c.Entries()})
	}
	os.Exit(1)
}

// Sdump renders values to a string in plain (no-color) mode. For tests.
func Sdump(values ...any) string {
	var sb strings.Builder
	nodes := cloneAll(nil, values)
	r := text.New(text.Options{})
	r.RenderMany(&sb, nodes)
	return sb.String()
}

// Fdump renders values to w in plain (no-color) form.
func Fdump(w io.Writer, values ...any) {
	nodes := cloneAll(nil, values)
	r := text.New(text.Options{})
	r.RenderMany(w, nodes)
}

// ---- helpers --------------------------------------------------------

func cloneAll(cfg *Config, values []any) []cloner.Node {
	nodes := make([]cloner.Node, len(values))
	for i, v := range values {
		nodes[i] = cloner.Clone(v, cfg.limits(), cfg.redaction())
	}
	return nodes
}

// callerSource captures file:line and function of the caller skip frames
// above Dump/DD.
func callerSource(skip int) Source {
	pc, file, line, ok := runtime.Caller(skip + 1)
	if !ok {
		return Source{}
	}
	fn := ""
	if f := runtime.FuncForPC(pc); f != nil {
		fn = f.Name()
	}
	return Source{File: file, Line: line, Fn: fn}
}

// defaultSink is the stderr printer, TTY-aware.
func defaultSink() sink {
	return stderrSink{color: isTerminal(os.Stderr)}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// ---- server forwarding (fail-open) -------------------------------------

// serverForward (server_hook.go) dials the dump server through the wire
// package; a dead or slow server is a silent miss.

// Flush forwards a collector's entries to the configured sinks: the dump
// server when one is configured, stderr otherwise. It is the middleware's
// after-handler step and the OnFinish hook for background work.
// Flush forwards every entry the collector holds to its sink: the dump
// server when one is configured (a dead server is a silent miss), stderr
// otherwise. It returns true only when every entry reached a live dump
// server — callers can leave the HTTP response clean, knowing the dumps
// were already shown in the server's terminal.
func Flush(c *Collector, ctx context.Context) bool {
	if c == nil {
		return true
	}
	cfg := lookup(ctx)
	entries := c.Entries()
	if len(entries) == 0 {
		return true
	}
	if cfg != nil && cfg.Server != "" {
		return Forward(cfg.Server, entries)
	}
	for _, e := range entries {
		defaultSink().render(e)
	}
	return false
}

// Forward sends entries to the dump server at addr and reports whether
// every send — one frame per entry — succeeded. A silent miss (unreachable
// server, lazy listener) is reported as false, never an error.
func Forward(server string, entries []Entry) bool {
	for _, e := range entries {
		if serverForward(server, e) != nil {
			return false
		}
	}
	return true
}

// stopName is used by the laravel middleware to match the sentinel.
func stopName() string { return "godump.Stop" }
