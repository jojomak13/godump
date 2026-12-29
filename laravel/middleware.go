package laravel

import (
	"context"
	"errors"
	"strings"

	godump "github.com/jojomak13/godump"
	"github.com/jojomak13/godump/render/html"
	"go.laravel.com/web"
)

// Middleware collects godump.Dump calls for the request, forwards them to
// the configured sinks after the handler runs, and injects them into
// text/html responses. godump.DD's sentinel reaches the kernel's error
// rendering (a *web.PanicError that unwraps to godump.Stop) and is turned
// into the dumps page by RenderErrors, registered on the application.
type Middleware struct{}

// Handle implements web.Middleware.
func (Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	c := godump.NewCollector(godump.ConfigOf(r.Context()))
	r = r.WithContext(godump.WithCollector(r.Context(), c))

	res := next(r)

	// Forward every collected entry to the sinks: the dump server
	// (fail-open) and stderr as fallback.
	godump.Flush(c, requestContext(r))

	// In-page injection for HTML responses.
	if c.Len() > 0 && injectEnabled(r) && isHTML(res) {
		res = html.Inject(res, toHTMLEntries(c.Entries()))
	}
	return res
}

// RenderErrors turns godump.Stop panics (recovered by the kernel as
// *web.PanicError) into the dumps page. It is registered as an
// application-level Errors.Render hook by the package.
func RenderErrors(r *web.Request, err error) *web.Response {
	var stop godump.Stop
	if !errors.As(err, &stop) {
		return nil // fall through to default rendering
	}
	return web.HTML(html.Page(toHTMLEntries(stop.Collected)))
}

func injectEnabled(r *web.Request) bool {
	cfg := godump.ConfigOf(r.Context())
	return cfg != nil && cfg.InjectHTML
}

func isHTML(res *web.Response) bool {
	if res == nil {
		return false
	}
	ct := res.Header.Get("Content-Type")
	return strings.HasPrefix(ct, "text/html")
}

// requestContext extracts the request's context for flush metadata.
func requestContext(r *web.Request) context.Context {
	return r.Context()
}

// toHTMLEntries converts the root package's entries to the html renderer's.
func toHTMLEntries(entries []godump.Entry) []html.Entry {
	out := make([]html.Entry, len(entries))
	for i, e := range entries {
		out[i] = html.Entry{Source: e.Source, Nodes: e.Nodes}
	}
	return out
}
