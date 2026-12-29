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
