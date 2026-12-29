# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.3.0] - 2026-12-29

### Added

- A running dump server now owns dump-and-die: `godump.DD` forwards every
  collected dump to `godump:serve` (or a `GODUMP_SERVER` address) and
  answers the browser with an empty response — the developer reads the
  dumps where the command is running. The styled dumps page remains the
  fallback whenever nothing is listening.
- `godump.Dump` keeps the HTTP page clean while a dump server is running:
  the dumps print in the server's terminal first, then the handler's own
  response is served unchanged. With no server reachable, dumps are
  spliced into the top of the HTML response as before.

### Fixed

- The browser dumps page no longer drops pointer values: a dumped `*T`
  (the most common shape — `godump.DD(ctx, user)`) showed only the source
  header with the contents silently missing, because the pointer node fell
  through to the renderer's leaf branch, which draws nothing and never
  opens the children. Pointers now expand struct-style, matching what the
  dump server prints in the terminal.
- `godump.DD` answers with the styled dumps page again. The route's panic
  recovery renders it before the middleware's `Next` returns, and the
  middleware then re-processed that response: it replaced the page's body
  with a bare, unstyled fragment (no CSS, no script, no document type).
  The collector is now flagged as rendered while the page is drawn, and
  the middleware leaves an already-drawn page alone.
- In-page injection for `godump.Dump` no longer replaces the response's
  HTML: the fragment is spliced in right after the opening `<body>` tag
  (or prepended on bodyless markup), so the page's own content survives.
- `godump.DD` no longer reports as a server fault: the kernel used to log
  an ERROR line carrying the panic's stack for every die and pass it to
  every `Report` hook (counting it in error metrics). The die's sentinel
  is now ignored by the kernel's fault report, the way Laravel's `dd()`
  is.

## [0.2.0] - 2026-12-29

### Added

- API routes now dump: the `laravel` package registers its collector
  middleware on the API middleware stack as well, so API-only services can
  use `Dump`/`DD`. In-page injection stays content-type-gated, so JSON
  responses are never touched.

### Fixed

- `godump.DD` on an API route no longer kills the process: without a
  collector the die fell back to `os.Exit(1)`. It now reaches the collector
  and renders the dumps page, as on Web routes.
- Release pipeline builds the pkg.go.dev proxy warmup URL from go.mod's
  module path instead of the repository name, so modules whose path differs
  from the repo pass the installability check.

## [0.1.0] - 2026-12-29

### Added

- `godump` root package: `Dump(ctx, ...)`, `DD(ctx, ...)`, `Sdump`, `Fdump`,
  context-carried collectors, redaction, and fail-open dump-server forwarding.
- `cloner` package: bounded, deterministic value snapshots with cycle
  detection (`#n` references), depth/items/string caps, unexported-field
  reads, sorted map output, panic recovery, a caster registry, and the
  opt-in `DebugInfo` interface. Built-in casters for `error` chains,
  `time.Time`, `*url.URL`, `math/big`, `bytes.Buffer`, and `strings.Builder`.
- `render/text`: terminal renderer with ANSI 256-color palette and plain
  mode.
- `render/html`: self-contained, escaped dumps page and injectable fragment
  with light/dark themes and collapse support.
- `wire` + `server`: versioned NDJSON dump-server protocol (`"v":1`), a
  fail-open 250 ms client, and a concurrent TCP listener.
- `laravel` package: `laravel.Package` registration, per-request collector
  middleware with in-page HTML injection, `godump.DD` rendered as the
  response via the `web.Errors{Render}` hook, redaction, environment knobs
  (`GODUMP_ENABLED`, `GODUMP_SERVER`, `GODUMP_THEME`, `GODUMP_INJECT`,
  `GODUMP_REDACT`), and the `godump:serve` console command.
- `cmd/godump-server`: standalone server binary for non-Laravel Go programs.
- Release pipeline: draft releases from the changelog on merge to `main`,
  published releases are tagged and indexed on pkg.go.dev (proxy warmup +
  installability check).
