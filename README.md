# KELIVELA

Base service for a unified remote Sandbox lifecycle and execution platform.

KELIVELA accepts a provider-neutral client protocol and adapts remote Sandbox
providers behind that boundary. Languages consume one protocol; provider API
differences stay in this service rather than being reimplemented per language.

## Status

Bootstrap only. This repository has no service implementation, database schema,
provider adapter, release artifact, or accepted license. It is currently
private; the target visibility is not confirmed.

Do not treat repository existence, a version tag, or a documentation link as a
production support claim.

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

## Repository Model

| Repository | Scope | Current visibility |
| --- | --- | --- |
| [`kelivela-open`](https://github.com/axisvela/kelivela-open) | Public contracts, SDKs, examples, conformance | Public |
| [`kelivela`](https://github.com/axisvela/kelivela) | Base service and provider adapters | Private |
| [`kelivela-ee`](https://github.com/axisvela/kelivela-ee) | Enterprise extensions and internal design | Private |

## Documentation

Public contracts and integration guides will be published from `kelivela-open`.
Internal design, delivery planning, and verification records live in
`kelivela-ee` under `docs/`.

## License

No license has been selected. Do not distribute, deploy, or accept
contributions until the licensing model and source provenance are reviewed.
