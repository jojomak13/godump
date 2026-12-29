package laravel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	godump "github.com/jojomak13/godump"
	godumplaravel "github.com/jojomak13/godump/laravel"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// newApp builds an application with the godump package registered, routes
// built by the given closure, and the given environment overrides.
func newApp(t *testing.T, routes func(route *routing.Router), env map[string]string) *laraveltest.Client {
	t.Helper()

	options := laravel.Options{
		Packages: []laravel.Package{godumplaravel.New(nil)},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, cfg *config.Config) {
				routes(route)
			},
		},
	}

	// The ambient dump server must never leak into a test: a godump:serve
	// left running on the machine's default port would receive the dumps
	// and change what every test sees in the response. A blank
	// GODUMP_SERVER resolves to that default port, so any test that does
	// not bring its own listener points at a dead address instead.
	if strings.TrimSpace(env["GODUMP_SERVER"]) == "" {
		dead := make(map[string]string, len(env)+1)
		for k, v := range env {
			dead[k] = v
		}
		dead["GODUMP_SERVER"] = "127.0.0.1:1"
		env = dead
	}

	with := []laraveltest.Option{}
	if len(env) > 0 {
		with = append(with, laraveltest.Env(env))
	}

	return laraveltest.New(t, options, with...)
}

func TestDumpAppearsInResponse(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "hello-from-handler")
			return web.HTML("<html><body>done</body></html>")
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	res := client.Get("/dump")
	res.AssertOK()

	body := res.Body
	if !strings.Contains(body, "hello-from-handler") {
		t.Errorf("dump missing from response body:\n%s", body)
	}
	// Injection splices the fragment in; it never replaces the page.
	if !strings.Contains(body, "done") {
		t.Errorf("page content lost when injecting:\n%s", body)
	}
}

func TestDDReturnsDumpsPage(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dd", func(r *web.Request) *web.Response {
			godump.DD(r, "dd-value")
			return nil // unreachable: DD panics with Stop
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	res := client.Get("/dd")
	res.AssertOK()

	body := res.Body
	if !strings.Contains(body, "dd-value") {
		t.Errorf("DD page missing value:\n%s", body)
	}
	// The dumps page carries its own styles and script; a bare fragment
	// (no <style>) or the same values drawn twice means the middleware
	// re-processed a page RenderErrors had already rendered.
	if !strings.Contains(body, "<style>") {
		t.Errorf("DD page lost its styles:\n%s", body)
	}
	if n := strings.Count(body, "dd-value"); n != 1 {
		t.Errorf("dd-value drawn %d times, want 1:\n%s", n, body)
	}
}

// The die's sentinel must not surface as an application fault: without
// the Ignore hook the kernel logs an ERROR line with a stack for every
// godump.DD, and every Report hook — an error metric, a tracker —
// counts it.
func TestDDIsNotReported(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dd", func(r *web.Request) *web.Response {
			godump.DD(r, "quiet-value")
			return nil
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	client.Get("/dd").AssertOK()
	client.AssertNothingReported()
}

// The browser dumps page is the fallback: with no dump server
// (GODUMP_SERVER dead), a die still answers with the styled page.
func TestDDFallsBackToPageWhenServerDown(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dd", func(r *web.Request) *web.Response {
			godump.DD(r, "dd-fallback-value")
			return nil
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": "127.0.0.1:1"})

	res := client.Get("/dd").AssertOK()
	if !strings.Contains(res.Body, "dd-fallback-value") {
		t.Errorf("DD page missing value:\n%s", res.Body)
	}
	if !strings.Contains(res.Body, "<style>") {
		t.Errorf("DD fallback page lost its styles:\n%s", res.Body)
	}
}

func TestJSONRouteNotInjected(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/api/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "should-not-appear-in-body")
			return web.JSON(map[string]string{"ok": "yes"})
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	res := client.Get("/api/dump")
	res.AssertOK()

	body := res.Body
	if strings.Contains(body, "godump") {
		t.Errorf("HTML injected into JSON response:\n%s", body)
	}
	if !strings.Contains(body, `"ok":"yes"`) {
		t.Errorf("JSON body wrong: %s", body)
	}
}

func TestDeadServerDoesNotFailRequest(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "value")
			return web.HTML("<html><body>done</body></html>")
		})
	}, map[string]string{
		"GODUMP_ENABLED": "true",
		"GODUMP_SERVER":  "127.0.0.1:1", // nothing listens here
	})

	res := client.Get("/dump")
	res.AssertOK()
}

func TestProductionDisabled(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "never-injected")
			return web.Text("done")
		})
	}, map[string]string{"GODUMP_ENABLED": "false"})

	res := client.Get("/dump")
	res.AssertOK()
	if strings.Contains(res.Body, "godump") {
		t.Errorf("disabled package still injected HTML:\n%s", res.Body)
	}
}

func TestRedactionMasked(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, struct{ Password string }{Password: "hunter2"})
			return web.HTML("<html><body>done</body></html>")
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	res := client.Get("/dump")
	res.AssertOK()
	body := res.Body
	if strings.Contains(body, "hunter2") {
		t.Errorf("password leaked:\n%s", body)
	}
}

func TestStatusCodes(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "x")
			return web.Text("done").WithStatus(http.StatusAccepted)
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	client.Get("/dump").AssertStatus(http.StatusAccepted)
}

func TestBackgroundWorkDumpsDoNotPanic(t *testing.T) {
	client := newApp(t, func(route *routing.Router) {
		route.Get("/bg", func(r *web.Request) *web.Response {
			r.Background(func(ctx context.Context) error {
				godump.Dump(ctx, "from-background")
				return nil
			})
			return web.Text("done")
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ""})

	res := client.Get("/bg")
	res.AssertOK()
}
