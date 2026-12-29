// Package laravel wires godump into a Laravel for Go application: it
// registers the dump collector middleware, the godump:serve command, and
// the environment knobs. This is the only godump package that imports
// go.laravel.com.
//
// Install by listing the package in bootstrap/app.go:
//
//	laravel.Options{
//		Packages: []laravel.Package{godumplaravel.New(nil)},
//	}
package laravel

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	godump "github.com/jojomak13/godump"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/web"
)

// Package registers godump's middleware and command on a Laravel app.
type Package struct {
	// overrides are application-provided config overrides, applied over
	// the environment defaults.
	overrides func(*godump.Config)
}

// New builds the package with application overrides. The zero Package uses
// environment defaults and activates only in debug. The overrides callback
// runs after environment variables are read, so it can flip any knob.
func New(overrides func(*godump.Config)) *Package {
	return &Package{overrides: overrides}
}

// Register implements laravel.Package. It is idempotent: the same
// registrations every time.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg, err := p.config(env, app.Config())
	if err != nil {
		return fmt.Errorf("godump: %w", err)
	}
	if cfg == nil {
		return nil // disabled (production, no override)
	}

	godump.Use(func(ctx context.Context) (*godump.Config, bool) {
		return cfg, true
	})

	app.Middleware(func(m *laravel.Middleware) {
		m.Web.Append(Middleware{})
		m.API.Append(Middleware{})
	})

	// Render godump.Stop (DD's sentinel, unwrapped from *web.PanicError)
	// as the dumps page instead of a 500, and keep the deliberate die out
	// of the kernel's fault report: no ERROR log line per DD, and none of
	// the application's Report hooks see it.
	app.Errors(web.Errors{Render: RenderErrors, Ignore: IgnoreStop})

	app.Commands(ServeCommand{Config: cfg})
	return nil
}

// config resolves the effective configuration. A nil result means the
// package stays dormant.
func (p *Package) config(env *config.Env, appCfg *config.Config) (*godump.Config, error) {
	cfg := &godump.Config{}

	// Enabled: default mirrors the application's debug flag.
	enabled := appCfg.App.Debug
	if s, ok := env.Lookup("GODUMP_ENABLED"); ok && s != "" {
		v, err := parseBool(s)
		if err != nil {
			return nil, err
		}
		enabled = v
	}
	if !enabled {
		return nil, nil
	}

	// Server.
	cfg.Server = "127.0.0.1:9912"
	if s, ok := env.Lookup("GODUMP_SERVER"); ok && s != "" {
		cfg.Server = s
	}

	// Theme.
	cfg.Theme = "auto"
	if s, ok := env.Lookup("GODUMP_THEME"); ok && s != "" {
		switch s {
		case "auto", "light", "dark":
			cfg.Theme = s
		default:
			return nil, errors.New("GODUMP_THEME must be auto, light, or dark")
		}
	}

	// In-page injection.
	cfg.InjectHTML = true
	if s, ok := env.Lookup("GODUMP_INJECT"); ok && s != "" {
		v, err := parseBool(s)
		if err != nil {
			return nil, err
		}
		cfg.InjectHTML = v
	}

	// Redaction.
	cfg.RedactFields = slices.Clone(godump.DefaultRedactFields)
	if s, ok := env.Lookup("GODUMP_REDACT"); ok {
		if strings.TrimSpace(s) == "" {
			cfg.RedactFields = nil
		} else {
			fields := strings.Split(s, ",")
			for i, f := range fields {
				fields[i] = strings.TrimSpace(f)
			}
			cfg.RedactFields = fields
		}
	}

	if p.overrides != nil {
		p.overrides(cfg)
	}

	return cfg, nil
}

func parseBool(s string) (bool, error) {
	v, err := strconv.ParseBool(strings.TrimSpace(s))
	if err != nil {
		return false, errors.New("must be true or false")
	}
	return v, nil
}
