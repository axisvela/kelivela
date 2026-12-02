# AGENTS.md

Guidance for coding agents working in KELIVELA.

## Status

S1-A and S1-B behavior in a deterministic test slice. Go packages provide an
HTTP handler, in-memory orchestration, cancellation/stop confirmation, files,
expiry and cleanup scheduling, and a deterministic test provider. The service
binary supports a development reference provider and offline-tested OpenSandbox,
CubeSandbox, Daytona, and E2B adapters. Live provider acceptance, production scheduler wiring,
file durability outside the provider, high-volume/multi-instance stress, and
production deployment are not established. Live state transitions use
write-through when a durable backend is configured; the memory-only test path
has no durability.

## Repository Rules

- Keep the base service independently runnable without the enterprise repository.
- Keep backend code under `backend/`; the Go module is `github.com/axisvela/kelivela/backend`.
- `KELIVELA_PROVIDER=reference` is development-only and must require an explicit
  dev flag. Never enable it for untrusted work or production.
- Expose stable Go integration only through `backend/facade`; EE must not import `internal/`.
- Own provider adapters and provider credentials in this service, not in SDKs.
- Never let model output select provider endpoints, credentials, templates,
  resource ownership, or authorization decisions.
- Re-authorize every resource lookup, operation, cancellation, and close.
- Do not treat HTTP disconnection, local timeout, or TTL as proof that a remote
  command stopped or a resource was destroyed.
- Persist intent and outcome separately; never blindly replay unknown operations.
- Do not claim isolation from an interface name, endpoint, or fake provider.
- Keep secrets, tenant data, and provider credentials out of source and logs.
- Preserve MIT provenance from PRAXO-CORE sources and third-party notices.
- Follow AGPL-3.0-only obligations for this repository and its binaries.

## Validation

From `backend/`, run `go test ./... -count=1`, `go test -race ./... -count=1`,
`go vet ./...`, `go build ./...` and `go run ./cmd/kelivela version`.
The explicit service smoke requires PostgreSQL and
`python3 scripts/smoke_service.py`; it is separate from unit tests.
PostgreSQL integration tests run only when
`KELIVELA_TEST_DATABASE_URL` is set; otherwise they skip. CI runs them against
PostgreSQL 17. Add focused tests with every
exported interface, lifecycle transition, persistence path and provider
adapter. The current tests do not prove isolation, persistence, crash recovery,
file containment, cancellation or live-provider compatibility.

## Git Identity

Use `hanhuiwen <hanhuiwen@axisvela.com>` for release tags and commits when the
user has not specified another identity. Apply it per command; do not change the
global Git configuration.
