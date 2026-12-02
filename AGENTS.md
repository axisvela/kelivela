# AGENTS.md

Guidance for coding agents working in KELIVELA.

## Status

Bootstrap only. There is no Go module, service binary, schema, or provider
adapter. Do not invent build or test commands; add them when the corresponding
code and reproducible checks exist.

## Repository Rules

- Keep the base service independently runnable without the enterprise repository.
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

The current CI validates repository files and documentation structure only. It
does not establish runtime behavior. Add focused tests with every new exported
interface, lifecycle transition, persistence path, and provider adapter.

## Git Identity

Use `hanhuiwen <hanhuiwen@axisvela.com>` for release tags and commits when the
user has not specified another identity. Apply it per command; do not change the
global Git configuration.
