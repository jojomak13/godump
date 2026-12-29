# godump

<p align="center">
  <a href="https://pkg.go.dev/github.com/jojomak13/godump"><img src="https://pkg.go.dev/badge/github.com/jojomak13/godump.svg" alt="Go Reference"></a>
  <a href="https://github.com/jojomak13/godump/actions/workflows/ci.yml"><img src="https://github.com/jojomak13/godump/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/jojomak13/godump/releases/latest"><img src="https://img.shields.io/github/v/release/jojomak13/godump?display_name=tag&sort=semver" alt="Release"></a>
  <a href="https://github.com/jojomak13/godump/stargazers"><img src="https://img.shields.io/github/stars/jojomak13/godump?style=flat" alt="GitHub stars"></a>
  <a href="https://github.com/jojomak13/godump/blob/main/LICENSE.md"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/made%20with-Go-00ADD8?logo=go&logoColor=white" alt="Made with Go"></a>
</p>

Symfony VarDumper for [Laravel for Go](https://laravel.com/go): dump any
value — in a handler, a job, a command, or a test — and see it rendered in
your terminal or your browser. Production-safe by design: fail-open
everywhere, off outside debug, secret-field redaction on by default.

```shell
go get github.com/jojomak13/godump@0.3.0
```

Requires Go 1.27+. Framework integration supports `go.laravel.com` v0.7.0
(Laravel for Go 0.x, beta). The core (`godump`, `cloner`, `render`,
`server`, `wire`) is dependency-free and works in any Go program.

## Quickstart (plain Go)

```go
import "github.com/jojomak13/godump"

godump.Dump(nil, order)      // renders to stderr, colorized when a terminal
godump.DD(nil, order)        // dump and die
out := godump.Sdump(order)   // string form, for tests
godump.Fdump(w, order)       // render to a writer, plain mode
```

Dumps walk values deeply and safely:

- **Cycles terminate** — self-referential structures render as `#n`
  references, never infinite recursion.
- **Everything is bounded** — depth (7), item count (2500), and string
  length (8192) caps, each reported honestly (`… 12,431 more`).
- **Maps are sorted** — output is deterministic and diffable.
- **Unexported fields are shown** — read via reflection without panics.
- **No side effects** — no user method is called (except an opt-in
  `DebugInfo`), no channel is drained, no value is mutated.
- **Panics are contained** — a panicking caster or Stringer key becomes a
  note in the dump, never a crash.

## Quickstart (Laravel for Go)

List the package in `bootstrap/app.go`:

```go
import godumplaravel "github.com/jojomak13/godump/laravel"

laravel.Options{
    Packages: []laravel.Package{godumplaravel.New(nil)},
}
```

The package activates when `APP_DEBUG=true` (override with
`GODUMP_ENABLED`). Then, anywhere with a context — handlers (`r`), queued
jobs, listeners, commands, scheduled tasks, tests (`client.Context()`):

```go
godump.Dump(r, order)     // collected for the request
godump.DD(r, order)       // the response becomes the dumps page
```

### Where dumps go

1. **The dump server** (default `127.0.0.1:9912` in debug): run
   `laravel godump:serve` in a second terminal and every dump arrives there
   with its source location (`file:line`, function name) and request
   metadata. The server never receives your app's errors: a dead or slow
   server is a silent miss, the request continues.
2. **The page**: dumps on `text/html` requests are injected into the
   response (disable with `GODUMP_INJECT=false`; JSON responses are never
   touched).
3. **stderr**: when no server is configured or reachable.

`godump:serve` traps Ctrl+C and exits cleanly. For non-Laravel programs,
the same listener ships as a standalone binary:

```shell
go run github.com/jojomak13/godump/cmd/godump-server [addr]
```

### `dd`

In an HTTP request, `godump.DD(r, v)` renders the dumps page as the
response — implemented through the framework's error rendering
(`web.Errors{Render}`), so it works at any call depth with only the context
in scope. Anywhere else it prints to stderr and exits 1. Don't leave `DD`
in committed code, the same advice Symfony gives.

### Configuration

| Variable | Default | Meaning |
|---|---|---|
| `GODUMP_ENABLED` | `APP_DEBUG` | master switch |
| `GODUMP_SERVER` | `127.0.0.1:9912` in debug, `""` in production | dump server address |
| `GODUMP_THEME` | `auto` | `light` / `dark` for HTML output |
| `GODUMP_INJECT` | `true` | inject dumps into HTML responses |
| `GODUMP_REDACT` | `password,passwd,secret,token,api_key,private_key` | comma-separated field names masked as `****`; empty disables |

Applications can override any knob in code:

```go
godumplaravel.New(func(cfg *godump.Config) {
    cfg.MaxDepth = 10
    cfg.RedactFields = append(cfg.RedactFields, "card_number")
})
```

### Production safety

- The package is dormant outside debug mode unless explicitly enabled.
- Dump forwarding is fail-open: no server, slow server, or renderer error
  can fail a request, job, or test.
- Common secret field names are masked by default.
- `Sync.Locker`, channel, and func values are shown descriptively, never
  invoked.

## Extending: casters

Teach the cloner how to present your types (the Go analog of
`__debugInfo()`):

```go
cloner.RegisterCaster(reflect.TypeOf(Cart{}), func(v reflect.Value) []cloner.Field {
    cart := v.Interface().(Cart)
    return []cloner.Field{
        {Name: "total", Value: cart.Total()},
        {Name: "items", Value: cart.Items},
    }
})
```

Or implement `DebugInfo` on the type itself:

```go
func (c Cart) DebugInfo() any {
    return map[string]any{"total": c.Total(), "items": len(c.Items)}
}
```

Both are panic-recovered; both keep cycle detection and caps.

## Architecture

```
godump            public API: Dump/DD/Sdump/Fdump, collectors, config seam
├── cloner        value → Node trees (cycles, caps, casters, determinism)
├── render/text   terminal renderer (ANSI / plain)
├── render/html   browser page + injectable fragment (escaped, themed)
├── wire          dump-server wire format + fail-open sender (leaf)
├── server        TCP listener, NDJSON frames, concurrent renderers
├── laravel       the ONLY package importing go.laravel.com
└── cmd/godump-server   standalone server binary
```

Import rules: `cloner`, `render`, `server`, `wire` are standard-library
only; all framework coupling lives in `laravel/`. The wire protocol is
godump's own (versioned NDJSON, `"v":1`) — deliberately not Symfony's; PHP
parity is out of scope.

## Development

```shell
make check   # gofmt, go vet, go test -race ./...
```

### Releasing

Releases are driven by [CHANGELOG.md](CHANGELOG.md):

1. **Merge to `main`** — CI runs `make check`, then a draft GitHub
   release is created (or updated) for the top version in the changelog,
   with the section's notes as the release body. `1.2.3-rc.1`-style
   versions are marked prereleases.
2. **Publish the release** — the tag is created, then the Go module proxy
   is warmed (`proxy.golang.org`) and the version verified installable
   with `go get`. pkg.go.dev picks it up from the proxy within minutes:
   <https://pkg.go.dev/github.com/jojomak13/godump>.

So the release ritual is: move entries under `## [Unreleased]` to a new
`## [x.y.z]` heading, merge, publish the draft.

## License

MIT — see [LICENSE.md](LICENSE.md).
