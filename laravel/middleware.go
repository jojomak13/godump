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
// text/html responses. godump.DD's sentinel is recovered inside the route
// (a *web.PanicError that unwraps to godump.Stop, rendered before Next
// returns) and is turned into the dumps page by RenderErrors, registered
// on the application — Handle then leaves the drawn page alone.
type Middleware struct{}

// Handle implements web.Middleware.
func (Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	c := godump.NewCollector(godump.ConfigOf(r.Context()))
	r = r.WithContext(godump.WithCollector(r.Context(), c))

	res := next(r)

	// A godump.DD already answered with the dumps page (RenderErrors drew
	// these entries before Next returned); forwarding them to the sinks or
	// injecting them again would draw the page twice.
	if c.Rendered() {
		return res
	}

	// Forward every collected entry to the sinks: the dump server
	// (fail-open) and stderr as fallback. delivered reports the dumps
	// reached a live server — anything less falls back to in-page
	// injection below, so a dump is never lost, just shown in the page.
	delivered := godump.Flush(c, requestContext(r))

	if c.Len() > 0 && !delivered && injectEnabled(r) && isHTML(res) {
		res = html.Inject(res, toHTMLEntries(c.Entries()))
	}
	return res
}

// RenderErrors answers a godump.DD: with a live dump server (godump:serve
// running, GODUMP_SERVER set), every collected dump is forwarded there and
// the response is empty — the developer reads the dumps in the server's
// terminal; otherwise the dumps render as the styled HTML page. It is
// registered as an application-level Errors.Render hook by the package.
func RenderErrors(r *web.Request, err error) *web.Response {
	var stop godump.Stop
	if !errors.As(err, &stop) {
		return nil // fall through to default rendering
	}
	if c := godump.CollectorOf(r.Context()); c != nil {
		c.MarkRendered()
	}
	if cfg := godump.ConfigOf(r.Context()); cfg != nil && cfg.Server != "" &&
		godump.Forward(cfg.Server, stop.Collected) {
		return web.Text("") // the dump server took them; nothing to draw
	}
	return web.HTML(html.Page(toHTMLEntries(stop.Collected)))
}

// IgnoreStop keeps godump.DD's sentinel out of the kernel's error report,
// so it is neither logged as a fault (an ERROR line with method, path,
// location, type, and the panic's stack) nor passed to the application's
// Report hooks — a deliberate dump-and-die is a developer at work, not a
// fault. It is registered as an application-level Errors.Ignore by the
// package; anything unwrapping to Stop matches.
func IgnoreStop(err error) bool {
	var stop godump.Stop
	return errors.As(err, &stop)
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
