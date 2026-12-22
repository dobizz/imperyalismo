# Phase 0: Foundations

Shared tools, contracts and pipelines, so later tasks can run in parallel.

**Phase is done when:** A change is linted, tested and built by CI, and Go and TypeScript share generated message types.

## P0-01: Continuous integration

- [x] Done
- **Depends on:** nothing
- **Files:** `.github/workflows/ci.yaml`
- **Do:** Run lint, server tests, web tests and builds as parallel jobs with dependency caching. Pin actions by commit SHA.
- **Verify:** A pull request with a failing test is red; a clean one is green.

## P0-02: Database migrations

- [x] Done
- **Depends on:** nothing
- **Files:** `server/migrations`, `server/internal/store`, `Makefile`
- **Do:** Add goose with embedded SQL files and `make migrate` and `make migrate-down`. Add a pgx connection pool and `DATABASE_URL` in config.
- **Verify:** On an empty database, migrate up, down and up again succeeds.

## P0-03: Database test helper

- [x] Done
- **Depends on:** P0-02
- **Files:** `server/internal/store/storetest`
- **Do:** Give each test its own temporary database, migrated and dropped afterwards. Skip with a clear message if PostgreSQL is absent; fail instead when `CI` is set.
- **Verify:** Two tests that insert the same key pass in parallel.

## P0-04: Protobuf pipeline

- [x] Done
- **Depends on:** nothing
- **Files:** `proto/`, `buf.yaml`, `buf.gen.yaml`, `Makefile`
- **Do:** Generate Go and TypeScript code with `make generate`. Define the envelope messages listed in the network protocol section of architecture.md.
- **Verify:** A message encoded in Go decodes in a TypeScript test. CI fails if generated code is stale or a change is breaking.

## P0-05: Content loader

- [x] Done
- **Depends on:** nothing
- **Files:** `server/internal/content`, `content/`
- **Do:** Load typed YAML files, reject unknown fields and broken references, and compute one stable content hash.
- **Verify:** Tests cover a valid set, an unknown field, a missing reference and a hash that ignores file order.

## P0-06: Structured logging and metrics

- [x] Done
- **Depends on:** nothing
- **Files:** `server/internal/telemetry`
- **Do:** Add request IDs, JSON logs and a Prometheus endpoint on a separate private port.
- **Verify:** A test shows the public port does not serve metrics and tokens are redacted from logs.

## P0-07: Browser test harness

- [x] Done
- **Depends on:** P0-01
- **Files:** `tests/e2e`
- **Do:** Set up Playwright to start the stack, server and client, with one test for the home page.
- **Verify:** `make test-e2e` passes locally and in CI.

## P0-08: Server container image

- [x] Done
- **Depends on:** P0-01
- **Files:** `server/Dockerfile`, `server/.dockerignore`
- **Do:** Multi-stage build, non-root user, minimal final image.
- **Verify:** The image starts, `/healthz` returns 200, and the process is not root.
