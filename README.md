# KELIVELA

Base service for a unified remote Sandbox lifecycle and execution platform.

KELIVELA accepts a provider-neutral client protocol and adapts remote Sandbox
providers behind that boundary. Languages consume one protocol; provider API
differences stay in this service rather than being reimplemented per language.

## Status

S1-A and S1-B behavior in a deterministic test slice. `backend/` contains an
HTTP handler and core service for authentication, Sandbox
create/get/attach/close, command submit/get/cancel, files, stop confirmation,
expiry and cleanup scheduling, client-visible idempotency and state transitions.
Deterministic tests use an in-memory store and a non-isolating test provider;
PostgreSQL persistence and startup-recovery tests are separate.
`backend/facade` is the Go integration boundary for the enterprise repository.

A PostgreSQL schema and durable store round-trip foundation now exist under
`backend/migrations` and `backend/internal/store`. Startup recovery loads a
snapshot and conservatively marks transient state unknown. Create, submit,
close, cancel, execution, and expiry persist before publishing success; a
failed write returns an error without publishing the transition. A restart test
covers provider success followed by terminal-result write failure, recovering
unknown without re-execution. A `backend/cmd/kelivela` entrypoint exists and
fails closed without PostgreSQL/provider/auth configuration. It has a
development-only reference provider plus offline-tested OpenSandbox,
CubeSandbox, Daytona, and E2B adapters; no live provider acceptance is claimed. Not implemented: live provider
acceptance, production scheduler wiring, real process-restart fault injection,
file durability outside the provider, high-volume/multi-instance stress, SDKs,
or release artifacts. The public contract in `kelivela-open` remains draft. It
is licensed under AGPL-3.0-only.

## Scope

Planned base-service responsibilities:

- authentication binding and resource-ownership checks;
- Sandbox templates, lifecycle, expiry, close, and reconciliation;
- filesystem and command operation coordination;
- idempotency, durable state, restart recovery, and resource cleanup;
- remote provider adapters and capability negotiation.

Not owned here:

- Agent loops, personas, Skills, memory, or model routing;
- business Workspaces, Agent Runs, or user approvals;
- identity issuance or cross-product authorization grants;
- workflow engines, physical execution, or the PRAXOVELA desktop product.

## Repository Layout

```text
backend/      Go module: API, core service, providers, facade, migrations
frontend/     Future operator console; no UI in S1-A
docs/         Public usage and integration docs
```

The enterprise repository has its own `backend/` module and imports
`github.com/axisvela/kelivela/backend/facade` as a Go module. It does not call
the public HTTP API to compose enterprise security, audit, quota or operations.

## Development

Run from `backend/`:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

The tests exercise `internal/api` over HTTP with `httptest` and cover
idempotent create/submit/close, cross-target conflicts, ownership isolation,
capability denial, close rejection for unresolved operations, unknown
execution, and nonzero exit results. The development provider does not provide
isolation or a production runtime.

Apply migrations explicitly; the binary does not auto-run them:

```sh
KELIVELA_DATABASE_URL=postgres://... go run ./cmd/kelivela migrate
go build -o build/kelivela ./cmd/kelivela
./build/kelivela version
```

The CI service smoke applies the migration, starts the real binary against
PostgreSQL, and runs `scripts/smoke_service.py` through file, command and close
flows.

Development-only serving requires all of:

```sh
KELIVELA_DATABASE_URL=postgres://...
KELIVELA_PROVIDER=reference
KELIVELA_DEV=1
KELIVELA_AUTH_TOKENS=token=tenant:subject
KELIVELA_LISTEN_ADDR=127.0.0.1:8080
./build/kelivela serve
```

`KELIVELA_PROVIDER=reference` is rejected without `KELIVELA_DEV=1`. Do not use
the reference provider for untrusted work or production; it provides no
isolation guarantee.

The OpenSandbox adapter is selected with `KELIVELA_PROVIDER=opensandbox` and
requires `KELIVELA_OPENSANDBOX_DOMAIN` and `KELIVELA_OPENSANDBOX_IMAGE`.
Optional settings are `KELIVELA_OPENSANDBOX_PROTOCOL` (default `https`),
`KELIVELA_OPENSANDBOX_API_KEY`, `KELIVELA_OPENSANDBOX_AUTH_HEADER`, and
`KELIVELA_OPENSANDBOX_SERVER_PROXY=1`. It is offline-tested only; no live
credentials or compatibility are claimed.

The CubeSandbox adapter is selected with `KELIVELA_PROVIDER=cubesandbox` and
requires `KELIVELA_CUBESANDBOX_API_URL` and `KELIVELA_CUBESANDBOX_TEMPLATE_ID`;
`KELIVELA_CUBESANDBOX_API_KEY` is optional. It is offline-tested only.

The Daytona adapter is selected with `KELIVELA_PROVIDER=daytona` and requires
`KELIVELA_DAYTONA_API_KEY` and `KELIVELA_DAYTONA_IMAGE`. Optional settings are
`KELIVELA_DAYTONA_API_URL`, `KELIVELA_DAYTONA_TARGET`, and
`KELIVELA_DAYTONA_ORGANIZATION`. It is offline-tested only.

The E2B adapter is selected with `KELIVELA_PROVIDER=e2b` and requires
`KELIVELA_E2B_API_KEY`; optional settings are `KELIVELA_E2B_PLATFORM_URL`,
`KELIVELA_E2B_ENVD_URL`, `KELIVELA_E2B_TEMPLATE`, and `KELIVELA_E2B_ENVD_PORT`.
It is offline-tested only.

## Repository Model

| Repository | Scope | Current visibility |
| --- | --- | --- |
| [`kelivela-open`](https://github.com/axisvela/kelivela-open) | Public contracts, SDKs, examples, conformance | Public |
| [`kelivela`](https://github.com/axisvela/kelivela) | Base service and provider adapters | Public |
| [`kelivela-ee`](https://github.com/axisvela/kelivela-ee) | Enterprise extensions and internal design | Private |

## Documentation

Public contracts and integration guides will be published from `kelivela-open`.
Internal design, delivery planning, and verification records live in
`kelivela-ee` under `docs/`.

## License

AGPL-3.0-only. See [LICENSE](LICENSE). Approved binaries and third-party
materials retain their own notices and license obligations.
