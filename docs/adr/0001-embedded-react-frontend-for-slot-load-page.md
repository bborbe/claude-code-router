# ADR-0001: Embedded React frontend for the slot-load page

**Status**: Accepted (amended 2026-12-16: the page moved from `GET /slots` to `GET /`, Vite base `/`, assets under `/assets/`; `/slots` redirects to `/`)
**Date**: 2026-12-15

## Context

The router needs a live per-provider slot-load page (`GET /`, formerly `/slots`) reading
in-process state (`GET /api/slots`) so operators see load within seconds
instead of waiting for the 15-60 s Prometheus scrape/push lag. The repo had
no frontend or build pipeline for one before this change.

### Constraints

- One binary: the router ships as a single static Go binary (Docker image and
  laptop launchd binary), so the page must be embedded, not served from disk.
- House web-UI stack: `vault-ui` and `attention-controller` both use
  React + TypeScript + Vite built into `frontend/dist` and embedded with
  `//go:embed all:frontend/dist`.
- One contract: the JSON wire structs live in a Go package tygo reads so the
  TypeScript types are generated, never hand-written.

## Decision

We will serve the slot-load page as a Vite-built React app embedded into the
binary with `go:embed`, with wire types in `pkg/api` generated to
`frontend/src/types.ts` by tygo.

### Reasoning

The page is a live dashboard that will grow (history, charts are explicit
follow-ups). The house stack already solves embedding, type generation and
build wiring in two sibling repos; copying it keeps the router consistent
with them and avoids a hand-rolled static HTML page that would need a
rewrite when the page grows. Embedding keeps the single-binary deploy
unchanged; a missing build is reported as 503 on `/` rather than
failing the Go build.

## Considered Options

### Option 1: Hand-rolled static HTML page embedded as a string

**Pros**:
- No Node toolchain, no build step, no Docker node stage.

**Cons**:
- Diverges from the house web-UI stack and the `go-react-web-ui-guide`.
- No type generation; the JSON shape would be duplicated by hand.
- Rewrite cost when the page grows (history, charts).

**Why Not Chosen**: The repo is expected to grow the page; the house stack
is the documented standard for a Go service with a UI.

### Option 2: React + Vite + TypeScript embedded with `go:embed` ✓

**Pros**:
- Same stack as `vault-ui` and `attention-controller`; one binary.
- tygo generates `frontend/src/types.ts` from `pkg/api`, so Go structs are
  the single contract source.
- Vite dev proxy keeps the page usable against a local router.

**Cons**:
- Adds a Node build stage to the Dockerfile and CI.
- `frontend/dist` is git-ignored except `.gitkeep`; a Go build without
  `make frontend` serves 503 on `/`.

**Why Chosen**: Follows the documented web-UI stack and sibling repos while
keeping the single-binary deploy intact.

## Consequences

### Positive

- One binary carries the page and API; no asset path or runtime mount.
- Wire types stay in sync via `make types` / `make check-types`.

### Negative

- CI and the Dockerfile need Node 22 to build the frontend before Go builds.
- The embedded dist must be built before `make install` / `make build-local`
  (both now depend on the `frontend` target).
