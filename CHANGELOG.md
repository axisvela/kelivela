# Changelog

## Unreleased

- Add the PostgreSQL schema, durable snapshot store, and local/CI round-trip
  tests. Add startup recovery that loads a snapshot and marks transient state
  unknown without provider side effects.
- Persist create, submit, close, cancel, execution, and expiry transitions
  before publishing success. Persistence failures return an error and do not
  publish the transition; tests cover each path.
- Add a restart test where the provider succeeds but the terminal result write
  fails: recovery marks the operation unknown and does not execute it again.
- Add file read/write/list/delete APIs with strict base64, path checks, size
  limits, and versioned-write conflicts; file data remains provider-owned.
- Add an explicit `migrate` command and CI service smoke through file, command
  and close flows against PostgreSQL. Migration is never automatic.
- Add OpenSandbox, CubeSandbox, and Daytona provider adapters with offline
  fake-SDK tests; no live provider acceptance.
- Add an E2B provider adapter with offline HTTP/envd tests; no live provider
  acceptance.
- Normalize E2B listing entries to relative immediate children, use the
  documented sandbox delete endpoint, and confirm not-found destruction before
  reporting success.
- Add the `kelivela` binary with `version` and `serve`, explicit configuration,
  PostgreSQL startup, graceful shutdown and a development-only reference
  provider guarded by `KELIVELA_DEV=1`. No production provider is implemented.
- Move the Go module to `backend/`, reserve `frontend/`, and add
  `backend/facade` as the stable Go boundary for enterprise composition.
- Add cancellation, provider stop confirmation, unknown-on-unconfirmed-stop,
  terminal-cancel idempotency, queued-cancel claim arbitration, expiry
  rejection, expiry cleanup scheduling, close-after-expiry, submit-after-close,
  and no-destroy-with-running-operation tests.
- Add the S1-A test slice: authenticated HTTP create/get/attach/close and
  command submit/get, idempotency bound to tenant/subject/action/key with target
  in the digest, capability checks, asynchronous lifecycle and stop evidence.
- Add concurrent replay, cross-target conflict, ownership, read-only denial,
  unresolved-close, unknown-execution and nonzero-exit tests.
- In-memory storage and a deterministic non-isolating test provider only; no
  production binary, PostgreSQL, files, cancellation, expiry or live provider.

## 0.1.0 - 2026-12-02

- Establish the public base-service repository bootstrap.
- Record service scope, non-goals, repository model, and AGPL-3.0-only license.
- No service implementation, database schema, provider adapter, or release
  artifact exists yet.
